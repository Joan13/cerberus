// Package motion turns a stream of decoded frames into motion events.
//
// The recording engine understands manual, continuous and scheduled clips.
// Motion is not a fourth clip type: it is a trigger that arms and disarms an
// ordinary recording. This package sits on the ingest path, compares
// successive frames, and reports when a camera's view starts and stops
// changing.
package motion

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os/exec"
	"strings"
	"sync"
	"time"

	"cerberus/internal/stream"
)

// ExclusionZone defines a rectangular region where motion is ignored.
// Coordinates are normalized between 0.0 and 1.0.
type ExclusionZone struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	X      float64 `json:"x"`      // 0.0 - 1.0
	Y      float64 `json:"y"`      // 0.0 - 1.0
	Width  float64 `json:"width"`  // 0.0 - 1.0
	Height float64 `json:"height"` // 0.0 - 1.0
}

func (z ExclusionZone) Contains(px, py float64) bool {
	return px >= z.X && px <= (z.X+z.Width) && py >= z.Y && py <= (z.Y+z.Height)
}

// CameraConfig tunes motion sensitivity and masking per individual camera.
type CameraConfig struct {
	Threshold      float64         `json:"threshold"`       // CellDelta (1-255, default: 12)
	MinArea        float64         `json:"min_area"`        // AreaFraction (0.001 - 1.0, default: 0.02)
	MinDuration    time.Duration   `json:"min_duration"`    // Required duration of motion before triggering
	Cooldown       time.Duration   `json:"cooldown"`        // Decay hold time after motion subsides
	ExclusionZones []ExclusionZone `json:"exclusion_zones"` // Multiple exclusion masks
}

// Config tunes global detector sensitivity and sub-sampling defaults.
type Config struct {
	// CellDelta is the default average luma change (0-255) that marks a cell as changed.
	CellDelta float64
	// AreaFraction is the share of changed unmasked cells needed to declare motion.
	AreaFraction float64
	// Cooldown keeps motion "active" after the last triggering frame.
	Cooldown time.Duration
	// MinInterval throttles analysis.
	MinInterval time.Duration
	// GridW and GridH set the comparison grid.
	GridW, GridH int
}

func DefaultConfig() Config {
	return Config{
		CellDelta:    12,
		AreaFraction: 0.02,
		Cooldown:     5 * time.Second,
		MinInterval:  350 * time.Millisecond,
		GridW:        32,
		GridH:        18,
	}
}

// State is the externally visible motion state of one camera.
type State struct {
	StreamID       string         `json:"stream_id"`
	Armed          bool           `json:"armed"`
	Active         bool           `json:"active"`
	Supported      bool           `json:"supported"`
	Score          float64        `json:"score"`
	LastMotion     time.Time      `json:"last_motion,omitempty"`
	Reason         string         `json:"reason,omitempty"`
	Config         CameraConfig   `json:"config"`
	CurrentEventID string         `json:"current_event_id,omitempty"`
}

type camera struct {
	armed          bool
	active         bool
	supported      bool
	reason         string
	score          float64
	prev           []float64
	lastSample     time.Time
	lastMotion     time.Time
	firstTrigger   time.Time
	currentEventID string
	cfg            CameraConfig
}

// Detector implements ingest.FrameObserver.
type Detector struct {
	cfg Config

	mu           sync.Mutex
	cams         map[string]*camera
	onChange     func(streamID string, active bool)
	clipResolver func(streamID string) string
	eventStore   EventStore
	notifier     *Notifier
}

func New(cfg Config) *Detector {
	d := DefaultConfig()
	if cfg.CellDelta > 0 {
		d.CellDelta = cfg.CellDelta
	}
	if cfg.AreaFraction > 0 {
		d.AreaFraction = cfg.AreaFraction
	}
	if cfg.Cooldown > 0 {
		d.Cooldown = cfg.Cooldown
	}
	if cfg.MinInterval > 0 {
		d.MinInterval = cfg.MinInterval
	}
	if cfg.GridW > 0 {
		d.GridW = cfg.GridW
	}
	if cfg.GridH > 0 {
		d.GridH = cfg.GridH
	}
	return &Detector{
		cfg:        d,
		cams:       make(map[string]*camera),
		eventStore: NewMemoryEventStore(""),
		notifier:   NewNotifier(),
	}
}

