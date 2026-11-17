package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"cerberus/internal/record/catalog"
)

// TimelineItem represents a unified event on the timeline.
type TimelineItem struct {
	ID          string        `json:"id"`
	StreamID    string        `json:"stream_id"`
	StreamName  string        `json:"stream_name,omitempty"`
	Type        string        `json:"type"` // "motion", "manual", "continuous", "scheduled", "snapshot", "video_loss"
	StartTime   time.Time     `json:"start_time"`
	EndTime     time.Time     `json:"end_time"`
	DurationMs  int64         `json:"duration_ms"`
	Thumbnail   string        `json:"thumbnail_url,omitempty"`
	MediaURL    string        `json:"media_url,omitempty"`
	ClipID      string        `json:"clip_id,omitempty"`
	Score       float64       `json:"score,omitempty"`
	SizeBytes   int64         `json:"size_bytes,omitempty"`
}

// handleTimeline serves the aggregated timeline of motion events, recorded clips and snapshots.
func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	streamID := r.URL.Query().Get("stream_id")
	typesFilter := r.URL.Query().Get("types") // e.g. "motion,manual,continuous,snapshot"

	now := time.Now().UTC()
	start := now.Add(-24 * time.Hour) // default 24h window
	end := now

	if v := r.URL.Query().Get("start"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			start = t
		}
	}
	if v := r.URL.Query().Get("end"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			end = t
		}
	}

	typeMap := make(map[string]bool)
	if typesFilter != "" {
		for _, t := range strings.Split(typesFilter, ",") {
			typeMap[strings.TrimSpace(strings.ToLower(t))] = true
		}
	}
	allowType := func(t string) bool {
		if len(typeMap) == 0 {
			return true
		}
		return typeMap[strings.ToLower(t)]
	}

	var items []TimelineItem

	// 1. Collect motion events
	if allowType("motion") && s.motion != nil && s.motion.EventStore() != nil {
		motionEvents, err := s.motion.EventStore().GetEvents(streamID, start, end)
		if err == nil {
			for _, m := range motionEvents {
				dur := m.EndTime.Sub(m.StartTime)
				if dur < 0 {
					dur = 0
				}
				item := TimelineItem{
					ID:         "motion-" + m.ID,
					StreamID:   m.StreamID,
					Type:       "motion",
					StartTime:  m.StartTime,
					EndTime:    m.EndTime,
					DurationMs: dur.Milliseconds(),
					Score:      m.PeakScore,
					Thumbnail:  "/api/v1/streams/" + m.StreamID + "/snapshot?t=" + m.StartTime.Format(time.RFC3339),
				}
				items = append(items, item)
			}
		}
	}

	// 2. Collect recorded clips from catalog
	if s.catalog != nil {
		// Ensure catalog storage is fresh
		_ = s.catalog.ScanStorage()

		clips, err := s.catalog.ListClips(catalog.FilterParams{
			StreamID:  streamID,
			StartDate: start,
			EndDate:   end,
		})
		if err == nil {
			for _, c := range clips {
				clipType := string(c.Type)
				if !allowType(clipType) {
					continue
				}

				dur := c.Duration
				if dur == 0 && !c.EndTime.IsZero() && !c.StartTime.IsZero() {
					dur = c.EndTime.Sub(c.StartTime)
				}

				item := TimelineItem{
					ID:         "clip-" + c.ID,
					StreamID:   c.StreamID,
					Type:       clipType,
					StartTime:  c.StartTime,
					EndTime:    c.EndTime,
					DurationMs: dur.Milliseconds(),
					SizeBytes:  c.SizeBytes,
					ClipID:     c.ID,
					MediaURL:   "/api/v1/clips/" + c.ID + "/stream",
					Thumbnail:  "/api/v1/streams/" + c.StreamID + "/snapshot?t=" + c.StartTime.Format(time.RFC3339),
				}
				items = append(items, item)
			}
		}
	}

	// 3. Resolve camera names
	for i := range items {
		if cfg, err := s.store.Get(items[i].StreamID); err == nil && cfg.Name != "" {
			items[i].StreamName = cfg.Name
		} else {
			items[i].StreamName = items[i].StreamID
		}
	}

	// 4. Sort chronologically
	sort.Slice(items, func(i, j int) bool {
		return items[i].StartTime.Before(items[j].StartTime)
	})

	if items == nil {
		items = []TimelineItem{}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(items)
}
