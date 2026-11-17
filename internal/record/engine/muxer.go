package engine

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"cerberus/internal/stream"
)

type RecordingType string

const (
	RecordingTypeManual     RecordingType = "manual"
	RecordingTypeContinuous RecordingType = "continuous"
	RecordingTypeScheduled  RecordingType = "scheduled"
	RecordingTypeMotion     RecordingType = "motion"
)

// RecordingMode is an alias for RecordingType.
type RecordingMode = RecordingType

const (
	ModeManual     = RecordingTypeManual
	ModeContinuous = RecordingTypeContinuous
	ModeScheduled  = RecordingTypeScheduled
	ModeMotion     = RecordingTypeMotion
)

// SessionMeta represents high-precision session metadata persisted beside raw media.
type SessionMeta struct {
	StreamID    string    `json:"stream_id"`
	Mode        string    `json:"mode"`
	Codec       string    `json:"codec"`
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
	DurationMs  int64     `json:"duration_ms"`
	PacketCount int64     `json:"packet_count"`
	FPS         float64   `json:"fps"`
}

// MetaPath returns the metadata sidecar path for a media file.
func MetaPath(mediaFilePath string) string {
	return mediaFilePath + ".meta.json"
}

// ReadSessionMeta loads the metadata sidecar if it exists.
func ReadSessionMeta(mediaFilePath string) (*SessionMeta, error) {
	data, err := os.ReadFile(MetaPath(mediaFilePath))
	if err != nil {
		return nil, err
	}
	var meta SessionMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

// MuxerConfig options for initializing a Stream-Copy Muxer.
type MuxerConfig struct {
	OutputDir string
	StreamID  string
	Mode      RecordingMode
	Codec     string
	StartTime time.Time
	Extension string
}

// Muxer handles raw stream-copy writing to disk without transcoding.
type Muxer struct {
	mu              sync.Mutex
	filePath        string
	file            *os.File
	writer          *bufio.Writer
	bytesWritten    int64
	packetCount     int64
	closed          bool
	codec           string
	streamID        string
	mode            RecordingMode
	startTime       time.Time
	firstPacketTime time.Time
	lastPacketTime  time.Time
}

func defaultExtension(codec string) string {
	switch codec {
	case "h264":
		return "h264"
	case "h265":
		return "h265"
	case "mjpeg", "jpeg", "mjpg":
		return "mjpeg"
	default:
		return "h264"
	}
}

// NewMuxer initializes a stream-copy file writer following structured path naming: <stream_id>_<timestamp>_<mode>.<ext>.
func NewMuxer(cfg MuxerConfig) (*Muxer, error) {
	if cfg.OutputDir == "" {
		cfg.OutputDir = "."
	}
	if cfg.StartTime.IsZero() {
		cfg.StartTime = time.Now().UTC()
	} else {
		cfg.StartTime = cfg.StartTime.UTC()
	}

	ext := cfg.Extension
	if ext == "" {
		ext = defaultExtension(cfg.Codec)
	}

	tsStr := cfg.StartTime.Format("20060102_150405")
	filename := fmt.Sprintf("%s_%s_%s.%s", cfg.StreamID, tsStr, cfg.Mode, ext)
	filePath := filepath.Join(cfg.OutputDir, filename)

	if err := os.MkdirAll(cfg.OutputDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create output directory: %w", err)
	}

	// Prevent filename collisions if multiple files are created within the same second
	if _, err := os.Stat(filePath); err == nil {
		tsStr = cfg.StartTime.Format("20060102_150405_000")
		filename = fmt.Sprintf("%s_%s_%s.%s", cfg.StreamID, tsStr, cfg.Mode, ext)
		filePath = filepath.Join(cfg.OutputDir, filename)

		counter := 1
		for {
			if _, err := os.Stat(filePath); err != nil {
				break
			}
			filename = fmt.Sprintf("%s_%s_%d_%s.%s", cfg.StreamID, tsStr, counter, cfg.Mode, ext)
			filePath = filepath.Join(cfg.OutputDir, filename)
			counter++
		}
	}

	file, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return nil, fmt.Errorf("failed to open recording target file: %w", err)
	}

	return &Muxer{
		filePath:  filePath,
		file:      file,
		writer:    bufio.NewWriter(file),
		codec:     cfg.Codec,
		streamID:  cfg.StreamID,
		mode:      cfg.Mode,
		startTime: cfg.StartTime,
	}, nil
}

