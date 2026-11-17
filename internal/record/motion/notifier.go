package motion

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// MotionNotification is broadcast when motion state changes.
type MotionNotification struct {
	EventID   string    `json:"event_id"`
	StreamID  string    `json:"stream_id"`
	Tags      []string  `json:"tags,omitempty"`
	State     string    `json:"state"` // "started", "active", "ended"
	Active    bool      `json:"active"`
	Score     float64   `json:"score"`
	Timestamp time.Time `json:"timestamp"`
	ClipID    string    `json:"clip_id,omitempty"`
}

type subscription struct {
	id       string
	streamID string // optional filter
	tags     []string
	ch       chan MotionNotification
}

// Notifier fans out motion events to SSE and WebSocket listeners.
type Notifier struct {
	mu          sync.RWMutex
	subs        map[string]*subscription
	tagResolver func(streamID string) []string
}

// NewNotifier creates a new motion event notification hub.
func NewNotifier() *Notifier {
	return &Notifier{
		subs: make(map[string]*subscription),
	}
}

// SetTagResolver configures a callback to resolve stream tags for filtering.
func (n *Notifier) SetTagResolver(resolver func(streamID string) []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.tagResolver = resolver
}

// Subscribe registers a new subscriber channel. Empty filter accepts all streams.
func (n *Notifier) Subscribe(streamID string, tags []string) (string, <-chan MotionNotification) {
	n.mu.Lock()
	defer n.mu.Unlock()

	id := uuid.NewString()
	sub := &subscription{
		id:       id,
		streamID: streamID,
		tags:     tags,
		ch:       make(chan MotionNotification, 32),
	}
	n.subs[id] = sub
	return id, sub.ch
}

// Unsubscribe removes a subscriber channel.
func (n *Notifier) Unsubscribe(subID string) {
	n.mu.Lock()
	defer n.mu.Unlock()

	if sub, ok := n.subs[subID]; ok {
		close(sub.ch)
		delete(n.subs, subID)
	}
}

// Broadcast sends an event to all matching subscribers.
func (n *Notifier) Broadcast(notif MotionNotification) {
	n.mu.RLock()
	defer n.mu.RUnlock()

	for _, sub := range n.subs {
		if sub.streamID != "" && sub.streamID != notif.StreamID {
			continue
		}

		if len(sub.tags) > 0 {
			streamTags := notif.Tags
			if len(streamTags) == 0 && n.tagResolver != nil {
				streamTags = n.tagResolver(notif.StreamID)
			}
			matched := false
			for _, reqTag := range sub.tags {
				reqTag = strings.TrimSpace(reqTag)
				if reqTag == "" {
					continue
				}
				for _, st := range streamTags {
					if strings.EqualFold(reqTag, strings.TrimSpace(st)) {
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
			if !matched {
				continue
			}
		}

		select {
		case sub.ch <- notif:
		default:
			// Non-blocking drop if consumer is slow
		}
	}
}

// JSONBytes serializes notification to JSON bytes.
func (n MotionNotification) JSONBytes() []byte {
	b, _ := json.Marshal(notifPayload{
		EventID:   n.EventID,
		StreamID:  n.StreamID,
		State:     n.State,
		Score:     n.Score,
		Timestamp: n.Timestamp.Format(time.RFC3339Nano),
		ClipID:    n.ClipID,
	})
	return b
}

type notifPayload struct {
	EventID   string  `json:"event_id"`
	StreamID  string  `json:"stream_id"`
	State     string  `json:"state"`
	Score     float64 `json:"score"`
	Timestamp string  `json:"timestamp"`
	ClipID    string  `json:"clip_id,omitempty"`
}
