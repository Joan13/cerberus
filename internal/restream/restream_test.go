package restream

import (
	"errors"
	"testing"
	"time"

	"cerberus/internal/stream"
)

func TestValidateConflict(t *testing.T) {
	hub := NewHub()

	cfg1 := RestreamConfig{
		ID:          "cfg-1",
		StreamID:    "stream-1",
		Enabled:     true,
		Slug:        "/live/entrance",
		Port:        8554,
		RequireAuth: false,
	}

	err := hub.RegisterRestream(cfg1)
	if err != nil {
		t.Fatalf("expected successful registration, got %v", err)
	}

	// 1. 2 distinct streams sharing the same port with different slugs -> SUCCESS (no conflict)
	cfgSamePortDiffSlug := RestreamConfig{
		ID:       "cfg-2",
		StreamID: "stream-2",
		Slug:     "/live/lobby", // different slug
		Port:     8554,          // same port
	}
	errDiffSlug := hub.RegisterRestream(cfgSamePortDiffSlug)
	if errDiffSlug != nil {
		t.Errorf("expected no conflict for distinct streams sharing same port with different slugs, got %v", errDiffSlug)
	}

	// 2. 2 streams sharing the same port AND the same slug -> CONFLICT ERROR
	cfgSamePortSameSlug := RestreamConfig{
		ID:       "cfg-3",
		StreamID: "stream-3",
		Slug:     "/live/entrance", // duplicate slug
		Port:     8554,             // duplicate port
	}
	errConflict := hub.RegisterRestream(cfgSamePortSameSlug)
	if !errors.Is(errConflict, ErrPathConflict) {
		t.Errorf("expected ErrPathConflict when sharing same port and same slug, got %v", errConflict)
	}

	// 3. Same stream update should not trigger conflict with itself
	errSelf := hub.ValidateConflict("/live/entrance", 8554, "stream-1")
	if errSelf != nil {
		t.Errorf("expected self update to pass conflict check, got %v", errSelf)
	}
}

func TestFanOutAndAuth(t *testing.T) {
	hub := NewHub()

	// Restream requiring auth with empty token in config -> must refuse access
	cfgEmptyToken := RestreamConfig{
		ID:          "cfg-empty-token",
		StreamID:    "stream-empty-token",
		Enabled:     true,
		Slug:        "/live/emptytoken",
		Port:        8555,
		RequireAuth: true,
		Token:       "", // empty token in config
	}
	if err := hub.RegisterRestream(cfgEmptyToken); err != nil {
		t.Fatalf("failed to register restream: %v", err)
	}

	_, errEmptyToken1 := hub.SubscribeClient("stream-empty-token", "client-1", "192.168.1.10", "")
	if !errors.Is(errEmptyToken1, ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized when RequireAuth is true and cfg.Token is empty, got %v", errEmptyToken1)
	}

	_, errEmptyToken2 := hub.SubscribeClient("stream-empty-token", "client-2", "192.168.1.10", "some-token")
	if !errors.Is(errEmptyToken2, ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized when RequireAuth is true and cfg.Token is empty, got %v", errEmptyToken2)
	}

	cfg := RestreamConfig{
		ID:          "cfg-1",
		StreamID:    "stream-auth-1",
		Enabled:     true,
		Slug:        "/live/secure",
		Port:        8556,
		RequireAuth: true,
		Token:       "secrettoken123",
	}

	if err := hub.RegisterRestream(cfg); err != nil {
		t.Fatalf("failed to register restream: %v", err)
	}

	// 1. Test unauthorized client connection
	_, errNoAuth := hub.SubscribeClient("stream-auth-1", "client-1", "192.168.1.10", "wrongtoken")
	if !errors.Is(errNoAuth, ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized, got %v", errNoAuth)
	}

	// 2. Test authorized client connection (Client A and Client B)
	clientA, errA := hub.SubscribeClient("stream-auth-1", "client-a", "192.168.1.10", "secrettoken123")
	if errA != nil {
		t.Fatalf("expected client A to connect, got %v", errA)
	}
	clientB, errB := hub.SubscribeClient("stream-auth-1", "client-b", "192.168.1.11", "secrettoken123")
	if errB != nil {
		t.Fatalf("expected client B to connect, got %v", errB)
	}

	// 3. Broadcast 1 packet (1->N fan-out)
	pkt := stream.Packet{
		Codec:      "H264",
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x67},
		Timestamp:  time.Now(),
		IsKeyframe: true,
		MediaType:  "video",
	}

	sent := hub.BroadcastPacket("stream-auth-1", pkt)
	if sent != 2 {
		t.Errorf("expected packet broadcast to 2 clients, sent to %d", sent)
	}

	select {
	case receivedA := <-clientA.ch:
		if len(receivedA.Data) != len(pkt.Data) {
			t.Errorf("expected client A to receive packet data length %d, got %d", len(pkt.Data), len(receivedA.Data))
		}
	default:
		t.Error("client A did not receive broadcast packet")
	}

	select {
	case receivedB := <-clientB.ch:
		if len(receivedB.Data) != len(pkt.Data) {
			t.Errorf("expected client B to receive packet data length %d, got %d", len(pkt.Data), len(receivedB.Data))
		}
	default:
		t.Error("client B did not receive broadcast packet")
	}
}