// WritePacket appends a raw stream packet directly to disk without transcoding.
func (m *Muxer) WritePacket(pkt stream.Packet) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return ErrMuxerClosed
	}

	if len(pkt.Data) == 0 {
		return nil
	}

	pktTS := pkt.Timestamp
	if pktTS.IsZero() {
		pktTS = time.Now().UTC()
	} else {
		pktTS = pktTS.UTC()
	}
	if m.firstPacketTime.IsZero() {
		m.firstPacketTime = pktTS
	}
	m.lastPacketTime = pktTS

	dataToWrite := pkt.Data

	// Ensure Annex-B start code header (0x00000001) for H.264/H.265 if missing
	codec := pkt.Codec
	if codec == "" {
		codec = m.codec
	}

	if (codec == "h264" || codec == "h265") && len(pkt.Data) >= 4 {
		hasStartCode := (pkt.Data[0] == 0 && pkt.Data[1] == 0 && pkt.Data[2] == 0 && pkt.Data[3] == 1) ||
			(pkt.Data[0] == 0 && pkt.Data[1] == 0 && pkt.Data[2] == 1)
		if !hasStartCode {
			startCode := []byte{0, 0, 0, 1}
			dataToWrite = make([]byte, len(startCode)+len(pkt.Data))
			copy(dataToWrite, startCode)
			copy(dataToWrite[len(startCode):], pkt.Data)
		}
	}

	n, err := m.writer.Write(dataToWrite)
	if err != nil {
		return fmt.Errorf("muxer write failed: %w", err)
	}

	m.bytesWritten += int64(n)
	m.packetCount++

	return nil
}

// Flush forces any buffered bytes to disk.
func (m *Muxer) Flush() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return ErrMuxerClosed
	}
	if m.writer != nil {
		return m.writer.Flush()
	}
	return nil
}

// Close flushes buffers, syncs data, writes session metadata, and closes file cleanly. Multiple calls are idempotent.
func (m *Muxer) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return nil
	}
	m.closed = true

	var flushErr error
	if m.writer != nil {
		flushErr = m.writer.Flush()
	}

	var syncErr error
	var closeErr error
	if m.file != nil {
		syncErr = m.file.Sync()
		closeErr = m.file.Close()
	}

	// Persist session metadata sidecar (.meta.json) for exact duration and FPS calculations
	endTime := time.Now().UTC()
	start := m.startTime
	if start.IsZero() {
		if !m.firstPacketTime.IsZero() {
			start = m.firstPacketTime
		} else {
			start = endTime
		}
	}
	dur := endTime.Sub(start)
	if dur <= 0 {
		dur = time.Millisecond
	}

	fps := 0.0
	if m.packetCount > 0 && dur.Seconds() > 0 {
		fps = float64(m.packetCount) / dur.Seconds()
	}

	meta := SessionMeta{
		StreamID:    m.streamID,
		Mode:        string(m.mode),
		Codec:       m.codec,
		StartTime:   start,
		EndTime:     endTime,
		DurationMs:  dur.Milliseconds(),
		PacketCount: m.packetCount,
		FPS:         fps,
	}

	if metaBytes, err := json.MarshalIndent(meta, "", "  "); err == nil {
		_ = os.WriteFile(MetaPath(m.filePath), metaBytes, 0644)
	}

	if flushErr != nil {
		return flushErr
	}
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

// Path returns the absolute or relative target file path.
func (m *Muxer) Path() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.filePath
}

// BytesWritten returns total bytes written to disk.
func (m *Muxer) BytesWritten() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bytesWritten
}

// PacketCount returns total frame packets written.
func (m *Muxer) PacketCount() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.packetCount
}

// IsClosed checks if muxer file handles are finalized.
func (m *Muxer) IsClosed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}