// SetEventStore assigns persistent event store.
func (d *Detector) SetEventStore(store EventStore) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.eventStore = store
}

// EventStore returns the assigned event store.
func (d *Detector) EventStore() EventStore {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.eventStore
}

// SetNotifier assigns the notification pub/sub hub.
func (d *Detector) SetNotifier(notifier *Notifier) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.notifier = notifier
}

// Notifier returns the assigned notification hub.
func (d *Detector) Notifier() *Notifier {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.notifier
}

// OnChange registers the callback fired when a camera starts or stops moving.
func (d *Detector) OnChange(fn func(streamID string, active bool)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.onChange = fn
}

// SetClipResolver registers a function to resolve the active recording clip ID for a stream.
func (d *Detector) SetClipResolver(fn func(streamID string) string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.clipResolver = fn
}

// Arm enables or disables motion analysis for a camera.
func (d *Detector) Arm(streamID string, on bool) {
	d.mu.Lock()
	cam := d.get(streamID)
	cam.armed = on
	if !on {
		cam.active = false
		cam.prev = nil
		cam.score = 0
		cam.firstTrigger = time.Time{}
	}
	d.mu.Unlock()
}

func (d *Detector) IsArmed(streamID string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	cam, ok := d.cams[streamID]
	return ok && cam.armed
}

// ArmedStreams lists every camera currently under motion watch.
func (d *Detector) ArmedStreams() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []string{}
	for id, cam := range d.cams {
		if cam.armed {
			out = append(out, id)
		}
	}
	return out
}

func (d *Detector) State(streamID string) State {
	d.mu.Lock()
	defer d.mu.Unlock()
	cam, ok := d.cams[streamID]
	if !ok {
		return State{
			StreamID: streamID,
			Config:   d.defaultCameraConfig(),
		}
	}
	return State{
		StreamID:       streamID,
		Armed:          cam.armed,
		Active:         cam.active,
		Supported:      cam.supported,
		Score:          cam.score,
		LastMotion:     cam.lastMotion,
		Reason:         cam.reason,
		Config:         cam.cfg,
		CurrentEventID: cam.currentEventID,
	}
}

func (d *Detector) defaultCameraConfig() CameraConfig {
	return CameraConfig{
		Threshold:      d.cfg.CellDelta,
		MinArea:        d.cfg.AreaFraction,
		MinDuration:    0,
		Cooldown:       d.cfg.Cooldown,
		ExclusionZones: make([]ExclusionZone, 0),
	}
}

// GetCameraConfig returns sensitivity and exclusion masks for a stream.
func (d *Detector) GetCameraConfig(streamID string) CameraConfig {
	d.mu.Lock()
	defer d.mu.Unlock()
	cam := d.get(streamID)
	return cam.cfg
}

// SetCameraConfig updates sensitivity and exclusion masks live without reload.
func (d *Detector) SetCameraConfig(streamID string, cfg CameraConfig) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cam := d.get(streamID)
	if cfg.Threshold <= 0 {
		cfg.Threshold = d.cfg.CellDelta
	}
	if cfg.MinArea <= 0 {
		cfg.MinArea = d.cfg.AreaFraction
	}
	if cfg.Cooldown <= 0 {
		cfg.Cooldown = d.cfg.Cooldown
	}
	cam.cfg = cfg
}

func (d *Detector) get(streamID string) *camera {
	cam, ok := d.cams[streamID]
	if !ok {
		cam = &camera{
			cfg: d.defaultCameraConfig(),
		}
		d.cams[streamID] = cam
	}
	return cam
}

// decodable reports whether this package can compare frames of a codec.
func decodable(codec string) bool {
	c := strings.ToLower(codec)
	return strings.Contains(c, "jpeg") || strings.Contains(c, "jpg") || c == "mjpeg" || c == "h264" || c == "h265" || c == "hevc"
}

// SetSupported sets or overrides the motion capability status for a stream.
func (d *Detector) SetSupported(streamID string, supported bool, reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cam := d.get(streamID)
	cam.supported = supported
	cam.reason = reason
}

