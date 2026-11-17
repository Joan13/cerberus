package buffer_test

import (
	"sync"
	"testing"
	"time"

	"cerberus/internal/record/buffer"
	"cerberus/internal/stream"
)

func TestRingBuffer_Eviction(t *testing.T) {
	window := 5 * time.Second
	buf := buffer.NewRingBuffer(window)

	now := time.Now().UTC()

	// Push 4 packets separated by 2 seconds each
	// T0: 0s (Non-keyframe)
	// T1: +2s (Keyframe)
	// T2: +4s (Non-keyframe)
	// T3: +6s (Non-keyframe) -> T0 (+0s) is 6s older than T3, so T0 should be evicted (>5s window)
	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       []byte("frame0"),
		Timestamp:  now,
		IsKeyframe: false,
		MediaType:  stream.MediaTypeVideo,
	})
	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       []byte("frame1"),
		Timestamp:  now.Add(2 * time.Second),
		IsKeyframe: true,
		MediaType:  stream.MediaTypeVideo,
	})
	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       []byte("frame2"),
		Timestamp:  now.Add(4 * time.Second),
		IsKeyframe: false,
		MediaType:  stream.MediaTypeVideo,
	})

	if buf.Len() != 3 {
		t.Fatalf("expected 3 packets, got %d", buf.Len())
	}

	// Push 4th packet at T0 + 6s
	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       []byte("frame3"),
		Timestamp:  now.Add(6 * time.Second),
		IsKeyframe: false,
		MediaType:  stream.MediaTypeVideo,
	})

	// Frame0 (at now) is 6s before latest (now+6s), so cutoff is now+1s. Frame0 is evicted.
	if buf.Len() != 3 {
		t.Fatalf("expected 3 packets after eviction, got %d", buf.Len())
	}

	if buf.Duration() != 4*time.Second {
		t.Fatalf("expected duration 4s, got %v", buf.Duration())
	}

	// Push packet at T0 + 10s -> now+2s (frame1) is 8s before latest, frame1 (keyframe) evicted as well
	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       []byte("frame4"),
		Timestamp:  now.Add(10 * time.Second),
		IsKeyframe: false,
		MediaType:  stream.MediaTypeVideo,
	})

	// Remaining: frame2 (4s), frame3 (6s), frame4 (10s) -> cutoff 5s. Frame2 (4s) evicted.
	// Remaining: frame3 (6s), frame4 (10s)
	if buf.Len() != 2 {
		t.Fatalf("expected 2 packets remaining, got %d", buf.Len())
	}
}

func TestRingBuffer_MaxPacketsEviction(t *testing.T) {
	window := 10 * time.Minute
	maxPackets := 3
	buf := buffer.NewRingBuffer(window, maxPackets)

	now := time.Now().UTC()
	for i := 0; i < 5; i++ {
		buf.Push(stream.Packet{
			Codec:      "h264",
			Data:       []byte{byte(i)},
			Timestamp:  now.Add(time.Duration(i) * time.Second),
			IsKeyframe: i == 2,
			MediaType:  stream.MediaTypeVideo,
		})
	}

	if buf.Len() != 3 {
		t.Fatalf("expected max 3 packets, got %d", buf.Len())
	}
}

