package measure

import (
	"fmt"
	"io"
	"log"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// StreamNameResolver resolves a friendly camera name from a stream ID.
type StreamNameResolver func(streamID string) string

// Tracker collects real-time latency measurements across camera ingestion,
// fan-out, motion detection, and egress delivery to viewers.
type Tracker struct {
	enabled  atomic.Bool
	mu       sync.Mutex
	streams  map[string]*streamBucket
	resolver StreamNameResolver
	stopCh   chan struct{}
	out      io.Writer
}

type streamBucket struct {
	mu           sync.Mutex
	fanOutTimes  []time.Duration
	egressTimes  []time.Duration
	motionTimes  []time.Duration
	packetCount  int64
	clientWrites int64
}

// StatsSummary contains aggregated metrics for a measurement window.
type StatsSummary struct {
	StreamID     string
	StreamName   string
	PacketCount  int64
	FPS          float64
	FanOutMin    time.Duration
	FanOutAvg    time.Duration
	FanOutP50    time.Duration
	FanOutP95    time.Duration
	FanOutP99    time.Duration
	FanOutMax    time.Duration
	MotionAvg    time.Duration
	MotionP95    time.Duration
	MotionP99    time.Duration
	EgressAvg    time.Duration
	EgressP95    time.Duration
	EgressP99    time.Duration
	ClientWrites int64
}

// NewTracker creates a new latency tracker.
func NewTracker() *Tracker {
	return &Tracker{
		streams: make(map[string]*streamBucket),
		out:     os.Stdout,
	}
}

// SetOutput changes the output destination for logs (useful for testing).
func (t *Tracker) SetOutput(w io.Writer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.out = w
}

// SetResolver sets a callback to resolve human-readable stream names.
func (t *Tracker) SetResolver(fn StreamNameResolver) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.resolver = fn
}

// IsEnabled checks whether real-time tracking is active.
func (t *Tracker) IsEnabled() bool {
	return t != nil && t.enabled.Load()
}

// Enable activates tracking and starts the periodic console reporter.
func (t *Tracker) Enable(interval time.Duration) {
	if t == nil {
		return
	}
	if t.enabled.CompareAndSwap(false, true) {
		t.stopCh = make(chan struct{})
		go t.reporterLoop(interval)
	}
}

// Disable deactivates tracking and stops the background reporter.
func (t *Tracker) Disable() {
	if t == nil {
		return
	}
	if t.enabled.CompareAndSwap(true, false) {
		if t.stopCh != nil {
			close(t.stopCh)
		}
	}
}

func (t *Tracker) getBucket(streamID string) *streamBucket {
	t.mu.Lock()
	defer t.mu.Unlock()
	b, ok := t.streams[streamID]
	if !ok {
		b = &streamBucket{
			fanOutTimes: make([]time.Duration, 0, 256),
			egressTimes: make([]time.Duration, 0, 256),
			motionTimes: make([]time.Duration, 0, 256),
		}
		t.streams[streamID] = b
	}
	return b
}

// RecordFanOut records the latency from frame capture to hub fan-out.
func (t *Tracker) RecordFanOut(streamID string, d time.Duration) {
	if !t.IsEnabled() || d < 0 {
		return
	}
	b := t.getBucket(streamID)
	b.mu.Lock()
	b.fanOutTimes = append(b.fanOutTimes, d)
	b.packetCount++
	b.mu.Unlock()
}

// RecordEgress records the round-trip latency to a live HTTP viewer.
func (t *Tracker) RecordEgress(streamID string, d time.Duration) {
	if !t.IsEnabled() || d < 0 {
		return
	}
	b := t.getBucket(streamID)
	b.mu.Lock()
	b.egressTimes = append(b.egressTimes, d)
	b.clientWrites++
	b.mu.Unlock()
}

// RecordMotion records the execution duration of the motion detection pass.
func (t *Tracker) RecordMotion(streamID string, d time.Duration) {
	if !t.IsEnabled() || d < 0 {
		return
	}
	b := t.getBucket(streamID)
	b.mu.Lock()
	b.motionTimes = append(b.motionTimes, d)
	b.mu.Unlock()
}

func (t *Tracker) reporterLoop(interval time.Duration) {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	lastTime := time.Now()

	for {
		select {
		case <-t.stopCh:
			return
		case now := <-ticker.C:
			elapsed := now.Sub(lastTime)
			lastTime = now
			t.reportOnce(elapsed)
		}
	}
}