// Observe consumes one packet from the ingest path.
func (d *Detector) Observe(streamID string, pkt stream.Packet) {
	if pkt.MediaType == stream.MediaTypeAudio || len(pkt.Data) == 0 {
		return
	}

	d.mu.Lock()
	cam := d.get(streamID)
	if !cam.armed {
		d.mu.Unlock()
		return
	}
	if !decodable(pkt.Codec) {
		if !cam.supported {
			cam.reason = "motion detection needs decodable frames; " + pkt.Codec +
				" would require a video decoder"
		}
		d.mu.Unlock()
		return
	}
	cam.supported = true
	cam.reason = ""

	now := time.Now().UTC()
	if !cam.lastSample.IsZero() && now.Sub(cam.lastSample) < d.cfg.MinInterval {
		d.mu.Unlock()
		return
	}
	cam.lastSample = now
	prev := cam.prev
	cfg := cam.cfg
	d.mu.Unlock()

	grid, err := lumaGrid(pkt.Data, pkt.Codec, d.cfg.GridW, d.cfg.GridH)
	if err != nil {
		return
	}

	score := 0.0
	if prev != nil && len(prev) == len(grid) {
		changed := 0
		unmaskedCells := 0
		gw, gh := d.cfg.GridW, d.cfg.GridH

		for i := range grid {
			cy := i / gw
			cx := i % gw
			px := (float64(cx) + 0.5) / float64(gw)
			py := (float64(cy) + 0.5) / float64(gh)

			// Check exclusion zones
			excluded := false
			for _, zone := range cfg.ExclusionZones {
				if zone.Contains(px, py) {
					excluded = true
					break
				}
			}
			if excluded {
				continue
			}

			unmaskedCells++
			delta := grid[i] - prev[i]
			if delta < 0 {
				delta = -delta
			}
			if delta >= cfg.Threshold {
				changed++
			}
		}

		if unmaskedCells > 0 {
			score = float64(changed) / float64(unmaskedCells)
		}
	}

	var fire func()
	var notif *MotionNotification

	d.mu.Lock()
	cam = d.get(streamID)
	cam.prev = grid
	cam.score = score

	triggered := prev != nil && score >= cfg.MinArea

	if triggered {
		cam.lastMotion = now
		if cam.firstTrigger.IsZero() {
			cam.firstTrigger = now
		}

		// Check if min duration has elapsed
		if !cam.active && (cfg.MinDuration <= 0 || now.Sub(cam.firstTrigger) >= cfg.MinDuration) {
			cam.active = true
			eventID := ""
			if d.eventStore != nil {
				eventID, _ = d.eventStore.RecordStart(streamID, now, score)
			}
			cam.currentEventID = eventID

			cb, id := d.onChange, streamID
			fire = func() {
				if cb != nil {
					cb(id, true)
				}
			}

			notif = &MotionNotification{
				EventID:   eventID,
				StreamID:  streamID,
				State:     "started",
				Active:    true,
				Score:     score,
				Timestamp: now,
			}
		} else if cam.active {
			// Update ongoing event peak score
			if cam.currentEventID != "" && d.eventStore != nil {
				_ = d.eventStore.RecordUpdate(cam.currentEventID, score)
			}
			notif = &MotionNotification{
				EventID:   cam.currentEventID,
				StreamID:  streamID,
				State:     "active",
				Active:    true,
				Score:     score,
				Timestamp: now,
			}
		}
	} else {
		// Reset first trigger if motion drops before reaching MinDuration
		if !cam.active {
			cam.firstTrigger = time.Time{}
		} else if now.Sub(cam.lastMotion) > cfg.Cooldown {
			cam.active = false
			cam.firstTrigger = time.Time{}
			endedEventID := cam.currentEventID
			cam.currentEventID = ""

			clipID := ""
			if d.clipResolver != nil {
				clipID = d.clipResolver(streamID)
			}

			if endedEventID != "" && d.eventStore != nil {
				_ = d.eventStore.RecordEnd(endedEventID, now, clipID)
			}

			cb, id := d.onChange, streamID
			fire = func() {
				if cb != nil {
					cb(id, false)
				}
			}

			notif = &MotionNotification{
				EventID:   endedEventID,
				StreamID:  streamID,
				State:     "ended",
				Active:    false,
				Score:     score,
				Timestamp: now,
			}
		}
	}

	notifier := d.notifier
	d.mu.Unlock()

	if fire != nil {
		fire()
	}
	if notif != nil && notifier != nil {
		notifier.Broadcast(*notif)
	}
}

