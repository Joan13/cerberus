package rtsp

import (
	"context"
	"testing"
	"time"

	"cerberus/internal/stream"
)

func TestNewDriverValidation(t *testing.T) {
	_, err := NewDriver(Config{URL: ""})
	if err == nil {
		t.Error("expected error when URL is empty")
	}

	driver, err := NewDriver(Config{URL: "rtsp://localhost:8554/live"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if driver.Status() != stream.StatusDisconnected {
		t.Errorf("expected initial status disconnected, got %s", driver.Status())
	}
}

func TestParseCredentials(t *testing.T) {
	rawURL := "rtsp://admin:secret123@192.168.1.100:554/h264Preview_01_main"
	user, pass, clean, err := ParseCredentials(rawURL)
	if err != nil {
		t.Fatalf("failed to parse credentials: %v", err)
	}

	if user != "admin" {
		t.Errorf("expected user 'admin', got '%s'", user)
	}
	if pass != "secret123" {
		t.Errorf("expected pass 'secret123', got '%s'", pass)
	}
	if clean != "rtsp://192.168.1.100:554/h264Preview_01_main" {
		t.Errorf("expected clean URL without credentials, got '%s'", clean)
	}
}

func TestKeyframeDetection(t *testing.T) {
	h264IDR := []byte{0x65, 0x01, 0x02} // NAL type 5
	h264NonIDR := []byte{0x41, 0x01, 0x02} // NAL type 1
	h264SPS := []byte{0x67, 0x42, 0x00} // NAL type 7 (SPS)
	// FU-A: byte 0 has type 28 (0x5C or 0x7C). Byte 1 has S-bit (0x80) and inner type 5 (IDR) -> 0x85
	h264FUAIDR := []byte{0x7C, 0x85, 0x00, 0x01}
	// FU-A non-IDR: inner type 1 (non-IDR) -> 0x81
	h264FUANonIDR := []byte{0x7C, 0x81, 0x00, 0x01}
	// STAP-A: byte 0 has type 24 (0x78). Next 2 bytes = length (1), followed by NAL type 5 (0x65)
	h264STAPAIDR := []byte{0x78, 0x00, 0x01, 0x65}

	if !isH264Keyframe(h264IDR) {
		t.Error("expected H.264 IDR payload to be detected as keyframe")
	}
	if !isH264Keyframe(h264SPS) {
		t.Error("expected H.264 SPS payload to be detected as keyframe")
	}
	if !isH264Keyframe(h264FUAIDR) {
		t.Error("expected H.264 FU-A IDR fragment to be detected as keyframe")
	}
	if isH264Keyframe(h264FUANonIDR) {
		t.Error("expected H.264 FU-A non-IDR fragment to not be detected as keyframe")
	}
	if !isH264Keyframe(h264STAPAIDR) {
		t.Error("expected H.264 STAP-A IDR aggregation to be detected as keyframe")
	}
	if isH264Keyframe(h264NonIDR) {
		t.Error("expected H.264 non-IDR payload to not be detected as keyframe")
	}

	h265IDR := []byte{0x26, 0x01} // NAL type 19 (IDR_W_RADL)
	h265NonIDR := []byte{0x02, 0x01} // NAL type 1
	// H.265 FU: byte 0 has type 49 (49 << 1 = 98 = 0x62), byte 1 layer, byte 2 has type 19 (0x13)
	h265FUIDR := []byte{0x62, 0x01, 0x93}
	h265FUNonIDR := []byte{0x62, 0x01, 0x81}

	if !isH265Keyframe(h265IDR) {
		t.Error("expected H.265 IDR payload to be detected as keyframe")
	}
	if !isH265Keyframe(h265FUIDR) {
		t.Error("expected H.265 FU IDR fragment to be detected as keyframe")
	}
	if isH265Keyframe(h265FUNonIDR) {
		t.Error("expected H.265 FU non-IDR fragment to not be detected as keyframe")
	}
	if isH265Keyframe(h265NonIDR) {
		t.Error("expected H.265 non-IDR payload to not be detected as keyframe")
	}
}

func TestStartStopNotConnected(t *testing.T) {
	driver, err := NewDriver(Config{
		URL:            "rtsp://127.0.0.1:1554/nonexistent",
		ConnectTimeout: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("unexpected error creating driver: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	err = driver.Start(ctx)
	if err == nil {
		t.Error("expected start to fail for nonexistent server")
	}

	if driver.Status() != stream.StatusDisconnected {
		t.Errorf("expected status disconnected after failed connection, got %s", driver.Status())
	}

	_ = driver.Stop()
}

func TestRTSPStatusDegradedRecovery(t *testing.T) {
	driver, err := NewDriver(Config{
		URL:            "rtsp://localhost:8554/live",
		ReadBufferSize: 1,
	})
	if err != nil {
		t.Fatalf("failed to create driver: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	driver.ctx = ctx
	driver.cancel = cancel
	driver.status.Store(stream.StatusConnected)
	driver.started.Store(true)

	// 1. Enqueue first packet -> should succeed and remain Connected
	driver.enqueuePacket("h264", []byte{0x65, 0x01}, true)
	if driver.Status() != stream.StatusConnected {
		t.Fatalf("expected status connected, got %s", driver.Status())
	}

	// 2. Enqueue second packet without consuming first -> buffer overflow -> StatusDegraded
	driver.enqueuePacket("h264", []byte{0x65, 0x01}, true)
	if driver.Status() != stream.StatusDegraded {
		t.Fatalf("expected status degraded, got %s", driver.Status())
	}

	// 3. Consume packet from channel
	_, err = driver.ReadPacket(ctx)
	if err != nil {
		t.Fatalf("failed to read packet: %v", err)
	}

	// 4. Enqueue third packet -> space available -> status recovers to StatusConnected
	driver.enqueuePacket("h264", []byte{0x65, 0x01}, true)
	if driver.Status() != stream.StatusConnected {
		t.Fatalf("expected status to recover to connected, got %s", driver.Status())
	}
}

func TestTLSConfigInsecureOption(t *testing.T) {
	// 1. Default configuration for RTSPS (InsecureSkipVerify: false by default)
	d1, err := NewDriver(Config{
		URL:            "rtsps://127.0.0.1:1554/live",
		ConnectTimeout: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("failed to create driver: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_ = d1.Start(ctx)
	if d1.client != nil && d1.client.TLSConfig != nil && d1.client.TLSConfig.InsecureSkipVerify {
		t.Error("expected InsecureSkipVerify to be false by default for RTSPS")
	}

	// 2. Opt-in configuration (InsecureSkipVerify: true)
	d2, err := NewDriver(Config{
		URL:                "rtsps://127.0.0.1:1554/live",
		InsecureSkipVerify: true,
		ConnectTimeout:     10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("failed to create driver: %v", err)
	}

	_ = d2.Start(ctx)
	if d2.client == nil || d2.client.TLSConfig == nil || !d2.client.TLSConfig.InsecureSkipVerify {
		t.Error("expected InsecureSkipVerify to be true when explicitly configured")
	}
}


