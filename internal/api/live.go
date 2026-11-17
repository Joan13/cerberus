package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"cerberus/internal/restream"
	"cerberus/internal/stream"

	"github.com/google/uuid"
)

// The restream hub tracked subscribers and fanned packets out to them, but
// nothing ever listened on a socket, so the endpoints it advertised pointed at
// nothing and no peer could ever connect. This is that missing transport: an
// HTTP multipart MJPEG endpoint a browser can consume with a plain <img>.

const mjpegBoundary = "cerberusframe"

// broadcaster forwards every ingested packet to the restream hub and to the
// motion detector, so one read of the camera serves recording, redistribution
// and analysis.
type broadcaster struct{ srv *Server }

func (b broadcaster) Observe(streamID string, pkt stream.Packet) {
	if b.srv.tracker.IsEnabled() && !pkt.Timestamp.IsZero() {
		b.srv.tracker.RecordFanOut(streamID, time.Since(pkt.Timestamp))
	}
	b.srv.restreamHub.BroadcastPacket(streamID, pkt)

	if b.srv.tracker.IsEnabled() {
		t0 := time.Now()
		b.srv.motion.Observe(streamID, pkt)
		b.srv.tracker.RecordMotion(streamID, time.Since(t0))
	} else {
		b.srv.motion.Observe(streamID, pkt)
	}
}

func isJPEGCodec(codec string) bool {
	c := strings.ToLower(codec)
	return strings.Contains(c, "jpeg") || strings.Contains(c, "jpg")
}

type rtspSharedWorker struct {
	streamID  string
	rtspURL   string
	cancel    context.CancelFunc
	done      chan struct{}
	refCount  int
	idleTimer *time.Timer
}

type rtspPullerManager struct {
	mu      sync.Mutex
	srv     *Server
	workers map[string]*rtspSharedWorker
}

func newRTSPPullerManager(srv *Server) *rtspPullerManager {
	return &rtspPullerManager{
		srv:     srv,
		workers: make(map[string]*rtspSharedWorker),
	}
}

func (m *rtspPullerManager) Acquire(streamID, rtspURL string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	w, exists := m.workers[streamID]
	if exists {
		if w.idleTimer != nil {
			w.idleTimer.Stop()
			w.idleTimer = nil
		}
		w.refCount++
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	w = &rtspSharedWorker{
		streamID: streamID,
		rtspURL:  rtspURL,
		cancel:   cancel,
		done:     make(chan struct{}),
		refCount: 1,
	}
	m.workers[streamID] = w

	go m.runWorker(ctx, w)
}

func (m *rtspPullerManager) Release(streamID string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	w, exists := m.workers[streamID]
	if !exists {
		return
	}

	w.refCount--
	if w.refCount <= 0 {
		w.idleTimer = time.AfterFunc(5*time.Second, func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if w.refCount <= 0 {
				w.cancel()
				delete(m.workers, streamID)
			}
		})
	}
}

func (m *rtspPullerManager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()

	for id, w := range m.workers {
		if w.idleTimer != nil {
			w.idleTimer.Stop()
		}
		w.cancel()
		delete(m.workers, id)
	}
}

func (m *rtspPullerManager) runWorker(ctx context.Context, w *rtspSharedWorker) {
	defer close(w.done)

	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-rtsp_transport", "tcp",
		"-i", w.rtspURL,
		"-an",
		"-c:v", "mjpeg",
		"-q:v", "5",
		"-f", "mjpeg",
		"-",
	)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.srv.restreamHub.SignalUpstreamFailure(w.streamID, err.Error())
		return
	}
	if err := cmd.Start(); err != nil {
		m.srv.restreamHub.SignalUpstreamFailure(w.streamID, err.Error())
		return
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	readBuf := make([]byte, 32*1024)
	var streamBuf []byte

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		n, err := stdout.Read(readBuf)
		if n > 0 {
			streamBuf = append(streamBuf, readBuf[:n]...)

			for {
				soi := bytes.Index(streamBuf, []byte{0xFF, 0xD8})
				if soi == -1 {
					if len(streamBuf) > 1 {
						streamBuf = streamBuf[len(streamBuf)-1:]
					}
					break
				}
				if soi > 0 {
					streamBuf = streamBuf[soi:]
				}

				eoi := bytes.Index(streamBuf[2:], []byte{0xFF, 0xD9})
				if eoi == -1 {
					if len(streamBuf) > 5*1024*1024 {
						streamBuf = nil
					}
					break
				}
				frameEnd := 2 + eoi + 2
				frame := make([]byte, frameEnd)
				copy(frame, streamBuf[:frameEnd])
				streamBuf = streamBuf[frameEnd:]

				frameTs := time.Now()
				framePkt := stream.Packet{
					MediaType:  stream.MediaTypeVideo,
					Codec:      "mjpeg",
					Data:       frame,
					Timestamp:  frameTs,
					IsKeyframe: true,
				}

				if m.srv.tracker.IsEnabled() {
					m.srv.tracker.RecordFanOut(w.streamID, time.Since(frameTs))
					t0 := time.Now()
					m.srv.motion.Observe(w.streamID, framePkt)
					m.srv.tracker.RecordMotion(w.streamID, time.Since(t0))
				} else {
					m.srv.motion.Observe(w.streamID, framePkt)
				}

				// Broadcast to all active downstream subscribers (1:N Fan-Out)
				m.srv.restreamHub.BroadcastPacket(w.streamID, framePkt)
			}
		}
		if err != nil {
			m.srv.restreamHub.SignalUpstreamFailure(w.streamID, err.Error())
			return
		}
	}
}

