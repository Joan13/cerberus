package snapshot

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os/exec"
	"sync"
	"time"

	"cerberus/internal/stream"
)

type KeyframeProvider interface {
	GetLastKeyframe() (stream.Packet, bool)
}

type Snapshot struct {
	ImageBytes []byte   `json:"-"`
	Format     Format   `json:"format"`
	Metadata   Metadata `json:"metadata"`
}

type GeneratorConfig struct {
	DefaultWidth  int
	DefaultHeight int
	Quality       int
}

type rtspCacheEntry struct {
	snap     *Snapshot
	cachedAt time.Time
}

type Generator struct {
	cfg       GeneratorConfig
	rtspMu    sync.Mutex
	rtspCache map[string]rtspCacheEntry
}

func NewGenerator(cfg ...GeneratorConfig) *Generator {
	c := GeneratorConfig{
		DefaultWidth:  640,
		DefaultHeight: 360,
		Quality:       85,
	}
	if len(cfg) > 0 {
		if cfg[0].DefaultWidth > 0 {
			c.DefaultWidth = cfg[0].DefaultWidth
		}
		if cfg[0].DefaultHeight > 0 {
			c.DefaultHeight = cfg[0].DefaultHeight
		}
		if cfg[0].Quality > 0 {
			c.Quality = cfg[0].Quality
		}
	}
	return &Generator{
		cfg:       c,
		rtspCache: make(map[string]rtspCacheEntry),
	}
}

func mergeMeta(base Metadata, opts ...Metadata) Metadata {
	if len(opts) > 0 {
		if opts[0].Latitude != nil {
			base.Latitude = opts[0].Latitude
		}
		if opts[0].Longitude != nil {
			base.Longitude = opts[0].Longitude
		}
		if opts[0].MGRS != "" {
			base.MGRS = opts[0].MGRS
		}
	}
	return base
}

func (g *Generator) GenerateFallback(cameraID string, format Format, extraMeta ...Metadata) (*Snapshot, error) {
	ts := time.Now().UTC()
	canvas := GenerateFallbackCanvas(cameraID, "NO FRAME BUFFERED", g.cfg.DefaultWidth, g.cfg.DefaultHeight, ts)

	meta := mergeMeta(Metadata{
		CameraID:  cameraID,
		Timestamp: ts,
		Width:     g.cfg.DefaultWidth,
		Height:    g.cfg.DefaultHeight,
		Codec:     "fallback",
	}, extraMeta...)

	return g.encodeCanvas(canvas, meta, format)
}

func (g *Generator) GenerateFromPacket(cameraID string, pkt stream.Packet, format Format, extraMeta ...Metadata) (*Snapshot, error) {
	if len(pkt.Data) == 0 {
		return g.GenerateFallback(cameraID, format, extraMeta...)
	}

	ts := pkt.Timestamp
	if ts.IsZero() {
		ts = time.Now().UTC()
	} else {
		ts = ts.UTC()
	}

	if pkt.Codec == "jpeg" || pkt.Codec == "mjpeg" || (len(pkt.Data) > 2 && pkt.Data[0] == 0xFF && pkt.Data[1] == 0xD8) {
		img, _, err := image.Decode(bytes.NewReader(pkt.Data))
		if err == nil {
			bounds := img.Bounds()
			meta := mergeMeta(Metadata{
				CameraID:  cameraID,
				Timestamp: ts,
				Width:     bounds.Dx(),
				Height:    bounds.Dy(),
				Codec:     pkt.Codec,
			}, extraMeta...)

			if format == FormatJPEG {
				finalBytes := EmbedJPEGMetadata(pkt.Data, meta)
				return &Snapshot{
					ImageBytes: finalBytes,
					Format:     FormatJPEG,
					Metadata:   meta,
				}, nil
			}

			return g.encodeCanvas(img, meta, FormatPNG)
		}
	}

	meta := mergeMeta(Metadata{
		CameraID:  cameraID,
		Timestamp: ts,
		Width:     g.cfg.DefaultWidth,
		Height:    g.cfg.DefaultHeight,
		Codec:     pkt.Codec,
	}, extraMeta...)

	statusMsg := fmt.Sprintf("STREAM FRAME (%s)", pkt.Codec)
	if pkt.IsKeyframe {
		statusMsg = fmt.Sprintf("KEYFRAME (%s)", pkt.Codec)
	}

	canvas := GenerateFallbackCanvas(cameraID, statusMsg, g.cfg.DefaultWidth, g.cfg.DefaultHeight, ts)
	return g.encodeCanvas(canvas, meta, format)
}

