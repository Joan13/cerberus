package measure

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTrackerDisabledIsNoOp(t *testing.T) {
	tracker := NewTracker()
	if tracker.IsEnabled() {
		t.Fatal("expected new tracker to be disabled by default")
	}

	// Recording should not panic or accumulate data
	tracker.RecordFanOut("cam-1", 50*time.Microsecond)
	tracker.RecordEgress("cam-1", 100*time.Microsecond)
	tracker.RecordMotion("cam-1", 1*time.Millisecond)

	summaries := tracker.CollectSummaries(1 * time.Second)
	if len(summaries) != 0 {
		t.Fatalf("expected 0 summaries when disabled, got %d", len(summaries))
	}
}

func TestTrackerEnabledCollectsMetrics(t *testing.T) {
	tracker := NewTracker()
	tracker.Enable(100 * time.Millisecond)
	defer tracker.Disable()

	if !tracker.IsEnabled() {
		t.Fatal("expected tracker to be enabled")
	}

	tracker.SetResolver(func(id string) string {
		if id == "cam-1" {
			return "Entrance HD"
		}
		return id
	})

	var buf bytes.Buffer
	tracker.SetOutput(&buf)

	// Simulate 100 frames
	for i := 1; i <= 100; i++ {
		tracker.RecordFanOut("cam-1", time.Duration(i)*time.Microsecond)
		tracker.RecordMotion("cam-1", time.Duration(i)*10*time.Microsecond)
		if i%2 == 0 {
			tracker.RecordEgress("cam-1", time.Duration(i)*50*time.Microsecond)
		}
	}

	summaries := tracker.reportOnce(1 * time.Second)
	if len(summaries) != 1 {
		t.Fatalf("expected 1 summary, got %d", len(summaries))
	}

	s := summaries[0]
	if s.StreamID != "cam-1" {
		t.Errorf("expected StreamID cam-1, got %s", s.StreamID)
	}
	if s.StreamName != "Entrance HD" {
		t.Errorf("expected StreamName Entrance HD, got %s", s.StreamName)
	}
	if s.PacketCount != 100 {
		t.Errorf("expected PacketCount 100, got %d", s.PacketCount)
	}
	if s.ClientWrites != 50 {
		t.Errorf("expected ClientWrites 50, got %d", s.ClientWrites)
	}
	if s.FanOutMin != 1*time.Microsecond {
		t.Errorf("expected FanOutMin 1µs, got %v", s.FanOutMin)
	}
	if s.FanOutMax != 100*time.Microsecond {
		t.Errorf("expected FanOutMax 100µs, got %v", s.FanOutMax)
	}
	if s.FanOutP50 < 45*time.Microsecond || s.FanOutP50 > 55*time.Microsecond {
		t.Errorf("unexpected FanOutP50: %v", s.FanOutP50)
	}

	// Verify log line format
	output := buf.String()
	if !strings.Contains(output, "[MEASURES]") {
		t.Errorf("output missing [MEASURES] prefix: %s", output)
	}
	if !strings.Contains(output, "Entrance HD") {
		t.Errorf("output missing camera name: %s", output)
	}
	if !strings.Contains(output, "fanout:") {
		t.Errorf("output missing fanout latency: %s", output)
	}
	if !strings.Contains(output, "motion:") {
		t.Errorf("output missing motion latency: %s", output)
	}
	if !strings.Contains(output, "wire egress:") {
		t.Errorf("output missing wire egress latency: %s", output)
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		d        time.Duration
		expected string
	}{
		{500 * time.Nanosecond, "500ns"},
		{25400 * time.Nanosecond, "25.4µs"},
		{1500 * time.Microsecond, "1.50ms"},
		{2500 * time.Millisecond, "2.50s"},
		{-10 * time.Second, "0s"},
	}

	for _, tc := range tests {
		got := FormatDuration(tc.d)
		if got != tc.expected {
			t.Errorf("FormatDuration(%v) = %q, want %q", tc.d, got, tc.expected)
		}
	}
}

func TestTrackerConcurrentSafety(t *testing.T) {
	tracker := NewTracker()
	tracker.Enable(10 * time.Millisecond)
	defer tracker.Disable()

	var buf bytes.Buffer
	tracker.SetOutput(&buf)

	var wg sync.WaitGroup
	for w := 0; w < 10; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				tracker.RecordFanOut("cam-concurrent", 20*time.Microsecond)
				tracker.RecordMotion("cam-concurrent", 500*time.Microsecond)
				tracker.RecordEgress("cam-concurrent", 100*time.Microsecond)
			}
		}(w)
	}

	wg.Wait()
}
