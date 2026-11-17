package motion

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// MotionEvent represents a persistent record of a detected motion interval.
type MotionEvent struct {
	ID        string    `json:"id"`
	StreamID  string    `json:"stream_id"`
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`
	PeakScore float64   `json:"peak_score"`
	ClipID    string    `json:"clip_id,omitempty"`
}

// EventStore defines storage and retrieval for motion events.
type EventStore interface {
	RecordStart(streamID string, startTime time.Time, score float64) (string, error)
	RecordUpdate(eventID string, score float64) error
	RecordEnd(eventID string, endTime time.Time, clipID string) error
	GetEvents(streamID string, start, end time.Time) ([]MotionEvent, error)
	GetEvent(eventID string) (MotionEvent, error)
}

// MemoryEventStore implements EventStore in memory with optional JSON file persistence.
type MemoryEventStore struct {
	mu         sync.RWMutex
	persistDir string
	events     map[string]MotionEvent // eventID -> MotionEvent
	byStream   map[string][]string    // streamID -> []eventID
}

// NewMemoryEventStore creates an EventStore that optionally persists to disk.
func NewMemoryEventStore(persistDir string) *MemoryEventStore {
	store := &MemoryEventStore{
		persistDir: persistDir,
		events:     make(map[string]MotionEvent),
		byStream:   make(map[string][]string),
	}

	if persistDir != "" {
		_ = os.MkdirAll(persistDir, 0o755)
		_ = store.loadFromDisk()
	}

	return store
}

func (s *MemoryEventStore) filePath() string {
	return filepath.Join(s.persistDir, "motion_events.json")
}

func (s *MemoryEventStore) loadFromDisk() error {
	path := s.filePath()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	var list []MotionEvent
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ev := range list {
		s.events[ev.ID] = ev
		s.byStream[ev.StreamID] = append(s.byStream[ev.StreamID], ev.ID)
	}
	return nil
}

func (s *MemoryEventStore) persistLocked() {
	if s.persistDir == "" {
		return
	}

	list := make([]MotionEvent, 0, len(s.events))
	for _, ev := range s.events {
		list = append(list, ev)
	}

	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}

	tmpFile := s.filePath() + ".tmp"
	if err := os.WriteFile(tmpFile, data, 0o644); err == nil {
		_ = os.Rename(tmpFile, s.filePath())
	}
}

// RecordStart registers the beginning of a motion event.
func (s *MemoryEventStore) RecordStart(streamID string, startTime time.Time, score float64) (string, error) {
	if streamID == "" {
		return "", errors.New("stream ID cannot be empty")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	id := uuid.NewString()
	ev := MotionEvent{
		ID:        id,
		StreamID:  streamID,
		StartTime: startTime.UTC(),
		EndTime:   startTime.UTC(),
		PeakScore: score,
	}

	s.events[id] = ev
	s.byStream[streamID] = append(s.byStream[streamID], id)
	s.persistLocked()

	return id, nil
}

// RecordUpdate updates the peak score and duration of an ongoing event.
func (s *MemoryEventStore) RecordUpdate(eventID string, score float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	ev, exists := s.events[eventID]
	if !exists {
		return fmt.Errorf("motion event %s not found", eventID)
	}

	if score > ev.PeakScore {
		ev.PeakScore = score
	}
	ev.EndTime = time.Now().UTC()
	s.events[eventID] = ev
	s.persistLocked()

	return nil
}

// RecordEnd marks the completion of a motion event and associates any generated recording clip.
func (s *MemoryEventStore) RecordEnd(eventID string, endTime time.Time, clipID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	ev, exists := s.events[eventID]
	if !exists {
		return fmt.Errorf("motion event %s not found", eventID)
	}

	if endTime.IsZero() {
		endTime = time.Now().UTC()
	}
	ev.EndTime = endTime.UTC()
	if clipID != "" {
		ev.ClipID = clipID
	}

	s.events[eventID] = ev
	s.persistLocked()

	return nil
}

// GetEvents retrieves motion events matching streamID within the given time range.
func (s *MemoryEventStore) GetEvents(streamID string, start, end time.Time) ([]MotionEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []MotionEvent

	var ids []string
	if streamID != "" {
		ids = s.byStream[streamID]
	} else {
		ids = make([]string, 0, len(s.events))
		for id := range s.events {
			ids = append(ids, id)
		}
	}

	for _, id := range ids {
		ev, ok := s.events[id]
		if !ok {
			continue
		}

		if !start.IsZero() && ev.EndTime.Before(start) {
			continue
		}
		if !end.IsZero() && ev.StartTime.After(end) {
			continue
		}

		result = append(result, ev)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].StartTime.Before(result[j].StartTime)
	})

	return result, nil
}

// GetEvent returns a single motion event by ID.
func (s *MemoryEventStore) GetEvent(eventID string) (MotionEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ev, exists := s.events[eventID]
	if !exists {
		return MotionEvent{}, fmt.Errorf("motion event %s not found", eventID)
	}
	return ev, nil
}

// DumpJSON writes all events as JSON to writer w.
func (s *MemoryEventStore) DumpJSON(w io.Writer) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	list := make([]MotionEvent, 0, len(s.events))
	for _, ev := range s.events {
		list = append(list, ev)
	}
	return json.NewEncoder(w).Encode(list)
}
