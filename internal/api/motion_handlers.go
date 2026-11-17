package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"cerberus/internal/record/motion"
)

func (s *Server) handleStreamMotionConfig(w http.ResponseWriter, r *http.Request, streamID string) {
	if _, err := s.store.Get(streamID); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	switch r.Method {
	case http.MethodGet:
		cfg := s.motion.GetCameraConfig(streamID)
		writeJSON(w, http.StatusOK, cfg)

	case http.MethodPut:
		var cfg motion.CameraConfig
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
			return
		}

		// Validation
		if cfg.Threshold < 1 || cfg.Threshold > 255 {
			cfg.Threshold = 12
		}
		if cfg.MinArea <= 0 || cfg.MinArea > 1.0 {
			cfg.MinArea = 0.02
		}
		for i, zone := range cfg.ExclusionZones {
			if zone.ID == "" {
				cfg.ExclusionZones[i].ID = fmt.Sprintf("zone-%d", i+1)
			}
			// Clamp normalized coordinates
			if zone.X < 0 {
				cfg.ExclusionZones[i].X = 0
			}
			if zone.Y < 0 {
				cfg.ExclusionZones[i].Y = 0
			}
			if zone.Width < 0 {
				cfg.ExclusionZones[i].Width = 0
			}
			if zone.Height < 0 {
				cfg.ExclusionZones[i].Height = 0
			}
		}

		s.motion.SetCameraConfig(streamID, cfg)
		writeJSON(w, http.StatusOK, s.motion.GetCameraConfig(streamID))

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleStreamMotionArm(w http.ResponseWriter, r *http.Request, streamID string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if _, err := s.store.Get(streamID); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	var req struct {
		Armed *bool `json:"armed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
		return
	}

	armed := true
	if req.Armed != nil {
		armed = *req.Armed
	}

	s.motion.Arm(streamID, armed)
	st := s.motion.State(streamID)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleMotionEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	streamID := r.URL.Query().Get("stream_id")
	var startTime, endTime time.Time

	if startStr := r.URL.Query().Get("start"); startStr != "" {
		t, err := time.Parse(time.RFC3339, startStr)
		if err == nil {
			startTime = t
		}
	}
	if endStr := r.URL.Query().Get("end"); endStr != "" {
		t, err := time.Parse(time.RFC3339, endStr)
		if err == nil {
			endTime = t
		}
	}

	store := s.motion.EventStore()
	if store == nil {
		writeJSON(w, http.StatusOK, []motion.MotionEvent{})
		return
	}

	events, err := store.GetEvents(streamID, startTime, endTime)
	if err != nil {
		http.Error(w, "failed to query motion events: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if events == nil {
		events = []motion.MotionEvent{}
	}

	writeJSON(w, http.StatusOK, events)
}

func (s *Server) handleMotionEventsStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	streamID := r.URL.Query().Get("stream_id")
	var tags []string
	tagParam := r.URL.Query().Get("tags")
	if tagParam == "" {
		tagParam = r.URL.Query().Get("tag")
	}
	if tagParam != "" {
		for _, t := range strings.Split(tagParam, ",") {
			t = strings.TrimSpace(t)
			if t != "" {
				tags = append(tags, t)
			}
		}
	}

	notifier := s.motion.Notifier()
	if notifier == nil {
		http.Error(w, "motion notifier not initialized", http.StatusInternalServerError)
		return
	}

	subID, ch := notifier.Subscribe(streamID, tags)
	defer notifier.Unsubscribe(subID)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	// Initial ping
	_, _ = fmt.Fprintf(w, "event: ping\ndata: {}\n\n")
	flusher.Flush()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return

		case notif, open := <-ch:
			if !open {
				return
			}
			_, err := fmt.Fprintf(w, "event: motion\ndata: %s\n\n", notif.JSONBytes())
			if err != nil {
				return
			}
			flusher.Flush()

		case <-heartbeat.C:
			_, err := fmt.Fprintf(w, "event: ping\ndata: {}\n\n")
			if err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
