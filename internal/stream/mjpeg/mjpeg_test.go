package mjpeg

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"cerberus/internal/stream"
)

// Fake JPEG payload: 0xFF, 0xD8 (SOI), some data, 0xFF, 0xD9 (EOI)
var fakeJPEG = []byte{0xFF, 0xD8, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0xFF, 0xD9}

func TestNewDriverValidation(t *testing.T) {
	_, err := NewDriver(Config{URL: ""})
	if err == nil {
		t.Error("expected error when URL is empty")
	}

	driver, err := NewDriver(Config{URL: "http://localhost:8080/mjpeg"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if driver.Status() != stream.StatusDisconnected {
		t.Errorf("expected initial status disconnected, got %s", driver.Status())
	}
}

func TestParseBoundary(t *testing.T) {
	tests := []struct {
		contentType string
		expected    string
	}{
		{"multipart/x-mixed-replace; boundary=myboundary", "myboundary"},
		{"multipart/x-mixed-replace; boundary=\"quoted_boundary\"", "quoted_boundary"},
		{"multipart/x-mixed-replace; boundary=boundary123; charset=utf-8", "boundary123"},
		{"invalid-header-without-boundary", ""},
		{"", ""},
	}

	for _, tt := range tests {
		got := parseBoundary(tt.contentType)
		if got != tt.expected {
			t.Errorf("parseBoundary(%q) = %q; want %q", tt.contentType, got, tt.expected)
		}
	}
}

func TestParseContentLength(t *testing.T) {
	if ParseContentLength("1024") != 1024 {
		t.Error("expected 1024")
	}
	if ParseContentLength("invalid") != -1 {
		t.Error("expected -1 for invalid number")
	}
	if ParseContentLength("-50") != -1 {
		t.Error("expected -1 for negative number")
	}
}

func TestReadJPEGFrameFallback(t *testing.T) {
	streamData := append([]byte("junk headers before frame\r\n\r\n"), fakeJPEG...)
	streamData = append(streamData, []byte("\r\n\r\nmore text")...)

	r := bufio.NewReader(bytes.NewReader(streamData))
	frame, err := ReadJPEGFrame(r, "--myboundary")
	if err != nil {
		t.Fatalf("failed to read JPEG frame: %v", err)
	}

	if !bytes.Equal(frame, fakeJPEG) {
		t.Errorf("extracted frame does not match expected JPEG bytes")
	}
}

func TestMJPEGStreamIntegration(t *testing.T) {
	boundary := "testboundary"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", fmt.Sprintf("multipart/x-mixed-replace; boundary=%s", boundary))
		w.WriteHeader(http.StatusOK)

		flusher, _ := w.(http.Flusher)

		for i := 0; i < 3; i++ {
			fmt.Fprintf(w, "--%s\r\n", boundary)
			fmt.Fprintf(w, "Content-Type: image/jpeg\r\n")
			fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(fakeJPEG))
			w.Write(fakeJPEG)
			fmt.Fprintf(w, "\r\n")
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}))
	defer server.Close()

	driver, err := NewDriver(Config{
		URL: server.URL,
	})
	if err != nil {
		t.Fatalf("failed to create driver: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	err = driver.Start(ctx)
	if err != nil {
		t.Fatalf("failed to start driver: %v", err)
	}

	if driver.Status() != stream.StatusConnected {
		t.Errorf("expected connected status, got %s", driver.Status())
	}

	pkt, err := driver.ReadPacket(ctx)
	if err != nil {
		t.Fatalf("failed to read packet: %v", err)
	}

	if pkt.Codec != "mjpeg" {
		t.Errorf("expected codec 'mjpeg', got '%s'", pkt.Codec)
	}
	if !pkt.IsKeyframe {
		t.Error("expected keyframe to be true for JPEG frame")
	}
	if !bytes.Equal(pkt.Data, fakeJPEG) {
		t.Error("packet payload does not match test JPEG data")
	}

	err = driver.Stop()
	if err != nil {
		t.Errorf("error stopping driver: %v", err)
	}
}

func TestMJPEGStreamFallbackIntegration(t *testing.T) {
	// Server sending stream WITHOUT Content-Length header to trigger fallback reader
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "multipart/x-mixed-replace")
		w.WriteHeader(http.StatusOK)

		flusher, _ := w.(http.Flusher)

		fmt.Fprintf(w, "--boundary\r\nContent-Type: image/jpeg\r\n\r\n")
		w.Write(fakeJPEG)
		fmt.Fprintf(w, "\r\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer server.Close()

	driver, err := NewDriver(Config{
		URL: server.URL,
	})
	if err != nil {
		t.Fatalf("failed to create driver: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	err = driver.Start(ctx)
	if err != nil {
		t.Fatalf("failed to start driver: %v", err)
	}

	pkt, err := driver.ReadPacket(ctx)
	if err != nil {
		t.Fatalf("failed to read packet from fallback reader: %v", err)
	}

	if pkt.Codec != "mjpeg" {
		t.Errorf("expected codec 'mjpeg', got '%s'", pkt.Codec)
	}
	if !bytes.Equal(pkt.Data, fakeJPEG) {
		t.Error("fallback packet payload does not match test JPEG data")
	}

	_ = driver.Stop()
}

func TestMJPEGStatusDegradedRecovery(t *testing.T) {
	frameChan := make(chan []byte)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=boundary")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		if flusher != nil {
			flusher.Flush()
		}

		for {
			select {
			case frame, ok := <-frameChan:
				if !ok {
					return
				}
				fmt.Fprintf(w, "--boundary\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(frame))
				w.Write(frame)
				fmt.Fprintf(w, "\r\n--boundary\r\n")
				if flusher != nil {
					flusher.Flush()
				}
			case <-r.Context().Done():
				return
			}
		}
	}))
	defer server.Close()
	defer close(frameChan)

	driver, err := NewDriver(Config{
		URL:            server.URL,
		ReadBufferSize: 10,
	})
	if err != nil {
		t.Fatalf("failed to create driver: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	err = driver.Start(ctx)
	if err != nil {
		t.Fatalf("failed to start driver: %v", err)
	}
	defer driver.Stop()

	// 1. Verify initially connected
	if driver.Status() != stream.StatusConnected {
		t.Fatalf("expected status connected, got %s", driver.Status())
	}

	// 2. Simulate a transient error degrading the status to StatusDegraded
	driver.status.Store(stream.StatusDegraded)
	if driver.Status() != stream.StatusDegraded {
		t.Fatalf("expected status degraded, got %s", driver.Status())
	}

	// 3. Send a valid frame over the stream
	frameChan <- fakeJPEG
	pkt, err := driver.ReadPacket(ctx)
	if err != nil {
		t.Fatalf("failed to read packet: %v", err)
	}
	if len(pkt.Data) == 0 {
		t.Fatal("empty packet payload")
	}

	// 4. Status must be restored to StatusConnected upon valid frame processing
	if driver.Status() != stream.StatusConnected {
		t.Fatalf("expected status to recover to connected after reading valid frame, got %s", driver.Status())
	}
}