func TestRingBuffer_KeyframeAlignment(t *testing.T) {
	buf := buffer.NewRingBuffer(10 * time.Second)
	now := time.Now().UTC()

	// Initially push non-keyframes
	buf.Push(stream.Packet{Codec: "h264", Data: []byte("p1"), Timestamp: now, IsKeyframe: false})
	buf.Push(stream.Packet{Codec: "h264", Data: []byte("p2"), Timestamp: now.Add(time.Second), IsKeyframe: false})

	// PreRoll should be empty because no keyframe has arrived yet
	pr := buf.GetPreRoll()
	if pr != nil {
		t.Fatalf("expected nil preroll when no keyframe is buffered, got len %d", len(pr))
	}

	_, found := buf.GetLastKeyframe()
	if found {
		t.Fatalf("expected no keyframe found")
	}

	// Push a Keyframe followed by P-frames
	buf.Push(stream.Packet{Codec: "h264", Data: []byte("k1"), Timestamp: now.Add(2 * time.Second), IsKeyframe: true})
	buf.Push(stream.Packet{Codec: "h264", Data: []byte("p3"), Timestamp: now.Add(3 * time.Second), IsKeyframe: false})
	buf.Push(stream.Packet{Codec: "h264", Data: []byte("p4"), Timestamp: now.Add(4 * time.Second), IsKeyframe: false})

	// Buffer has 5 packets total (p1, p2, k1, p3, p4)
	if buf.Len() != 5 {
		t.Fatalf("expected 5 packets in buffer, got %d", buf.Len())
	}

	// GetPreRoll should skip p1 & p2, starting strictly at k1 (len 3: k1, p3, p4)
	pr = buf.GetPreRoll()
	if len(pr) != 3 {
		t.Fatalf("expected preroll length 3, got %d", len(pr))
	}
	if string(pr[0].Data) != "k1" || !pr[0].IsKeyframe {
		t.Fatalf("expected preroll to start with keyframe 'k1', got %s (keyframe=%t)", string(pr[0].Data), pr[0].IsKeyframe)
	}

	// Test GetLastKeyframe
	kf, ok := buf.GetLastKeyframe()
	if !ok || string(kf.Data) != "k1" {
		t.Fatalf("expected last keyframe 'k1', got ok=%t data=%s", ok, string(kf.Data))
	}

	// Push a second keyframe k2
	buf.Push(stream.Packet{Codec: "h264", Data: []byte("k2"), Timestamp: now.Add(5 * time.Second), IsKeyframe: true})
	buf.Push(stream.Packet{Codec: "h264", Data: []byte("p5"), Timestamp: now.Add(6 * time.Second), IsKeyframe: false})

	// GetLastKeyframe should return k2
	kf, ok = buf.GetLastKeyframe()
	if !ok || string(kf.Data) != "k2" {
		t.Fatalf("expected last keyframe 'k2', got ok=%t data=%s", ok, string(kf.Data))
	}

	// GetPreRoll should still start from k1 because k1 is still in the buffer
	pr = buf.GetPreRoll()
	if len(pr) != 5 { // k1, p3, p4, k2, p5
		t.Fatalf("expected preroll length 5 starting at k1, got %d", len(pr))
	}
	if string(pr[0].Data) != "k1" {
		t.Fatalf("expected preroll start at k1, got %s", string(pr[0].Data))
	}
}

func TestRingBuffer_ClearAndZeroTimestamp(t *testing.T) {
	buf := buffer.NewRingBuffer(5 * time.Second)

	// Zero timestamp packet gets assigned time.Now()
	buf.Push(stream.Packet{
		Codec:      "jpeg",
		Data:       []byte("img"),
		IsKeyframe: true,
	})

	if buf.Len() != 1 {
		t.Fatalf("expected 1 packet, got %d", buf.Len())
	}

	kf, ok := buf.GetLastKeyframe()
	if !ok || kf.Timestamp.IsZero() {
		t.Fatalf("expected auto-assigned timestamp for zero-time packet")
	}

	buf.Clear()
	if buf.Len() != 0 {
		t.Fatalf("expected 0 packets after clear, got %d", buf.Len())
	}
}

func TestRingBuffer_RaceConditions(t *testing.T) {
	buf := buffer.NewRingBuffer(2 * time.Second)
	var wg sync.WaitGroup

	// Writer goroutines
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				buf.Push(stream.Packet{
					Codec:      "h264",
					Data:       []byte("data"),
					Timestamp:  time.Now().UTC(),
					IsKeyframe: j%10 == 0,
				})
				time.Sleep(1 * time.Millisecond)
			}
		}(i)
	}

	// Reader goroutines
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = buf.GetPreRoll()
				_, _ = buf.GetLastKeyframe()
				_ = buf.Len()
				_ = buf.Duration()
				time.Sleep(1 * time.Millisecond)
			}
		}()
	}

	wg.Wait()
}

