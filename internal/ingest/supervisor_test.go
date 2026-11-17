package ingest

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"cerberus/internal/record/buffer"
	"cerberus/internal/stream"
	"cerberus/internal/stream/store"
)

func jpegFrame(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 36))
	for y := 0; y < 36; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: shade, G: shade, B: shade, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.Bytes()
}

// mjpegServer serves an endless multipart JPEG stream, the way a real camera does.
func mjpegServer(t *testing.T) *httptest.Server {
	t.Helper()
	frames := [][]byte{jpegFrame(t, 30), jpegFrame(t, 200)}

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)

		for i := 0; ; i++ {
			f := frames[i%len(frames)]
			_, err := fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(f))
			if err != nil {
				return
			}
			if _, err := w.Write(f); err != nil {
				return
			}
			if _, err := w.Write([]byte("\r\n")); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}

			select {
			case <-r.Context().Done():
				return
			case <-time.After(15 * time.Millisecond):
			}
		}
	}))
}

// recordingSink stands in for the recorder.
type recordingSink struct {
	mu      sync.Mutex
	packets int
	buffers map[string]*buffer.RingBuffer
}

func newSink() *recordingSink {
	return &recordingSink{buffers: map[string]*buffer.RingBuffer{}}
}

func (s *recordingSink) IngestPacket(_ string, _ stream.Packet) {
	s.mu.Lock()
	s.packets++
	s.mu.Unlock()
}

func (s *recordingSink) RegisterRingBuffer(id string, rb *buffer.RingBuffer) {
	s.mu.Lock()
	s.buffers[id] = rb
	s.mu.Unlock()
}

func (s *recordingSink) UnregisterRingBuffer(id string) {
	s.mu.Lock()
	delete(s.buffers, id)
	s.mu.Unlock()
}

func (s *recordingSink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.packets
}

func (s *recordingSink) registered(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.buffers[id]
	return ok
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestSupervisor_IngestsRealFramesIntoBufferAndRecorder(t *testing.T) {
	srv := mjpegServer(t)
	defer srv.Close()

	sink := newSink()
	sup := NewSupervisor(sink, 2*time.Second)
	defer sup.Close()

	cfg := store.StreamConfig{
		ID:       "cam1",
		Name:     "Lobby",
		URL:      srv.URL,
		Protocol: store.ProtocolMJPEG,
		Enabled:  true,
	}
	sup.Sync([]store.StreamConfig{cfg})

	waitFor(t, "a decoded frame to reach the ring buffer", func() bool { return sup.HasFrame("cam1") })

	if !sink.registered("cam1") {
		t.Error("the recorder must be given the camera's ring buffer so pre-roll works")
	}
	if sink.count() == 0 {
		t.Error("expected packets to be forwarded to the recorder")
	}

	st, ok := sup.Status("cam1")
	if !ok || st.State != string(stream.StatusConnected) {
		t.Fatalf("expected a connected session, got %+v", st)
	}
	if st.Packets == 0 {
		t.Error("expected the session to count the packets it read")
	}

	// The buffered keyframe must be the real JPEG, not a placeholder.
	kf, ok := sup.Buffer("cam1").GetLastKeyframe()
	if !ok {
		t.Fatal("expected a keyframe in the buffer")
	}
	if _, err := jpeg.Decode(bytes.NewReader(kf.Data)); err != nil {
		t.Errorf("buffered frame is not a decodable image: %v", err)
	}
}

func TestSupervisor_StopsSessionWhenCameraIsDisabled(t *testing.T) {
	srv := mjpegServer(t)
	defer srv.Close()

	sup := NewSupervisor(newSink(), time.Second)
	defer sup.Close()

	cfg := store.StreamConfig{
		ID: "cam1", Name: "Lobby", URL: srv.URL,
		Protocol: store.ProtocolMJPEG, Enabled: true,
	}
	sup.Sync([]store.StreamConfig{cfg})
	waitFor(t, "the session to connect", func() bool { return sup.HasFrame("cam1") })

	cfg.Enabled = false
	sup.Sync([]store.StreamConfig{cfg})

	if _, ok := sup.Status("cam1"); ok {
		t.Error("a disabled camera must not keep an open connection")
	}
	if sup.Buffer("cam1") != nil {
		t.Error("a stopped session must release its buffer")
	}
}

func TestSupervisor_ReconnectsRatherThanGivingUp(t *testing.T) {
	sup := NewSupervisor(newSink(), time.Second)
	defer sup.Close()

	// Nothing is listening here, so the session must keep retrying and report
	// why instead of silently disappearing.
	sup.Sync([]store.StreamConfig{{
		ID: "cam1", Name: "Dead", URL: "http://127.0.0.1:1/stream",
		Protocol: store.ProtocolMJPEG, Enabled: true,
	}})

	waitFor(t, "the failure to be reported", func() bool {
		st, ok := sup.Status("cam1")
		return ok && st.State == string(stream.StatusDisconnected) && st.Error != ""
	})

	if sup.HasFrame("cam1") {
		t.Error("an unreachable camera must not claim to have a frame")
	}
}

func TestApplyURLCredentials_EmbedsStoredLoginWithoutClobbering(t *testing.T) {
	got := applyURLCredentials(store.StreamConfig{
		URL:         "rtsp://10.0.0.5:554/ch1",
		Credentials: store.Credentials{Type: store.CredBasic, Username: "admin", Password: "p@ss"},
	})
	if got != "rtsp://admin:p%40ss@10.0.0.5:554/ch1" {
		t.Errorf("credentials were not embedded correctly: %s", got)
	}

	// A URL that already carries credentials wins: it is what the operator typed.
	got = applyURLCredentials(store.StreamConfig{
		URL:         "rtsp://someone:else@10.0.0.5:554/ch1",
		Credentials: store.Credentials{Type: store.CredBasic, Username: "admin", Password: "x"},
	})
	if got != "rtsp://someone:else@10.0.0.5:554/ch1" {
		t.Errorf("an explicit URL login must not be overwritten: %s", got)
	}
}
