package motion

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os/exec"
	"testing"
	"time"

	"cerberus/internal/stream"
)

// frame renders a grey field with a filled rectangle at (x,y), which is enough
// to move a measurable share of the comparison grid.
func frame(t *testing.T, x, y, size int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for py := 0; py < 180; py++ {
		for px := 0; px < 320; px++ {
			img.Set(px, py, color.RGBA{R: 40, G: 40, B: 40, A: 255})
		}
	}
	for py := y; py < y+size && py < 180; py++ {
		for px := x; px < x+size && px < 320; px++ {
			img.Set(px, py, color.RGBA{R: 240, G: 240, B: 240, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.Bytes()
}

func h264Frame(t *testing.T, x, y, size int) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not found in PATH; skipping H.264 motion test")
	}
	jpgData := frame(t, x, y, size)
	cmd := exec.Command("ffmpeg",
		"-hide_banner", "-loglevel", "error",
		"-f", "mjpeg",
		"-i", "pipe:0",
		"-vframes", "1",
		"-c:v", "libx264",
		"-f", "h264",
		"-",
	)
	cmd.Stdin = bytes.NewReader(jpgData)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("failed to encode h264 frame: %v", err)
	}
	return out
}

func pkt(data []byte, codec string) stream.Packet {
	return stream.Packet{
		Codec:      codec,
		Data:       data,
		Timestamp:  time.Now().UTC(),
		IsKeyframe: true,
		MediaType:  stream.MediaTypeVideo,
	}
}

func newTestDetector() *Detector {
	return New(Config{
		CellDelta:    10,
		AreaFraction: 0.05,
		Cooldown:     20 * time.Millisecond,
		MinInterval:  1 * time.Millisecond,
		GridW:        8,
		GridH:        8,
	})
}

func TestDetector_IgnoresUnarmedCameras(t *testing.T) {
	d := newTestDetector()
	called := false
	d.OnChange(func(_ string, _ bool) { called = true })

	d.Observe("cam1", pkt(frame(t, 0, 0, 60), "mjpeg"))
	d.Observe("cam1", pkt(frame(t, 120, 90, 60), "mjpeg"))

	if called {
		t.Error("unarmed camera must not trigger OnChange")
	}
}

func TestDetector_FiresOnMovementAndClearsWhenStill(t *testing.T) {
	d := newTestDetector()
	events := []bool{}
	d.OnChange(func(_ string, active bool) {
		events = append(events, active)
	})
	d.Arm("cam1", true)

	still := frame(t, 0, 0, 0)
	d.Observe("cam1", pkt(still, "mjpeg")) // first frame: nothing to compare against
	if len(events) != 0 {
		t.Fatalf("first frame must not trigger, got %d events", len(events))
	}

	time.Sleep(5 * time.Millisecond)
	// A 60x60 white block inside a 320x180 frame covers ~6% of the area.
	d.Observe("cam1", pkt(frame(t, 180, 100, 60), "mjpeg"))
	if len(events) != 1 || !events[0] {
		t.Fatalf("expected motion start event, got %v", events)
	}

	time.Sleep(30 * time.Millisecond)
	d.Observe("cam1", pkt(still, "mjpeg"))
	time.Sleep(30 * time.Millisecond)
	d.Observe("cam1", pkt(still, "mjpeg"))

	if len(events) != 2 || events[1] {
		t.Fatalf("expected motion stop event, got %v", events)
	}
}

func TestDetector_ReportsUndecodableCodecInsteadOfSilentlyNeverTriggering(t *testing.T) {
	d := newTestDetector()
	d.Arm("cam1", true)

	d.Observe("cam1", pkt([]byte{0x00, 0x00, 0x01, 0x65}, "vp9"))

	st := d.State("cam1")
	if st.Supported {
		t.Error("vp9 cannot be compared without a video decoder")
	}
	if st.Reason == "" {
		t.Error("an unsupported codec must explain itself, not fail silently")
	}
}

func TestDetector_H264MotionDetection(t *testing.T) {
	d := newTestDetector()
	d.Arm("cam-h264", true)

	stillH264 := h264Frame(t, 0, 0, 0)
	motionH264 := h264Frame(t, 100, 50, 60)

	d.Observe("cam-h264", pkt(stillH264, "h264"))
	st1 := d.State("cam-h264")
	if !st1.Supported {
		t.Fatalf("h264 should be supported, got reason: %s", st1.Reason)
	}
	if st1.Active {
		t.Error("should not be active on first frame")
	}

	time.Sleep(10 * time.Millisecond)
	d.Observe("cam-h264", pkt(motionH264, "h264"))
	st2 := d.State("cam-h264")
	if !st2.Active {
		t.Errorf("expected motion to be active on H.264 movement, score: %f", st2.Score)
	}
}

func TestDetector_DisarmingClearsState(t *testing.T) {
	d := newTestDetector()
	d.Arm("cam1", true)
	d.Observe("cam1", pkt(frame(t, 10, 10, 60), "mjpeg"))
	d.Observe("cam1", pkt(frame(t, 180, 100, 60), "mjpeg"))

	d.Arm("cam1", false)

	st := d.State("cam1")
	if st.Active || st.Armed {
		t.Errorf("disarming must clear motion state, got %+v", st)
	}
	if len(d.ArmedStreams()) != 0 {
		t.Error("no camera should remain armed")
	}
}

func TestDetector_ExclusionZones(t *testing.T) {
	d := newTestDetector()
	d.Arm("cam-zone", true)

	// Configure an exclusion zone covering the top-left quadrant (0.0 to 0.5)
	cfg := CameraConfig{
		Threshold:   10,
		MinArea:     0.02,
		MinDuration: 0,
		Cooldown:    time.Nanosecond,
		ExclusionZones: []ExclusionZone{
			{
				ID:     "top-left-mask",
				Label  : "Blocked Tree/Road",
				X:      0.0,
				Y:      0.0,
				Width:  0.5,
				Height: 0.5,
			},
		},
	}
	d.SetCameraConfig("cam-zone", cfg)

	// First baseline frame
	still := frame(t, 0, 0, 0)
	d.Observe("cam-zone", pkt(still, "mjpeg"))

	// Movement strictly inside the masked top-left quadrant (x=20, y=20, size=50)
	maskedMotion := frame(t, 20, 20, 50)
	d.Observe("cam-zone", pkt(maskedMotion, "mjpeg"))

	if d.State("cam-zone").Active {
		t.Errorf("motion inside exclusion zone must be ignored, score: %f", d.State("cam-zone").Score)
	}

	// Movement in the bottom-right unmasked area (x=200, y=100, size=60)
	unmaskedMotion := frame(t, 200, 100, 60)
	d.Observe("cam-zone", pkt(unmaskedMotion, "mjpeg"))

	if !d.State("cam-zone").Active {
		t.Fatalf("motion in unmasked area must trigger active state, score: %f", d.State("cam-zone").Score)
	}
}

func TestDetector_PerCameraSensitivityTuning(t *testing.T) {
	d := newTestDetector()
	d.Arm("cam-sens", true)

	// High MinArea requires a massive change across 50% of the cells
	cfg := CameraConfig{
		Threshold:   12,
		MinArea:     0.50, // Requires 50% screen change
		MinDuration: 0,
		Cooldown:    time.Nanosecond,
	}
	d.SetCameraConfig("cam-sens", cfg)

	still := frame(t, 0, 0, 0)
	d.Observe("cam-sens", pkt(still, "mjpeg"))

	// A small box (40x40 out of 320x180 = ~2% of screen) should NOT trigger when MinArea is 50%
	d.Observe("cam-sens", pkt(frame(t, 100, 50, 40), "mjpeg"))
	if d.State("cam-sens").Active {
		t.Errorf("small movement (score %f) should not trigger under MinArea 0.50", d.State("cam-sens").Score)
	}

	// Lower the MinArea live on the fly without restart to 1%
	cfg.MinArea = 0.01
	d.SetCameraConfig("cam-sens", cfg)

	d.Observe("cam-sens", pkt(frame(t, 180, 100, 60), "mjpeg"))
	if !d.State("cam-sens").Active {
		t.Error("motion should trigger after live sensitivity update to MinArea 0.01")
	}
}

