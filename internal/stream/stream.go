package stream

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrStreamClosed indicates that the stream source was closed.
var ErrStreamClosed = errors.New("stream closed")

// ErrStreamNotStarted indicates that ReadPacket was called before Start.
var ErrStreamNotStarted = errors.New("stream not started")

// StreamStatus represents the health and connectivity state of a stream.
type StreamStatus string

const (
	StatusConnected    StreamStatus = "connected"
	StatusDegraded     StreamStatus = "degraded"
	StatusDisconnected StreamStatus = "disconnected"
	StatusUnauthorized StreamStatus = "unauthorized"
)

func (s StreamStatus) String() string {
	return string(s)
}

// MediaType describes whether a packet carries video or audio.
type MediaType string

const (
	MediaTypeVideo MediaType = "video"
	MediaTypeAudio MediaType = "audio"
)

// Packet represents a discrete media payload extracted from a stream.
type Packet struct {
	Codec      string    `json:"codec"`
	Data       []byte    `json:"data"`
	Timestamp  time.Time `json:"timestamp"`
	IsKeyframe bool      `json:"is_keyframe"`
	MediaType  MediaType `json:"media_type"`
}

func (p Packet) String() string {
	return fmt.Sprintf("Packet{MediaType: %s, Codec: %s, Size: %d, Keyframe: %t, TS: %s}",
		p.MediaType, p.Codec, len(p.Data), p.IsKeyframe, p.Timestamp.Format(time.RFC3339Nano))
}

// StreamSource is the core interface implemented by all stream protocol drivers.
type StreamSource interface {
	Start(ctx context.Context) error
	Stop() error
	ReadPacket(ctx context.Context) (Packet, error)
	Status() StreamStatus
}