// Sweep clears cameras whose motion has gone quiet even though no further
// frames arrived to notice it. Call it periodically.
func (d *Detector) Sweep() {
	now := time.Now().UTC()
	var fires []func()
	var notifs []MotionNotification

	d.mu.Lock()
	for id, cam := range d.cams {
		if cam.active && now.Sub(cam.lastMotion) > cam.cfg.Cooldown {
			cam.active = false
			cam.firstTrigger = time.Time{}
			endedEventID := cam.currentEventID
			cam.currentEventID = ""

			clipID := ""
			if d.clipResolver != nil {
				clipID = d.clipResolver(id)
			}

			if endedEventID != "" && d.eventStore != nil {
				_ = d.eventStore.RecordEnd(endedEventID, now, clipID)
			}

			cb, sid := d.onChange, id
			fires = append(fires, func() {
				if cb != nil {
					cb(sid, false)
				}
			})

			notifs = append(notifs, MotionNotification{
				EventID:   endedEventID,
				StreamID:  id,
				State:     "ended",
				Score:     0,
				Timestamp: now,
			})
		}
	}
	notifier := d.notifier
	d.mu.Unlock()

	for _, f := range fires {
		f()
	}
	if notifier != nil {
		for _, n := range notifs {
			notifier.Broadcast(n)
		}
	}
}

// lumaGrid decodes a frame (JPEG, H.264, or H.265) and reduces it to an average-luma grid.
func lumaGrid(data []byte, codec string, gw, gh int) ([]float64, error) {
	var img image.Image
	var err error

	c := strings.ToLower(codec)
	isJPEG := strings.Contains(c, "jpeg") || strings.Contains(c, "jpg") || c == "mjpeg" || (len(data) >= 2 && data[0] == 0xFF && data[1] == 0xD8)

	if isJPEG {
		img, err = jpeg.Decode(bytes.NewReader(data))
	} else if c == "h264" || c == "h265" || c == "hevc" {
		img, err = decodeVideoFrame(data, c)
	} else {
		return nil, errors.New("unsupported codec for luma analysis: " + codec)
	}

	if err != nil {
		return nil, err
	}

	return lumaGridFromImage(img, gw, gh)
}

func decodeVideoFrame(data []byte, codec string) (image.Image, error) {
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xD8 {
		return jpeg.Decode(bytes.NewReader(data))
	}

	formatFlag := "h264"
	if strings.Contains(codec, "265") || strings.Contains(codec, "hevc") {
		formatFlag = "hevc"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-hide_banner",
		"-loglevel", "error",
		"-f", formatFlag,
		"-i", "pipe:0",
		"-vframes", "1",
		"-f", "image2",
		"-vcodec", "mjpeg",
		"-",
	)
	cmd.Stdin = bytes.NewReader(data)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil || stdout.Len() == 0 {
		return nil, fmt.Errorf("video decode failed: %w", err)
	}

	return jpeg.Decode(&stdout)
}

func lumaGridFromImage(img image.Image, gw, gh int) ([]float64, error) {
	b := img.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		return nil, image.ErrFormat
	}

	sums := make([]float64, gw*gh)
	counts := make([]float64, gw*gh)

	stepX := max(1, b.Dx()/(gw*4))
	stepY := max(1, b.Dy()/(gh*4))

	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		cy := (y - b.Min.Y) * gh / b.Dy()
		if cy >= gh {
			cy = gh - 1
		}
		for x := b.Min.X; x < b.Max.X; x += stepX {
			cx := (x - b.Min.X) * gw / b.Dx()
			if cx >= gw {
				cx = gw - 1
			}
			r, g, bl, _ := img.At(x, y).RGBA()
			luma := (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)) / 257.0
			idx := cy*gw + cx
			sums[idx] += luma
			counts[idx]++
		}
	}

	for i := range sums {
		if counts[i] > 0 {
			sums[i] /= counts[i]
		}
	}
	return sums, nil
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
