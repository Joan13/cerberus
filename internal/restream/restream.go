package restream

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"cerberus/internal/stream"
)

var (
	ErrPathConflict        = errors.New("restream slug path already in use")
	ErrPortConflict        = errors.New("restream port already in use")
	ErrNotFound            = errors.New("restream configuration not found")
	ErrClientNotFound      = errors.New("active client not found")
	ErrUnauthorized        = errors.New("client authentication token invalid")
	ErrMaxClientsReached   = errors.New("maximum number of concurrent clients reached")
)

// RestreamConfig defines settings for a fan-out jumpbox proxy feed.
type RestreamConfig struct {
	ID          string `json:"id"`
	StreamID    string `json:"stream_id"`
	Enabled     bool   `json:"enabled"`
	Slug        string `json:"slug"` // e.g. "/live/entrance-cam"
	Port        int    `json:"port"` // e.g. 8554
	RequireAuth bool   `json:"require_auth"`
	Token       string `json:"token,omitempty"`
	MaxClients  int    `json:"max_clients"`
}

// ActiveClient represents a downstream peer connected to a restream proxy.
type ActiveClient struct {
	mu          *sync.RWMutex
	ClientID    string    `json:"client_id"`
	StreamID    string    `json:"stream_id"`
	Identity    string    `json:"identity"` // Peer IP or authenticated user token
	ConnectedAt time.Time `json:"connected_at"`
	BytesSent   int64     `json:"bytes_sent"`
	Bitrate     float64   `json:"bitrate_kbps"`
	Internal    bool      `json:"internal,omitempty"`
	ch          chan stream.Packet
}

func (c *ActiveClient) RecordSent(pktLen int64) {
	if c.mu != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
	}
	c.BytesSent += pktLen
	elapsed := time.Since(c.ConnectedAt).Seconds()
	if elapsed > 0 {
		c.Bitrate = (float64(c.BytesSent*8) / 1000.0) / elapsed
	}
}

func (c *ActiveClient) Snapshot() ActiveClient {
	if c.mu != nil {
		c.mu.RLock()
		defer c.mu.RUnlock()
	}
	return ActiveClient{
		ClientID:    c.ClientID,
		StreamID:    c.StreamID,
		Identity:    c.Identity,
		ConnectedAt: c.ConnectedAt,
		BytesSent:   c.BytesSent,
		Bitrate:     c.Bitrate,
		Internal:    c.Internal,
	}
}

// SessionLog records historical completed or disconnected downstream restream sessions.
type SessionLog struct {
	ClientID       string        `json:"client_id"`
	StreamID       string        `json:"stream_id"`
	Identity       string        `json:"identity"`
	ConnectedAt    time.Time     `json:"connected_at"`
	DisconnectedAt time.Time     `json:"disconnected_at"`
	Duration       time.Duration `json:"duration"`
	BytesSent      int64         `json:"bytes_sent"`
	Reason         string        `json:"reason"`
}

// RestreamStatus tracks real-time engine statistics for a restream.
type RestreamStatus struct {
	StreamID         string         `json:"stream_id"`
	Slug             string         `json:"slug"`
	Port             int            `json:"port"`
	UpstreamActive   bool           `json:"upstream_active"`
	UpstreamError    string         `json:"upstream_error,omitempty"`
	ActiveClients    []ActiveClient `json:"active_clients"`
	TotalConnections int64          `json:"total_connections"`
}

// UpstreamFailureSignal notifies subscribers when the source camera feed drops.
type UpstreamFailureSignal struct {
	StreamID string    `json:"stream_id"`
	Reason   string    `json:"reason"`
	FailedAt time.Time `json:"failed_at"`
}

// Hub manages 1-to-N fan-out broad-casting, client sessions, and conflict checks.
type Hub struct {
	mu           sync.RWMutex
	configs      map[string]RestreamConfig           // Key: StreamID
	subscribers  map[string]map[string]*ActiveClient // StreamID -> ClientID -> Client
	statuses     map[string]*RestreamStatus          // Key: StreamID
	failureChans map[string]chan UpstreamFailureSignal
	history      []SessionLog
}

