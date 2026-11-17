package restream

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"cerberus/internal/stream"
)

// BenchmarkHubBroadcastLatency measures the in-memory overhead and throughput
// of broadcasting 35KB frames across 1, 10, 50, and 100 concurrent restream clients.
func BenchmarkHubBroadcastLatency(b *testing.B) {
	clientCounts := []int{1, 10, 50, 100}

	for _, count := range clientCounts {
		b.Run(fmt.Sprintf("%d_clients", count), func(b *testing.B) {
			hub := NewHub()
			streamID := "bench-stream"
			_ = hub.RegisterRestream(RestreamConfig{
				ID:       "cfg-bench",
				StreamID: streamID,
				Enabled:  true,
				Slug:     "/live/bench",
				Port:     8554,
			})

			clients := make([]*ActiveClient, count)
			for i := 0; i < count; i++ {
				c, err := hub.SubscribeClient(streamID, fmt.Sprintf("client-%d", i), "127.0.0.1", "")
				if err != nil {
					b.Fatalf("subscribe failed: %v", err)
				}
				clients[i] = c
			}

			done := make(chan struct{})
			for _, c := range clients {
				go func(cl *ActiveClient) {
					for {
						select {
						case <-done:
							return
						case <-cl.Packets():
						}
					}
				}(c)
			}

			payload := make([]byte, 35*1024) // 35KB typical 720p JPEG frame
			pkt := stream.Packet{
				Codec:      "jpeg",
				Data:       payload,
				IsKeyframe: true,
			}

			b.ResetTimer()
			b.SetBytes(int64(len(payload) * count))
			for i := 0; i < b.N; i++ {
				pkt.Timestamp = time.Now()
				hub.BroadcastPacket(streamID, pkt)
			}
			b.StopTimer()
			close(done)
		})
	}
}

// TestMeasureRestreamLatency measures latency percentiles (min, avg, p50, p95, p99, max)
// for in-memory fan-out across multiple concurrent subscribers.
func TestMeasureRestreamLatency(t *testing.T) {
	hub := NewHub()
	streamID := "latency-stream"
	_ = hub.RegisterRestream(RestreamConfig{
		ID:       "cfg-lat",
		StreamID: streamID,
		Enabled:  true,
		Slug:     "/live/lat",
		Port:     8554,
	})

	const numSubscribers = 20
	const numSamples = 500

	latencies := make([][]time.Duration, numSubscribers)
	var wg sync.WaitGroup

	for i := 0; i < numSubscribers; i++ {
		c, err := hub.SubscribeClient(streamID, fmt.Sprintf("sub-%d", i), "127.0.0.1", "")
		if err != nil {
			t.Fatalf("sub failed: %v", err)
		}

		latencies[i] = make([]time.Duration, 0, numSamples)
		wg.Add(1)

		go func(subIdx int, client *ActiveClient) {
			defer wg.Done()
			for pkt := range client.Packets() {
				recvTime := time.Now()
				lat := recvTime.Sub(pkt.Timestamp)
				latencies[subIdx] = append(latencies[subIdx], lat)
				if len(latencies[subIdx]) >= numSamples {
					return
				}
			}
		}(i, c)
	}

	frameData := make([]byte, 40*1024) // 40KB JPEG frame
	for s := 0; s < numSamples; s++ {
		pkt := stream.Packet{
			Codec:      "jpeg",
			Data:       frameData,
			Timestamp:  time.Now(),
			IsKeyframe: true,
		}
		hub.BroadcastPacket(streamID, pkt)
		time.Sleep(500 * time.Microsecond)
	}

	wg.Wait()

	var all []time.Duration
	var totalDur time.Duration
	for _, subLats := range latencies {
		for _, d := range subLats {
			all = append(all, d)
			totalDur += d
		}
	}

	if len(all) == 0 {
		t.Fatal("no samples collected")
	}

	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })

	minDur := all[0]
	maxDur := all[len(all)-1]
	avgDur := totalDur / time.Duration(len(all))
	p50 := all[len(all)*50/100]
	p90 := all[len(all)*90/100]
	p95 := all[len(all)*95/100]
	p99 := all[len(all)*99/100]

	t.Logf("=== CERBERUS RESTREAM FAN-OUT LATENCY PROFILE ===")
	t.Logf("  Concurrent Clients:  %d", numSubscribers)
	t.Logf("  Total Packets Sampled: %d", len(all))
	t.Logf("  Min:                 %v", minDur)
	t.Logf("  Avg:                 %v", avgDur)
	t.Logf("  p50 (Median):        %v", p50)
	t.Logf("  p90:                 %v", p90)
	t.Logf("  p95:                 %v", p95)
	t.Logf("  p99:                 %v", p99)
	t.Logf("  Max:                 %v", maxDur)

	// Non-regression assertions (RS-05, RS-06)
	if p95 > 25*time.Millisecond {
		t.Fatalf("latency regression: p95 fan-out latency %v exceeds threshold (25ms)", p95)
	}
	if p99 > 50*time.Millisecond {
		t.Fatalf("latency regression: p99 fan-out latency %v exceeds threshold (50ms)", p99)
	}
}

func TestHub_MaxClientsEnforcement(t *testing.T) {
	hub := NewHub()
	streamID := "limited-stream"
	_ = hub.RegisterRestream(RestreamConfig{
		ID:         "cfg-lim",
		StreamID:   streamID,
		Enabled:    true,
		MaxClients: 2,
	})

	c1, err1 := hub.SubscribeClient(streamID, "client-1", "127.0.0.1", "")
	if err1 != nil || c1 == nil {
		t.Fatalf("client 1 subscription failed: %v", err1)
	}

	c2, err2 := hub.SubscribeClient(streamID, "client-2", "127.0.0.1", "")
	if err2 != nil || c2 == nil {
		t.Fatalf("client 2 subscription failed: %v", err2)
	}

	// 3rd client must be rejected with ErrMaxClientsReached
	_, err3 := hub.SubscribeClient(streamID, "client-3", "127.0.0.1", "")
	if !errors.Is(err3, ErrMaxClientsReached) {
		t.Fatalf("expected ErrMaxClientsReached, got: %v", err3)
	}

	// After client 1 disconnects, client 3 should be able to connect
	_ = hub.DisconnectClient(streamID, "client-1")
	c3, err4 := hub.SubscribeClient(streamID, "client-3", "127.0.0.1", "")
	if err4 != nil || c3 == nil {
		t.Fatalf("client 3 failed to connect after slot freed: %v", err4)
	}
}

func TestHub_SessionHistory(t *testing.T) {
	hub := NewHub()
	streamID := "history-stream"
	_ = hub.RegisterRestream(RestreamConfig{
		ID:       "cfg-hist",
		StreamID: streamID,
		Enabled:  true,
	})

	c, _ := hub.SubscribeClient(streamID, "client-hist-1", "192.168.1.50", "")
	time.Sleep(10 * time.Millisecond)
	_ = hub.DisconnectClient(streamID, "client-hist-1")

	history := hub.GetHistory(streamID)
	if len(history) != 1 {
		t.Fatalf("expected 1 session log entry, got %d", len(history))
	}

	entry := history[0]
	if entry.ClientID != "client-hist-1" || entry.Identity != "192.168.1.50" {
		t.Errorf("unexpected session log entry: %+v", entry)
	}
	if entry.Reason != "kicked" {
		t.Errorf("expected reason 'kicked', got %q", entry.Reason)
	}
	if entry.Duration <= 0 {
		t.Errorf("expected positive session duration, got %v", entry.Duration)
	}
	_ = c
}