func TestRingBuffer_OutOfOrderPackets(t *testing.T) {
	buf := buffer.NewRingBuffer(10 * time.Second)
	now := time.Now().UTC()

	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       []byte("p2"),
		Timestamp:  now.Add(5 * time.Second),
		IsKeyframe: true,
		MediaType:  stream.MediaTypeVideo,
	})
	if buf.Len() != 1 {
		t.Fatalf("expected 1 packet, got %d", buf.Len())
	}

	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       []byte("p1-late"),
		Timestamp:  now.Add(2 * time.Second),
		IsKeyframe: false,
		MediaType:  stream.MediaTypeVideo,
	})

	if buf.Len() != 1 {
		t.Fatalf("expected late packet to be discarded, buffer length should still be 1, got %d", buf.Len())
	}

	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       []byte("p3"),
		Timestamp:  now.Add(6 * time.Second),
		IsKeyframe: false,
		MediaType:  stream.MediaTypeVideo,
	})

	if buf.Len() != 2 {
		t.Fatalf("expected in-order packet to be accepted, buffer length should be 2, got %d", buf.Len())
	}
}

func TestRingBuffer_MediaTypeFiltering(t *testing.T) {
	buf := buffer.NewRingBuffer(10 * time.Second)
	now := time.Now().UTC()

	buf.Push(stream.Packet{
		Codec:     "aac",
		Data:      []byte("audio"),
		Timestamp: now,
		MediaType: stream.MediaTypeAudio,
	})
	if buf.Len() != 0 {
		t.Fatalf("expected non-video audio packet to be dropped, got len %d", buf.Len())
	}

	buf.Push(stream.Packet{
		Codec:     "h264",
		Data:      []byte("video"),
		Timestamp: now.Add(time.Second),
		MediaType: stream.MediaTypeVideo,
	})
	if buf.Len() != 1 {
		t.Fatalf("expected video packet to be accepted, got len %d", buf.Len())
	}

	buf.Push(stream.Packet{
		Codec:     "h264",
		Data:      []byte("unspecified"),
		Timestamp: now.Add(2 * time.Second),
		MediaType: "",
	})
	if buf.Len() != 2 {
		t.Fatalf("expected packet with unspecified media type to be accepted, got len %d", buf.Len())
	}
}

func TestRingBuffer_EmptyAndOversizedPackets(t *testing.T) {
	buf := buffer.NewRingBuffer(10 * time.Second)
	now := time.Now().UTC()

	// Empty packet (len 0) should be dropped
	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       []byte{},
		Timestamp:  now,
		IsKeyframe: true,
	})
	if buf.Len() != 0 {
		t.Fatalf("expected empty packet to be dropped, got len %d", buf.Len())
	}

	// Nil data packet should be dropped
	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       nil,
		Timestamp:  now,
		IsKeyframe: true,
	})
	if buf.Len() != 0 {
		t.Fatalf("expected nil data packet to be dropped, got len %d", buf.Len())
	}

	// Oversized packet (> 10MB) should be dropped
	oversized := make([]byte, buffer.MaxPacketSizeBytes+1)
	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       oversized,
		Timestamp:  now,
		IsKeyframe: true,
	})
	if buf.Len() != 0 {
		t.Fatalf("expected oversized packet to be dropped, got len %d", buf.Len())
	}

	// Valid packet (100 bytes) should be accepted
	valid := make([]byte, 100)
	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       valid,
		Timestamp:  now,
		IsKeyframe: true,
	})
	if buf.Len() != 1 {
		t.Fatalf("expected valid packet to be accepted, got len %d", buf.Len())
	}
}