// NewHub initializes an empty Restream Hub.
func NewHub() *Hub {
	return &Hub{
		configs:      make(map[string]RestreamConfig),
		subscribers:  make(map[string]map[string]*ActiveClient),
		statuses:     make(map[string]*RestreamStatus),
		failureChans: make(map[string]chan UpstreamFailureSignal),
		history:      make([]SessionLog, 0, 64),
	}
}

// ValidateConflict checks if a slug path and port collides with existing configs.
func (h *Hub) ValidateConflict(slug string, port int, currentStreamID string) error {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for streamID, cfg := range h.configs {
		if streamID == currentStreamID {
			continue
		}
		if cfg.Port > 0 && cfg.Port == port && cfg.Slug != "" && cfg.Slug == slug {
			return fmt.Errorf("%w: %s on port %d", ErrPathConflict, slug, port)
		}
	}
	return nil
}

// RegisterRestream adds or updates a restream configuration in the hub.
func (h *Hub) RegisterRestream(cfg RestreamConfig) error {
	if err := h.ValidateConflict(cfg.Slug, cfg.Port, cfg.StreamID); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	h.configs[cfg.StreamID] = cfg

	if _, exists := h.subscribers[cfg.StreamID]; !exists {
		h.subscribers[cfg.StreamID] = make(map[string]*ActiveClient)
	}

	if _, exists := h.statuses[cfg.StreamID]; !exists {
		h.statuses[cfg.StreamID] = &RestreamStatus{
			StreamID:       cfg.StreamID,
			Slug:           cfg.Slug,
			Port:           cfg.Port,
			UpstreamActive: true,
			ActiveClients:  make([]ActiveClient, 0),
		}
	} else {
		h.statuses[cfg.StreamID].Slug = cfg.Slug
		h.statuses[cfg.StreamID].Port = cfg.Port
	}

	if _, exists := h.failureChans[cfg.StreamID]; !exists {
		h.failureChans[cfg.StreamID] = make(chan UpstreamFailureSignal, 10)
	}

	return nil
}

// UnregisterRestream removes a restream configuration and disconnects all clients.
func (h *Hub) UnregisterRestream(streamID string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if clients, ok := h.subscribers[streamID]; ok {
		now := time.Now()
		for _, client := range clients {
			close(client.ch)
			if !client.Internal {
				h.history = append(h.history, SessionLog{
					ClientID:       client.ClientID,
					StreamID:       client.StreamID,
					Identity:       client.Identity,
					ConnectedAt:    client.ConnectedAt,
					DisconnectedAt: now,
					Duration:       now.Sub(client.ConnectedAt),
					BytesSent:      client.BytesSent,
					Reason:         "unregistered",
				})
			}
		}
		if len(h.history) > 200 {
			h.history = h.history[len(h.history)-200:]
		}
		delete(h.subscribers, streamID)
	}

	delete(h.configs, streamID)
	delete(h.statuses, streamID)
	delete(h.failureChans, streamID)
}

// SubscribeClient registers a new downstream client for a stream.
func (h *Hub) SubscribeClient(streamID, clientID, identity, token string, internal ...bool) (*ActiveClient, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	isInternal := len(internal) > 0 && internal[0]

	cfg, exists := h.configs[streamID]
	if !exists {
		return nil, ErrNotFound
	}

	if cfg.RequireAuth && (cfg.Token == "" || token != cfg.Token) {
		return nil, ErrUnauthorized
	}

	if h.subscribers[streamID] == nil {
		h.subscribers[streamID] = make(map[string]*ActiveClient)
	}

	if cfg.MaxClients > 0 && len(h.subscribers[streamID]) >= cfg.MaxClients {
		return nil, ErrMaxClientsReached
	}

	client := &ActiveClient{
		mu:          &sync.RWMutex{},
		ClientID:    clientID,
		StreamID:    streamID,
		Identity:    identity,
		ConnectedAt: time.Now(),
		Internal:    isInternal,
		ch:          make(chan stream.Packet, 64),
	}

	h.subscribers[streamID][clientID] = client

	if !isInternal {
		if st, ok := h.statuses[streamID]; ok {
			st.TotalConnections++
		}
	}

	return client, nil
}

