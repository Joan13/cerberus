package mjpeg

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cerberus/internal/stream"
)

// Config holds configuration parameters for the MJPEG stream driver.
type Config struct {
	URL            string
	HTTPClient     *http.Client
	ReadBufferSize int
	Headers        map[string]string
}

// Driver implements stream.StreamSource for HTTP MJPEG streams.
type Driver struct {
	cfg        Config
	packetChan chan stream.Packet
	status     atomic.Value
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	started    atomic.Bool
	closed     atomic.Bool
}

// NewDriver creates a new MJPEG stream driver.
func NewDriver(cfg Config) (*Driver, error) {
	if cfg.URL == "" {
		return nil, errors.New("mjpeg: URL cannot be empty")
	}

	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{
			Timeout: 0, // Streaming connection
		}
	}

	if cfg.ReadBufferSize <= 0 {
		cfg.ReadBufferSize = 100
	}

	d := &Driver{
		cfg:        cfg,
		packetChan: make(chan stream.Packet, cfg.ReadBufferSize),
	}
	d.status.Store(stream.StatusDisconnected)
	return d, nil
}

// Status returns the current connection status.
func (d *Driver) Status() stream.StreamStatus {
	if s, ok := d.status.Load().(stream.StreamStatus); ok {
		return s
	}
	return stream.StatusDisconnected
}

// Start initiates the HTTP request and starts processing JPEG frames.
func (d *Driver) Start(ctx context.Context) error {
	if d.closed.Load() {
		return stream.ErrStreamClosed
	}
	if !d.started.CompareAndSwap(false, true) {
		return errors.New("mjpeg: driver already started")
	}

	d.ctx, d.cancel = context.WithCancel(ctx)

	req, err := http.NewRequestWithContext(d.ctx, http.MethodGet, d.cfg.URL, nil)
	if err != nil {
		d.status.Store(stream.StatusDisconnected)
		return fmt.Errorf("mjpeg: failed to create request: %w", err)
	}

	for k, v := range d.cfg.Headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Accept", "multipart/x-mixed-replace")

	resp, err := d.cfg.HTTPClient.Do(req)
	if err != nil {
		d.status.Store(stream.StatusDisconnected)
		return fmt.Errorf("mjpeg: HTTP request failed: %w", err)
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		resp.Body.Close()
		d.status.Store(stream.StatusUnauthorized)
		return fmt.Errorf("mjpeg: HTTP authentication failed with status %d", resp.StatusCode)
	}

	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		d.status.Store(stream.StatusDisconnected)
		return fmt.Errorf("mjpeg: unexpected HTTP status %d", resp.StatusCode)
	}

	d.status.Store(stream.StatusConnected)

	contentType := resp.Header.Get("Content-Type")
	boundary := parseBoundary(contentType)

	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		defer resp.Body.Close()
		d.readLoop(resp.Body, boundary)
	}()

	return nil
}

// ReadPacket returns the next JPEG frame packet.
func (d *Driver) ReadPacket(ctx context.Context) (stream.Packet, error) {
	if !d.started.Load() {
		return stream.Packet{}, stream.ErrStreamNotStarted
	}

	select {
	case pkt, ok := <-d.packetChan:
		if !ok {
			return stream.Packet{}, stream.ErrStreamClosed
		}
		return pkt, nil
	case <-ctx.Done():
		return stream.Packet{}, ctx.Err()
	case <-d.ctx.Done():
		return stream.Packet{}, stream.ErrStreamClosed
	}
}

// Stop terminates the MJPEG stream and closes channels.
func (d *Driver) Stop() error {
	if !d.closed.CompareAndSwap(false, true) {
		return nil
	}

	d.status.Store(stream.StatusDisconnected)

	if d.cancel != nil {
		d.cancel()
	}

	d.wg.Wait()
	close(d.packetChan)
	return nil
}

