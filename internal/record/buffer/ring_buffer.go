package buffer

import (
	"errors"
	"sync"
	"time"

	"cerberus/internal/stream"
)

var (
	ErrNoKeyframe  = errors.New("no keyframe available")
	ErrBufferEmpty = errors.New("ring buffer is empty")
)

const MaxPacketSizeBytes = 10 * 1024 * 1024

// RingBuffer stores a configurable sliding window of stream packets.
type RingBuffer struct {
	mu         sync.RWMutex
	windowSize time.Duration
	maxPackets int
	packets    []stream.Packet
}

// NewRingBuffer creates a thread-safe RingBuffer with a sliding window duration.
func NewRingBuffer(windowSize time.Duration, maxPackets ...int) *RingBuffer {
	max := 0
	if len(maxPackets) > 0 && maxPackets[0] > 0 {
		max = maxPackets[0]
	}
	return &RingBuffer{
		windowSize: windowSize,
		maxPackets: max,
		packets:    make([]stream.Packet, 0),
	}
}

func clonePacket(p stream.Packet) stream.Packet {
	cp := p
	if p.Data != nil {
		cp.Data = make([]byte, len(p.Data))
		copy(cp.Data, p.Data)
	}
	return cp
}

// Push adds a video packet to the buffer and evicts expired packets.
// Empty packets, oversized packets (>10MB), non-video packets, and out-of-order packets are dropped.
func (r *RingBuffer) Push(pkt stream.Packet) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(pkt.Data) == 0 || len(pkt.Data) > MaxPacketSizeBytes {
		return
	}

	if pkt.MediaType != "" && pkt.MediaType != stream.MediaTypeVideo {
		return
	}

	if pkt.Timestamp.IsZero() {
		pkt.Timestamp = time.Now().UTC()
	}

	if len(r.packets) > 0 {
		latestTS := r.packets[len(r.packets)-1].Timestamp
		if pkt.Timestamp.Before(latestTS) {
			return
		}
	}

	r.packets = append(r.packets, clonePacket(pkt))
	r.evictLocked()
}

func (r *RingBuffer) evictLocked() {
	if len(r.packets) == 0 {
		return
	}

	latestTS := r.packets[len(r.packets)-1].Timestamp
	cutoff := latestTS.Add(-r.windowSize)

	evictCount := 0
	if r.windowSize > 0 {
		for evictCount < len(r.packets) && r.packets[evictCount].Timestamp.Before(cutoff) {
			evictCount++
		}
	}

	if r.maxPackets > 0 && len(r.packets)-evictCount > r.maxPackets {
		evictCount = len(r.packets) - r.maxPackets
	}

	if evictCount > 0 {
		for i := 0; i < evictCount; i++ {
			r.packets[i] = stream.Packet{}
		}
		r.packets = r.packets[evictCount:]
	}
}

// GetPreRoll returns buffered packets starting from the earliest available keyframe.
func (r *RingBuffer) GetPreRoll() []stream.Packet {
	r.mu.RLock()
	defer r.mu.RUnlock()

	firstKeyframeIdx := -1
	for i := 0; i < len(r.packets); i++ {
		if r.packets[i].IsKeyframe {
			firstKeyframeIdx = i
			break
		}
	}

	if firstKeyframeIdx == -1 {
		return nil
	}

	result := make([]stream.Packet, len(r.packets)-firstKeyframeIdx)
	for i, pkt := range r.packets[firstKeyframeIdx:] {
		result[i] = clonePacket(pkt)
	}
	return result
}

// GetLastKeyframe returns the most recent keyframe in the buffer.
func (r *RingBuffer) GetLastKeyframe() (stream.Packet, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for i := len(r.packets) - 1; i >= 0; i-- {
		if r.packets[i].IsKeyframe {
			return clonePacket(r.packets[i]), true
		}
	}
	return stream.Packet{}, false
}

// Len returns the current buffered packet count.
func (r *RingBuffer) Len() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.packets)
}

// Duration returns the total time span covered by the buffer.
func (r *RingBuffer) Duration() time.Duration {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.packets) <= 1 {
		return 0
	}
	return r.packets[len(r.packets)-1].Timestamp.Sub(r.packets[0].Timestamp)
}

// Clear flushes all packets from the buffer.
func (r *RingBuffer) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.packets {
		r.packets[i] = stream.Packet{}
	}
	r.packets = r.packets[:0]
}
