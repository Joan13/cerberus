package ssrf

import (
	"errors"
	"testing"
)

func TestValidateStreamURL_Allowed(t *testing.T) {
	validURLs := []string{
		"rtsp://192.168.1.100:554/live",
		"rtsps://camera.lan/stream1",
		"http://10.0.0.50:8080/mjpeg",
		"https://cctv.corp.internal/hls/live.m3u8",
	}

	for _, u := range validURLs {
		if err := ValidateStreamURL(u); err != nil {
			t.Errorf("expected URL %q to be valid, got: %v", u, err)
		}
	}
}

func TestValidateStreamURL_Blocked(t *testing.T) {
	blockedURLs := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"rtsp://127.0.0.1:554/live",
		"http://localhost:8080/admin",
		"http://169.254.1.1/device",
		"file:///etc/passwd",
		"ftp://192.168.1.1/test",
	}

	for _, u := range blockedURLs {
		if err := ValidateStreamURL(u); err == nil {
			t.Errorf("expected URL %q to be blocked by SSRF check, but it passed", u)
		}
	}
}

func TestValidateStreamURL_AllowLoopbackInDev(t *testing.T) {
	cfg := Config{AllowLoopback: true}
	loopbackURL := "http://localhost:9101/mjpeg"

	if err := ValidateStreamURL(loopbackURL, cfg); err != nil {
		t.Errorf("expected loopback to be allowed with AllowLoopback: true, got: %v", err)
	}

	// But metadata IP must STILL be blocked even if loopback is allowed!
	metadataURL := "http://169.254.169.254/latest/meta-data/"
	if err := ValidateStreamURL(metadataURL, cfg); !errors.Is(err, ErrBlockedHost) {
		t.Errorf("expected metadata IP to be blocked even with AllowLoopback: true, got: %v", err)
	}
}