func (d *Driver) readLoop(body io.Reader, boundary string) {
	if boundary != "" {
		mr := multipart.NewReader(body, boundary)
		for {
			if d.ctx.Err() != nil {
				return
			}
			part, err := mr.NextPart()
			if err != nil {
				if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
					return
				}
				// Fallback to boundary scanning if part parsing fails
				d.fallbackReadLoop(body, boundary)
				return
			}

			data, err := io.ReadAll(part)
			part.Close()
			if err != nil {
				d.status.Store(stream.StatusDegraded)
				continue
			}

			if len(data) > 0 && isJPEG(data) {
				d.enqueuePacket(data)
			}
		}
	} else {
		// No boundary provided in Content-Type header; use marker-based fallback
		d.fallbackReadLoop(body, "")
	}
}

// fallbackReadLoop parses JPEG frames directly using JPEG SOI (0xFFD8) and EOI (0xFFD9) markers
func (d *Driver) fallbackReadLoop(r io.Reader, boundary string) {
	reader := bufio.NewReader(r)

	for {
		if d.ctx.Err() != nil {
			return
		}

		frame, err := ReadJPEGFrame(reader, boundary)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
				return
			}
			d.status.Store(stream.StatusDegraded)
			time.Sleep(10 * time.Millisecond)
			continue
		}

		if len(frame) > 0 {
			d.enqueuePacket(frame)
		}
	}
}

func (d *Driver) enqueuePacket(frame []byte) {
	if d.closed.Load() {
		return
	}

	p := stream.Packet{
		Codec:      "mjpeg",
		Data:       append([]byte(nil), frame...),
		Timestamp:  time.Now(),
		IsKeyframe: true, // Every JPEG frame is an independent keyframe
		MediaType:  stream.MediaTypeVideo,
	}

	select {
	case d.packetChan <- p:
		if d.Status() == stream.StatusDegraded {
			d.status.Store(stream.StatusConnected)
		}
	default:
		d.status.Store(stream.StatusDegraded)
	}
}

// ReadJPEGFrame extracts a single JPEG frame by looking for 0xFFD8 (SOI) and 0xFFD9 (EOI).
func ReadJPEGFrame(r *bufio.Reader, boundary string) ([]byte, error) {
	// Find SOI marker (0xFF, 0xD8)
	for {
		b, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		if b == 0xFF {
			next, err := r.Peek(1)
			if err != nil {
				return nil, err
			}
			if next[0] == 0xD8 {
				_, _ = r.ReadByte() // Consume 0xD8
				break
			}
		}
	}

	var buf bytes.Buffer
	buf.Write([]byte{0xFF, 0xD8})

	// Read until EOI marker (0xFF, 0xD9)
	for {
		b, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		buf.WriteByte(b)

		if b == 0xFF {
			next, err := r.Peek(1)
			if err != nil {
				return nil, err
			}
			if next[0] == 0xD9 {
				nextByte, _ := r.ReadByte()
				buf.WriteByte(nextByte)
				break
			}
		}

		if buf.Len() > 10*1024*1024 { // 10MB sanity safety cap
			return nil, errors.New("mjpeg: frame exceeded maximum size limit")
		}
	}

	return buf.Bytes(), nil
}

func parseBoundary(contentType string) string {
	if contentType == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		// Fallback manual boundary extraction if media type parsing fails
		if idx := strings.Index(contentType, "boundary="); idx != -1 {
			b := contentType[idx+9:]
			if end := strings.IndexAny(b, "; \t\r\n"); end != -1 {
				b = b[:end]
			}
			return strings.Trim(b, "\"'")
		}
		return ""
	}
	return params["boundary"]
}

func isJPEG(b []byte) bool {
	return len(b) >= 4 && b[0] == 0xFF && b[1] == 0xD8
}

// ParseContentLength tries to parse a Content-Length header value safely.
func ParseContentLength(headerVal string) int64 {
	val := strings.TrimSpace(headerVal)
	if val == "" {
		return -1
	}
	n, err := strconv.ParseInt(val, 10, 64)
	if err != nil || n < 0 {
		return -1
	}
	return n
}
