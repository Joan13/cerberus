// Package ingest connects configured cameras to the recording pipeline.
//
// Until this package existed the protocol drivers, the ring buffers and the
// recorder were all implemented but never joined up: nothing opened a camera,
// so no frame ever reached a buffer and every snapshot fell back to a
// placeholder. A Supervisor owns one session per enabled camera, keeps it
// connected, and fans each packet out to the camera's ring buffer (for
// pre-roll and stills) and to the recorder (for active recordings).
package ingest

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cerberus/internal/record/buffer"
	"cerberus/internal/stream"
	"cerberus/internal/stream/mjpeg"
	"cerberus/internal/stream/rtsp"
	"cerberus/internal/stream/store"
)

// PacketSink receives every packet read from a camera. The recorder implements it.
type PacketSink interface {
	IngestPacket(streamID string, pkt stream.Packet)
	RegisterRingBuffer(streamID string, rb *buffer.RingBuffer)
	UnregisterRingBuffer(streamID string)
}

// FrameObserver is notified of each decoded video packet, so features such as
// motion detection can run off the ingest path without owning the connection.
type FrameObserver interface {
	Observe(streamID string, pkt stream.Packet)
}

// Status is the externally visible health of one ingest session.
type Status struct {
	StreamID   string    `json:"stream_id"`
	State      string    `json:"state"`
	Error      string    `json:"error,omitempty"`
	Packets    int64     `json:"packets"`
	Keyframes  int64     `json:"keyframes"`
	LastPacket time.Time `json:"last_packet,omitempty"`
	Since      time.Time `json:"since"`
}

const (
	defaultBufferWindow = 10 * time.Second
	minBackoff          = 1 * time.Second
	maxBackoff          = 30 * time.Second
)

type session struct {
	streamID string
	name     string
	buf      *buffer.RingBuffer
	cancel   context.CancelFunc
	done     chan struct{}

	state      atomic.Value // string
	lastErr    atomic.Value // string
	packets    atomic.Int64
	keyframes  atomic.Int64
	lastPacket atomic.Value // time.Time
	since      time.Time

	// revision lets Sync notice that a camera's URL or credentials changed and
	// restart the session rather than leaving a stale connection running.
	revision string
}

// Supervisor keeps one ingest session per enabled camera.
type Supervisor struct {
	mu       sync.RWMutex
	sessions map[string]*session
	sink     PacketSink
	observer FrameObserver
	window   time.Duration
	closed   bool
}

// NewSupervisor creates a supervisor feeding sink. A nil sink is allowed; the
// ring buffers still fill, which is all a snapshot needs.
func NewSupervisor(sink PacketSink, window time.Duration) *Supervisor {
	if window <= 0 {
		window = defaultBufferWindow
	}
	return &Supervisor{
		sessions: make(map[string]*session),
		sink:     sink,
		window:   window,
	}
}

// SetObserver installs a frame observer. Safe to call before Sync.
func (s *Supervisor) SetObserver(o FrameObserver) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observer = o
}

// revisionOf captures everything that requires a reconnect when it changes.
func revisionOf(cfg store.StreamConfig) string {
	c := cfg.Credentials
	return strings.Join([]string{
		cfg.URL,
		string(cfg.Protocol),
		string(c.Type),
		c.Username,
		c.Password,
		c.Token,
	}, "\x00")
}

// Sync brings the running sessions in line with the configured cameras: it
// starts one for every enabled camera, stops the rest, and restarts any whose
// connection details changed.
func (s *Supervisor) Sync(configs []store.StreamConfig) {
	wanted := make(map[string]store.StreamConfig, len(configs))
	for _, cfg := range configs {
		if cfg.Enabled && cfg.ID != "" {
			wanted[cfg.ID] = cfg
		}
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}

	var toStop []*session
	for id, sess := range s.sessions {
		cfg, keep := wanted[id]
		if !keep || sess.revision != revisionOf(cfg) {
			toStop = append(toStop, sess)
			delete(s.sessions, id)
		}
	}

	var toStart []store.StreamConfig
	for id, cfg := range wanted {
		if _, running := s.sessions[id]; !running {
			toStart = append(toStart, cfg)
		}
	}
	s.mu.Unlock()

	for _, sess := range toStop {
		s.teardown(sess)
	}
	for _, cfg := range toStart {
		s.start(cfg)
	}
}

func (s *Supervisor) start(cfg store.StreamConfig) {
	ctx, cancel := context.WithCancel(context.Background())
	sess := &session{
		streamID: cfg.ID,
		name:     cfg.Name,
		buf:      buffer.NewRingBuffer(s.window),
		cancel:   cancel,
		done:     make(chan struct{}),
		since:    time.Now().UTC(),
		revision: revisionOf(cfg),
	}
	sess.state.Store(string(stream.StatusDisconnected))

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cancel()
		return
	}
	s.sessions[cfg.ID] = sess
	sink, observer := s.sink, s.observer
	s.mu.Unlock()

	if sink != nil {
		sink.RegisterRingBuffer(cfg.ID, sess.buf)
	}

	go s.run(ctx, sess, cfg, sink, observer)
}

func (s *Supervisor) teardown(sess *session) {
	sess.cancel()
	<-sess.done

	s.mu.RLock()
	sink := s.sink
	s.mu.RUnlock()
	if sink != nil {
		sink.UnregisterRingBuffer(sess.streamID)
	}
}