// ReportOnce evaluates collected metrics over the elapsed window and writes a log report.
func (t *Tracker) reportOnce(elapsed time.Duration) []StatsSummary {
	summaries := t.CollectSummaries(elapsed)
	if len(summaries) == 0 {
		return nil
	}

	t.mu.Lock()
	out := t.out
	t.mu.Unlock()

	ts := time.Now().Format("15:04:05")
	for _, s := range summaries {
		name := s.StreamName
		if name == "" {
			name = s.StreamID
		}

		fanOutStr := fmt.Sprintf("fanout: avg=%s p95=%s p99=%s", FormatDuration(s.FanOutAvg), FormatDuration(s.FanOutP95), FormatDuration(s.FanOutP99))
		if s.FanOutMin > 0 {
			fanOutStr += fmt.Sprintf(" (min=%s max=%s)", FormatDuration(s.FanOutMin), FormatDuration(s.FanOutMax))
		}

		motionStr := ""
		if s.MotionAvg > 0 {
			motionStr = fmt.Sprintf(" | motion: avg=%s (p95=%s p99=%s)", FormatDuration(s.MotionAvg), FormatDuration(s.MotionP95), FormatDuration(s.MotionP99))
		}

		egressStr := ""
		if s.ClientWrites > 0 {
			egressStr = fmt.Sprintf(" | wire egress: avg=%s (p95=%s, p99=%s, %d frames sent)",
				FormatDuration(s.EgressAvg), FormatDuration(s.EgressP95), FormatDuration(s.EgressP99), s.ClientWrites)
		}

		logLine := fmt.Sprintf("[MEASURES] %s | %-16s | %4.1f FPS | %s%s%s\n",
			ts, truncate(name, 16), s.FPS, fanOutStr, motionStr, egressStr)

		if out != nil {
			_, _ = io.WriteString(out, logLine)
		} else {
			log.Print(logLine)
		}
	}

	return summaries
}

// CollectSummaries aggregates and resets the current window's measurements.
func (t *Tracker) CollectSummaries(elapsed time.Duration) []StatsSummary {
	t.mu.Lock()
	streamIDs := make([]string, 0, len(t.streams))
	for id := range t.streams {
		streamIDs = append(streamIDs, id)
	}
	resolver := t.resolver
	t.mu.Unlock()

	sort.Strings(streamIDs)

	var summaries []StatsSummary
	sec := elapsed.Seconds()
	if sec <= 0 {
		sec = 1.0
	}

	for _, id := range streamIDs {
		b := t.getBucket(id)
		b.mu.Lock()
		packets := b.packetCount
		writes := b.clientWrites
		fanOut := append([]time.Duration(nil), b.fanOutTimes...)
		motion := append([]time.Duration(nil), b.motionTimes...)
		egress := append([]time.Duration(nil), b.egressTimes...)

		b.packetCount = 0
		b.clientWrites = 0
		b.fanOutTimes = b.fanOutTimes[:0]
		b.motionTimes = b.motionTimes[:0]
		b.egressTimes = b.egressTimes[:0]
		b.mu.Unlock()

		if packets == 0 && writes == 0 && len(fanOut) == 0 {
			continue
		}

		name := id
		if resolver != nil {
			name = resolver(id)
		}

		summary := StatsSummary{
			StreamID:     id,
			StreamName:   name,
			PacketCount:  packets,
			FPS:          float64(packets) / sec,
			ClientWrites: writes,
		}

		if len(fanOut) > 0 {
			sortDurations(fanOut)
			summary.FanOutMin = fanOut[0]
			summary.FanOutMax = fanOut[len(fanOut)-1]
			summary.FanOutAvg = avgDuration(fanOut)
			summary.FanOutP50 = percentile(fanOut, 0.50)
			summary.FanOutP95 = percentile(fanOut, 0.95)
			summary.FanOutP99 = percentile(fanOut, 0.99)
		}

		if len(motion) > 0 {
			sortDurations(motion)
			summary.MotionAvg = avgDuration(motion)
			summary.MotionP95 = percentile(motion, 0.95)
			summary.MotionP99 = percentile(motion, 0.99)
		}

		if len(egress) > 0 {
			sortDurations(egress)
			summary.EgressAvg = avgDuration(egress)
			summary.EgressP95 = percentile(egress, 0.95)
			summary.EgressP99 = percentile(egress, 0.99)
		}

		summaries = append(summaries, summary)
	}

	return summaries
}

func sortDurations(d []time.Duration) {
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
}

func avgDuration(d []time.Duration) time.Duration {
	if len(d) == 0 {
		return 0
	}
	var total time.Duration
	for _, v := range d {
		total += v
	}
	return total / time.Duration(len(d))
}

func percentile(d []time.Duration, p float64) time.Duration {
	if len(d) == 0 {
		return 0
	}
	idx := int(float64(len(d)-1) * p)
	if idx >= len(d) {
		idx = len(d) - 1
	}
	return d[idx]
}

// FormatDuration formats durations in a human-friendly micro-benchmark format.
func FormatDuration(d time.Duration) string {
	if d < 0 {
		return "0s"
	}
	if d < time.Microsecond {
		return fmt.Sprintf("%dns", d.Nanoseconds())
	}
	if d < time.Millisecond {
		us := float64(d.Nanoseconds()) / 1000.0
		return fmt.Sprintf("%.1fµs", us)
	}
	if d < time.Second {
		ms := float64(d.Nanoseconds()) / 1000000.0
		return fmt.Sprintf("%.2fms", ms)
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}