// Packets exposes the client's fan-out channel so a transport can write the
// stream to a downstream peer. The channel closes when the client is
// disconnected, which is how a peer learns it was kicked.
func (c *ActiveClient) Packets() <-chan stream.Packet { return c.ch }

// DisconnectClient disconnects a specific client by clientID (admin kick).
func (h *Hub) DisconnectClient(streamID, clientID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	clients, exists := h.subscribers[streamID]
	if !exists {
		return ErrNotFound
	}

	client, found := clients[clientID]
	if !found {
		return ErrClientNotFound
	}

	close(client.ch)
	delete(clients, clientID)

	now := time.Now()
	snap := client.Snapshot()
	if !snap.Internal {
		h.history = append(h.history, SessionLog{
			ClientID:       snap.ClientID,
			StreamID:       snap.StreamID,
			Identity:       snap.Identity,
			ConnectedAt:    snap.ConnectedAt,
			DisconnectedAt: now,
			Duration:       now.Sub(snap.ConnectedAt),
			BytesSent:      snap.BytesSent,
			Reason:         "kicked",
		})
		if len(h.history) > 200 {
			h.history = h.history[len(h.history)-200:]
		}
	}

	return nil
}

// GetHistory returns historical completed/disconnected sessions, optionally filtered by streamID.
func (h *Hub) GetHistory(streamID string) []SessionLog {
	h.mu.RLock()
	defer h.mu.RUnlock()

	if streamID == "" {
		out := make([]SessionLog, len(h.history))
		copy(out, h.history)
		return out
	}

	var out []SessionLog
	for _, entry := range h.history {
		if entry.StreamID == streamID {
			out = append(out, entry)
		}
	}
	return out
}

// BroadcastPacket distributes a single packet from the upstream source to all subscribers (1->N fan-out).
func (h *Hub) BroadcastPacket(streamID string, pkt stream.Packet) int {
	h.mu.RLock()
	defer h.mu.RUnlock()

	clients, exists := h.subscribers[streamID]
	if !exists || len(clients) == 0 {
		return 0
	}

	sentCount := 0
	pktLen := int64(len(pkt.Data))

	for _, client := range clients {
		select {
		case client.ch <- pkt:
			client.RecordSent(pktLen)
			sentCount++
		default:
			// Non-blocking drop if client buffer is full
		}
	}

	return sentCount
}

// SignalUpstreamFailure marks upstream stream as failed and notifies subscribers.
func (h *Hub) SignalUpstreamFailure(streamID, reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if st, exists := h.statuses[streamID]; exists {
		st.UpstreamActive = false
		st.UpstreamError = reason
	}

	sig := UpstreamFailureSignal{
		StreamID: streamID,
		Reason:   reason,
		FailedAt: time.Now(),
	}

	if ch, ok := h.failureChans[streamID]; ok {
		select {
		case ch <- sig:
			default:
		}
	}
}

// GetStatus returns the current RestreamStatus for a stream.
func (h *Hub) GetStatus(streamID string) (*RestreamStatus, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	st, exists := h.statuses[streamID]
	if !exists {
		return nil, ErrNotFound
	}

	// Copy active clients list (exclude internal observers like wall tiles)
	clients := make([]ActiveClient, 0)
	if subs, ok := h.subscribers[streamID]; ok {
		for _, c := range subs {
			if !c.Internal {
				clients = append(clients, c.Snapshot())
			}
		}
	}

	res := *st
	res.ActiveClients = clients
	return &res, nil
}

// ListRestreams returns all configured restreams with active status.
func (h *Hub) ListRestreams() []RestreamStatus {
	h.mu.RLock()
	defer h.mu.RUnlock()

	list := make([]RestreamStatus, 0, len(h.statuses))
	for streamID, st := range h.statuses {
		clients := make([]ActiveClient, 0)
		if subs, ok := h.subscribers[streamID]; ok {
			for _, c := range subs {
				if !c.Internal {
					clients = append(clients, c.Snapshot())
				}
			}
		}
		item := *st
		item.ActiveClients = clients
		list = append(list, item)
	}
	return list
}

// GetFailureChan returns the upstream failure signal channel for a stream.
func (h *Hub) GetFailureChan(streamID string) (<-chan UpstreamFailureSignal, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	ch, exists := h.failureChans[streamID]
	return ch, exists
}