// run keeps a single camera connected, reconnecting with capped backoff. A
// camera that rejects our credentials is retried too, but slowly: the fix is a
// configuration change, and hammering it just locks accounts out.
func (s *Supervisor) run(
	ctx context.Context,
	sess *session,
	cfg store.StreamConfig,
	sink PacketSink,
	observer FrameObserver,
) {
	defer close(sess.done)

	backoff := minBackoff
	for {
		if ctx.Err() != nil {
			return
		}

		err := s.connectAndRead(ctx, sess, cfg, sink, observer)
		if ctx.Err() != nil {
			sess.state.Store(string(stream.StatusDisconnected))
			return
		}

		if err != nil {
			sess.lastErr.Store(err.Error())
		}
		if sess.stateString() != string(stream.StatusUnauthorized) {
			sess.state.Store(string(stream.StatusDisconnected))
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}

		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (s *Supervisor) connectAndRead(
	ctx context.Context,
	sess *session,
	cfg store.StreamConfig,
	sink PacketSink,
	observer FrameObserver,
) error {
	src, err := newSource(cfg)
	if err != nil {
		return err
	}

	if err := src.Start(ctx); err != nil {
		sess.state.Store(string(src.Status()))
		return err
	}
	defer func() { _ = src.Stop() }()

	sess.state.Store(string(stream.StatusConnected))
	sess.lastErr.Store("")

	for {
		pkt, err := src.ReadPacket(ctx)
		if err != nil {
			sess.state.Store(string(src.Status()))
			return err
		}

		sess.buf.Push(pkt)
		sess.packets.Add(1)
		if pkt.IsKeyframe {
			sess.keyframes.Add(1)
		}
		sess.lastPacket.Store(time.Now().UTC())
		sess.state.Store(string(stream.StatusConnected))

		if sink != nil {
			sink.IngestPacket(sess.streamID, pkt)
		}
		if observer != nil {
			observer.Observe(sess.streamID, pkt)
		}
	}
}

// newSource builds the protocol driver for a camera, folding stored
// credentials into the request the way each protocol expects them.
func newSource(cfg store.StreamConfig) (stream.StreamSource, error) {
	switch cfg.Protocol {
	case store.ProtocolMJPEG:
		headers := map[string]string{}
		if cfg.Credentials.Type == store.CredBearer && cfg.Credentials.Token != "" {
			headers["Authorization"] = "Bearer " + cfg.Credentials.Token
		}
		return mjpeg.NewDriver(mjpeg.Config{
			URL:     applyURLCredentials(cfg),
			Headers: headers,
		})

	case store.ProtocolRTSP, store.ProtocolRTSPS:
		return rtsp.NewDriver(rtsp.Config{
			URL:       applyURLCredentials(cfg),
			Transport: rtsp.TransportTCP,
			// A camera with a self-signed certificate is the norm on a closed
			// site network; refusing it would make RTSPS unusable here.
			InsecureSkipVerify: cfg.Protocol == store.ProtocolRTSPS,
			ConnectTimeout:     10 * time.Second,
		})

	default:
		return nil, fmt.Errorf("ingest: unsupported protocol %q", cfg.Protocol)
	}
}

// applyURLCredentials embeds username/password in the URL, which is how both
// gortsplib and net/http expect to receive them.
func applyURLCredentials(cfg store.StreamConfig) string {
	c := cfg.Credentials
	if c.Username == "" || (c.Type != store.CredBasic && c.Type != store.CredDigest && c.Type != store.CredInURL) {
		return cfg.URL
	}

	u, err := url.Parse(cfg.URL)
	if err != nil {
		return cfg.URL
	}
	if u.User != nil && u.User.Username() != "" {
		return cfg.URL // already carries credentials
	}
	if c.Password == "" {
		u.User = url.User(c.Username)
	} else {
		u.User = url.UserPassword(c.Username, c.Password)
	}
	return u.String()
}

func (s *session) stateString() string {
	v, _ := s.state.Load().(string)
	return v
}

// Buffer returns the ring buffer for a camera, or nil when it is not ingesting.
func (s *Supervisor) Buffer(streamID string) *buffer.RingBuffer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if sess, ok := s.sessions[streamID]; ok {
		return sess.buf
	}
	return nil
}

// HasFrame reports whether a genuine decoded frame is available for a camera.
func (s *Supervisor) HasFrame(streamID string) bool {
	buf := s.Buffer(streamID)
	if buf == nil {
		return false
	}
	_, ok := buf.GetLastKeyframe()
	return ok
}

// Status reports one session's health.
func (s *Supervisor) Status(streamID string) (Status, bool) {
	s.mu.RLock()
	sess, ok := s.sessions[streamID]
	s.mu.RUnlock()
	if !ok {
		return Status{}, false
	}
	return sess.snapshot(), true
}

// Statuses reports every running session.
func (s *Supervisor) Statuses() []Status {
	s.mu.RLock()
	out := make([]Status, 0, len(s.sessions))
	for _, sess := range s.sessions {
		out = append(out, sess.snapshot())
	}
	s.mu.RUnlock()
	return out
}

func (s *session) snapshot() Status {
	errStr, _ := s.lastErr.Load().(string)
	last, _ := s.lastPacket.Load().(time.Time)
	return Status{
		StreamID:   s.streamID,
		State:      s.stateString(),
		Error:      errStr,
		Packets:    s.packets.Load(),
		Keyframes:  s.keyframes.Load(),
		LastPacket: last,
		Since:      s.since,
	}
}

// Close stops every session.
func (s *Supervisor) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	sessions := make([]*session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.sessions = map[string]*session{}
	s.mu.Unlock()

	for _, sess := range sessions {
		s.teardown(sess)
	}
}
