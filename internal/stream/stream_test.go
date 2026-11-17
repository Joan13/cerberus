package stream

import (
	"testing"
	"time"
)

func TestStreamStatus(t *testing.T) {
	statuses := []StreamStatus{
		StatusConnected,
		StatusDegraded,
		StatusDisconnected,
		StatusUnauthorized,
	}

	expected := []string{"connected", "degraded", "disconnected", "unauthorized"}

	for i, s := range statuses {
		if s.String() != expected[i] {
			t.Errorf("expected %s, got %s", expected[i], s.String())
		}
	}
}

func TestPacketString(t *testing.T) {
	now := time.Now()
	pkt := Packet{
		Codec:      "h264",
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x67},
		Timestamp:  now,
		IsKeyframe: true,
		MediaType:  MediaTypeVideo,
	}

	str := pkt.String()
	if str == "" {
		t.Error("expected non-empty packet string representation")
	}
}