func TestDisconnectClientAndStatus(t *testing.T) {
	hub := NewHub()

	cfg := RestreamConfig{
		ID:       "cfg-kick",
		StreamID: "stream-kick-1",
		Enabled:  true,
		Slug:     "/live/kickable",
		Port:     8557,
	}
	_ = hub.RegisterRestream(cfg)

	client, err := hub.SubscribeClient("stream-kick-1", "peer-99", "10.0.0.99", "")
	if err != nil {
		t.Fatalf("failed to connect peer: %v", err)
	}

	st, errSt := hub.GetStatus("stream-kick-1")
	if errSt != nil {
		t.Fatalf("failed to get status: %v", errSt)
	}
	if len(st.ActiveClients) != 1 {
		t.Errorf("expected 1 active client, got %d", len(st.ActiveClients))
	}

	// Disconnect / kick client
	errKick := hub.DisconnectClient("stream-kick-1", "peer-99")
	if errKick != nil {
		t.Fatalf("failed to disconnect peer: %v", errKick)
	}

	// Verify channel closed
	_, open := <-client.ch
	if open {
		t.Error("expected client channel to be closed after kick")
	}

	stAfter, _ := hub.GetStatus("stream-kick-1")
	if len(stAfter.ActiveClients) != 0 {
		t.Errorf("expected 0 active clients after kick, got %d", len(stAfter.ActiveClients))
	}
}

func TestUpstreamFailureSignal(t *testing.T) {
	hub := NewHub()

	cfg := RestreamConfig{
		ID:       "cfg-fail",
		StreamID: "stream-fail-1",
		Enabled:  true,
		Slug:     "/live/fragile",
		Port:     8558,
	}
	_ = hub.RegisterRestream(cfg)

	failCh, ok := hub.GetFailureChan("stream-fail-1")
	if !ok {
		t.Fatal("expected failure channel to exist")
	}

	hub.SignalUpstreamFailure("stream-fail-1", "Upstream RTSP connection timeout")

	select {
	case sig := <-failCh:
		if sig.Reason != "Upstream RTSP connection timeout" {
			t.Errorf("expected reason 'Upstream RTSP connection timeout', got '%s'", sig.Reason)
		}
	default:
		t.Error("expected upstream failure signal on channel")
	}

	st, _ := hub.GetStatus("stream-fail-1")
	if st.UpstreamActive != false {
		t.Error("expected UpstreamActive to be false after failure signal")
	}
}

func TestInternalClientExclusion(t *testing.T) {
	hub := NewHub()

	cfg := RestreamConfig{
		ID:       "cfg-internal",
		StreamID: "stream-internal-1",
		Enabled:  true,
		Slug:     "/live/internal",
		Port:     8559,
	}
	_ = hub.RegisterRestream(cfg)

	// Subscribe an internal client (e.g. wall tile)
	internalClient, err := hub.SubscribeClient("stream-internal-1", "wall-tile-1", "127.0.0.1 (wall)", "", true)
	if err != nil {
		t.Fatalf("unexpected error subscribing internal client: %v", err)
	}
	if !internalClient.Internal {
		t.Error("expected client to have Internal = true")
	}

	// Status should show 0 active clients and 0 total connections for internal viewers
	st, err := hub.GetStatus("stream-internal-1")
	if err != nil {
		t.Fatalf("unexpected error getting status: %v", err)
	}
	if len(st.ActiveClients) != 0 {
		t.Errorf("expected 0 active clients (internal excluded), got %d", len(st.ActiveClients))
	}
	if st.TotalConnections != 0 {
		t.Errorf("expected 0 total connections for internal client, got %d", st.TotalConnections)
	}

	// Now subscribe a regular external client
	externalClient, err := hub.SubscribeClient("stream-internal-1", "ext-peer-1", "192.168.1.50", "", false)
	if err != nil {
		t.Fatalf("unexpected error subscribing external client: %v", err)
	}
	if externalClient.Internal {
		t.Error("expected client to have Internal = false")
	}

	st2, _ := hub.GetStatus("stream-internal-1")
	if len(st2.ActiveClients) != 1 {
		t.Errorf("expected exactly 1 external active client, got %d", len(st2.ActiveClients))
	}
	if st2.ActiveClients[0].ClientID != "ext-peer-1" {
		t.Errorf("expected active client to be ext-peer-1, got %s", st2.ActiveClients[0].ClientID)
	}
	if st2.TotalConnections != 1 {
		t.Errorf("expected 1 total connection, got %d", st2.TotalConnections)
	}

	// ListRestreams should also only report the external client
	list := hub.ListRestreams()
	if len(list) != 1 || len(list[0].ActiveClients) != 1 {
		t.Errorf("ListRestreams should only report external clients, got %v", list)
	}
}