func (g *Generator) GenerateFromBuffer(cameraID string, provider KeyframeProvider, format Format, extraMeta ...Metadata) (*Snapshot, error) {
	if provider == nil {
		return g.GenerateFallback(cameraID, format, extraMeta...)
	}

	kf, ok := provider.GetLastKeyframe()
	if !ok {
		return g.GenerateFallback(cameraID, format, extraMeta...)
	}

	return g.GenerateFromPacket(cameraID, kf, format, extraMeta...)
}

func (g *Generator) encodeCanvas(img image.Image, meta Metadata, format Format) (*Snapshot, error) {
	var buf bytes.Buffer

	switch format {
	case FormatPNG:
		if err := png.Encode(&buf, img); err != nil {
			return nil, fmt.Errorf("failed to encode PNG: %w", err)
		}
		finalBytes := EmbedPNGMetadata(buf.Bytes(), meta)
		return &Snapshot{
			ImageBytes: finalBytes,
			Format:     FormatPNG,
			Metadata:   meta,
		}, nil

	default:
		opts := &jpeg.Options{Quality: g.cfg.Quality}
		if err := jpeg.Encode(&buf, img, opts); err != nil {
			return nil, fmt.Errorf("failed to encode JPEG: %w", err)
		}
		finalBytes := EmbedJPEGMetadata(buf.Bytes(), meta)
		return &Snapshot{
			ImageBytes: finalBytes,
			Format:     FormatJPEG,
			Metadata:   meta,
		}, nil
	}
}

// GenerateFromRTSP extracts a real frame snapshot from an RTSP stream using FFmpeg with caching.
func (g *Generator) GenerateFromRTSP(cameraID string, rtspURL string, format Format, extraMeta ...Metadata) (*Snapshot, error) {
	if rtspURL == "" {
		return g.GenerateFallback(cameraID, format, extraMeta...)
	}

	g.rtspMu.Lock()
	if g.rtspCache == nil {
		g.rtspCache = make(map[string]rtspCacheEntry)
	}
	entry, exists := g.rtspCache[cameraID]
	if exists && time.Since(entry.cachedAt) < 1500*time.Millisecond {
		g.rtspMu.Unlock()
		return entry.snap, nil
	}
	g.rtspMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-rtsp_transport", "tcp",
		"-i", rtspURL,
		"-an",
		"-vframes", "1",
		"-f", "image2",
		"-",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil || stdout.Len() == 0 {
		return g.GenerateFallback(cameraID, format, extraMeta...)
	}

	rawBytes := stdout.Bytes()
	img, _, err := image.Decode(bytes.NewReader(rawBytes))
	if err != nil {
		return g.GenerateFallback(cameraID, format, extraMeta...)
	}

	bounds := img.Bounds()
	ts := time.Now().UTC()
	meta := mergeMeta(Metadata{
		CameraID:  cameraID,
		Timestamp: ts,
		Width:     bounds.Dx(),
		Height:    bounds.Dy(),
		Codec:     "h264",
	}, extraMeta...)

	var snap *Snapshot
	if format == FormatJPEG {
		finalBytes := EmbedJPEGMetadata(rawBytes, meta)
		snap = &Snapshot{
			Format:     FormatJPEG,
			ImageBytes: finalBytes,
			Metadata:   meta,
		}
	} else {
		snap, err = g.encodeCanvas(img, meta, format)
		if err != nil {
			return g.GenerateFallback(cameraID, format, extraMeta...)
		}
	}

	g.rtspMu.Lock()
	g.rtspCache[cameraID] = rtspCacheEntry{
		snap:     snap,
		cachedAt: time.Now(),
	}
	g.rtspMu.Unlock()

	return snap, nil
}