// handleLiveStream serves a camera feed with 1:N fan-out.
func (s *Server) handleLiveStream(w http.ResponseWriter, r *http.Request, streamID string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cfg, err := s.store.Get(streamID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	isRTSP := cfg.Protocol == "RTSP" || strings.HasPrefix(strings.ToLower(cfg.URL), "rtsp://")
	isStreamCopy := isRTSP && (r.URL.Query().Get("copy") == "1" || r.URL.Query().Get("copy") == "true" || r.URL.Query().Get("format") == "raw" || r.URL.Query().Get("format") == "h264")

	identity := r.RemoteAddr
	if ua := r.Header.Get("User-Agent"); ua != "" {
		identity = fmt.Sprintf("%s (%s)", r.RemoteAddr, shortUA(ua))
	}

	isInternal := r.URL.Query().Get("viewer") == "wall" || r.URL.Query().Get("internal") == "1" || r.URL.Query().Get("internal") == "true"

	s.ensureRestream(streamID)
	clientID := uuid.NewString()
	client, err := s.restreamHub.SubscribeClient(
		streamID, clientID, identity, r.URL.Query().Get("token"), isInternal,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	defer func() { _ = s.restreamHub.DisconnectClient(streamID, clientID) }()

	// If direct stream-copy mode requested for RTSP, forward native packets without transcoding (RS-08)
	if isStreamCopy {
		s.streamCopyNative(w, r, flusher, client, streamID)
		return
	}

	// For RTSP MJPEG viewers: acquire single upstream puller (1:N fanout, RS-07)
	if isRTSP {
		s.rtspPullers.Acquire(streamID, cfg.URL)
		defer s.rtspPullers.Release(streamID)
		s.motion.SetSupported(streamID, true, "")
	}

	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary="+mjpegBoundary)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)

	// Open with the buffered keyframe so the viewer sees a picture immediately
	if buf := s.ingest.Buffer(streamID); buf != nil {
		if kf, ok := buf.GetLastKeyframe(); ok && isJPEGCodec(kf.Codec) {
			if err := writeMJPEGFrame(w, rc, flusher, kf.Data); err != nil {
				return
			}
		}
	}

	idle := time.NewTimer(30 * time.Second)
	defer idle.Stop()

	for {
		select {
		case <-r.Context().Done():
			return

		case pkt, open := <-client.Packets():
			if !open {
				return
			}
			if !isJPEGCodec(pkt.Codec) {
				continue
			}
			if err := writeMJPEGFrame(w, rc, flusher, pkt.Data); err != nil {
				return
			}
			if s.tracker.IsEnabled() && !pkt.Timestamp.IsZero() {
				s.tracker.RecordEgress(streamID, time.Since(pkt.Timestamp))
			}
			if !idle.Stop() {
				<-idle.C
			}
			idle.Reset(30 * time.Second)

		case <-idle.C:
			return
		}
	}
}

func (s *Server) streamCopyNative(
	w http.ResponseWriter,
	r *http.Request,
	flusher http.Flusher,
	client *restream.ActiveClient,
	streamID string,
) {
	w.Header().Set("Content-Type", "video/x-h264")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)

	for {
		select {
		case <-r.Context().Done():
			return
		case pkt, open := <-client.Packets():
			if !open {
				return
			}
			if len(pkt.Data) == 0 {
				continue
			}
			if err := rc.SetWriteDeadline(time.Now().Add(frameWriteTimeout)); err != nil &&
				!errors.Is(err, http.ErrNotSupported) {
				return
			}
			if _, err := w.Write(pkt.Data); err != nil {
				return
			}
			flusher.Flush()
			if s.tracker.IsEnabled() && !pkt.Timestamp.IsZero() {
				s.tracker.RecordEgress(streamID, time.Since(pkt.Timestamp))
			}
		}
	}
}

const frameWriteTimeout = 10 * time.Second

func writeMJPEGFrame(
	w http.ResponseWriter,
	rc *http.ResponseController,
	flusher http.Flusher,
	data []byte,
) error {
	if err := rc.SetWriteDeadline(time.Now().Add(frameWriteTimeout)); err != nil &&
		!errors.Is(err, http.ErrNotSupported) {
		return err
	}
	if _, err := fmt.Fprintf(
		w,
		"--%s\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n",
		mjpegBoundary, len(data),
	); err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if _, err := w.Write([]byte("\r\n")); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

// shortUA keeps the peer list readable: a full user-agent string is noise.
func shortUA(ua string) string {
	for _, name := range []string{"Firefox", "Edg", "Chrome", "Safari", "curl", "VLC", "ffmpeg"} {
		if strings.Contains(ua, name) {
			return name
		}
	}
	if len(ua) > 24 {
		return ua[:24]
	}
	return ua
}

