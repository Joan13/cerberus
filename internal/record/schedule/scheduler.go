package schedule

import (
	"fmt"
	"sync"
	"time"

	"cerberus/internal/record/engine"
)

// Schedule defines active recording windows for a camera stream.
type Schedule struct {
	ID              string         `json:"id"`
	StreamID        string         `json:"stream_id"`
	Enabled         bool           `json:"enabled"`
	DaysOfWeek      []time.Weekday `json:"days_of_week"`
	StartTime       string         `json:"start_time"`       // "HH:MM" 24h format
	EndTime         string         `json:"end_time"`         // "HH:MM" 24h format
	SegmentDuration time.Duration  `json:"segment_duration"` // optional continuous segment duration
}

// RecordingEngine defines the required engine interface for controlling stream recordings.
type RecordingEngine interface {
	StartScheduled(streamID string, segmentDuration time.Duration) error
	StopScheduled(streamID string) error
	IsRecording(streamID string) bool
	GetRecordingType(streamID string) (engine.RecordingType, bool)
}

// Scheduler manages per-camera automated recording schedules.
type Scheduler struct {
	mu              sync.RWMutex
	engine          RecordingEngine
	schedules       map[string]Schedule
	checkInterval   time.Duration
	running         bool
	stopChan        chan struct{}
	doneChan        chan struct{}
	activeScheduled map[string]bool
}

// NewScheduler creates a new Scheduler instance.
func NewScheduler(engine RecordingEngine, checkInterval ...time.Duration) *Scheduler {
	interval := 5 * time.Second
	if len(checkInterval) > 0 && checkInterval[0] > 0 {
		interval = checkInterval[0]
	}

	return &Scheduler{
		engine:          engine,
		schedules:       make(map[string]Schedule),
		checkInterval:   interval,
		activeScheduled: make(map[string]bool),
	}
}

// AddSchedule adds a new schedule definition.
func (s *Scheduler) AddSchedule(sched Schedule) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if sched.ID == "" {
		return fmt.Errorf("schedule ID cannot be empty")
	}
	if sched.StreamID == "" {
		return fmt.Errorf("stream ID cannot be empty")
	}
	if _, _, err := parseHHMM(sched.StartTime); err != nil {
		return fmt.Errorf("invalid StartTime: %w", err)
	}
	if _, _, err := parseHHMM(sched.EndTime); err != nil {
		return fmt.Errorf("invalid EndTime: %w", err)
	}

	s.schedules[sched.ID] = sched
	return nil
}

// UpdateSchedule updates an existing schedule.
func (s *Scheduler) UpdateSchedule(sched Schedule) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.schedules[sched.ID]; !exists {
		return fmt.Errorf("schedule with ID %s not found", sched.ID)
	}
	if _, _, err := parseHHMM(sched.StartTime); err != nil {
		return fmt.Errorf("invalid StartTime: %w", err)
	}
	if _, _, err := parseHHMM(sched.EndTime); err != nil {
		return fmt.Errorf("invalid EndTime: %w", err)
	}

	s.schedules[sched.ID] = sched
	return nil
}

// RemoveSchedule removes a schedule by ID.
func (s *Scheduler) RemoveSchedule(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.schedules[id]; !exists {
		return fmt.Errorf("schedule with ID %s not found", id)
	}

	delete(s.schedules, id)
	return nil
}

// GetSchedule retrieves a schedule by ID.
func (s *Scheduler) GetSchedule(id string) (Schedule, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sched, exists := s.schedules[id]
	return sched, exists
}

// ListSchedules lists schedules, optionally filtered by streamID.
func (s *Scheduler) ListSchedules(streamID string) []Schedule {
	s.mu.RLock()
	defer s.mu.RUnlock()

	list := make([]Schedule, 0, len(s.schedules))
	for _, sched := range s.schedules {
		if streamID == "" || sched.StreamID == streamID {
			list = append(list, sched)
		}
	}
	return list
}

// Start launches the background schedule evaluation worker.
func (s *Scheduler) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.running {
		return fmt.Errorf("scheduler is already running")
	}

	s.running = true
	s.stopChan = make(chan struct{})
	s.doneChan = make(chan struct{})

	go s.runLoop()
	return nil
}

// Stop terminates the background schedule evaluation worker.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	close(s.stopChan)
	done := s.doneChan
	s.mu.Unlock()

	if done != nil {
		<-done
	}
}

// IsRunning returns true if background evaluation loop is active.
func (s *Scheduler) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// EvaluateSchedules evaluates all schedules against timestamp `now` and triggers recorder start/stop transitions.
func (s *Scheduler) EvaluateSchedules(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Group schedules by StreamID
	streamSchedules := make(map[string][]Schedule)
	for _, sched := range s.schedules {
		if sched.Enabled {
			streamSchedules[sched.StreamID] = append(streamSchedules[sched.StreamID], sched)
		}
	}

	// Track which streams should be active
	shouldBeActive := make(map[string]time.Duration)

	for streamID, scheds := range streamSchedules {
		for _, sched := range scheds {
			if IsScheduleActive(sched, now) {
				segDur := sched.SegmentDuration
				if segDur <= 0 {
					segDur = 15 * time.Minute
				}
				shouldBeActive[streamID] = segDur
				break
			}
		}
	}

	// 1. Start scheduled recording for streams entering active window
	for streamID, segDur := range shouldBeActive {
		if !s.activeScheduled[streamID] {
			if s.engine != nil {
				err := s.engine.StartScheduled(streamID, segDur)
				if err == nil {
					s.activeScheduled[streamID] = true
				} else if recType, ok := s.engine.GetRecordingType(streamID); ok && recType == engine.RecordingTypeScheduled {
					s.activeScheduled[streamID] = true
				}
			} else {
				s.activeScheduled[streamID] = true
			}
		}
	}

	// 2. Stop scheduled recording for streams exiting all active windows
	for streamID := range s.activeScheduled {
		if _, active := shouldBeActive[streamID]; !active {
			if s.engine != nil {
				_ = s.engine.StopScheduled(streamID)
			}
			delete(s.activeScheduled, streamID)
		}
	}
}

func (s *Scheduler) runLoop() {
	defer close(s.doneChan)

	ticker := time.NewTicker(s.checkInterval)
	defer ticker.Stop()

	// Initial evaluation run
	s.EvaluateSchedules(time.Now().UTC())

	for {
		select {
		case <-s.stopChan:
			return
		case <-ticker.C:
			s.EvaluateSchedules(time.Now().UTC())
		}
	}
}

// IsScheduleActive checks whether `now` falls within the configured schedule window.
func IsScheduleActive(sched Schedule, t time.Time) bool {
	if !sched.Enabled {
		return false
	}

	startH, startM, err1 := parseHHMM(sched.StartTime)
	endH, endM, err2 := parseHHMM(sched.EndTime)
	if err1 != nil || err2 != nil {
		return false
	}

	startMin := startH*60 + startM
	endMin := endH*60 + endM
	currMin := t.Hour()*60 + t.Minute()

	matchesDay := func(day time.Weekday) bool {
		if len(sched.DaysOfWeek) == 0 {
			return true
		}
		for _, d := range sched.DaysOfWeek {
			if d == day {
				return true
			}
		}
		return false
	}

	if startMin == endMin {
		// 24-hour full day window
		return matchesDay(t.Weekday())
	}

	if startMin < endMin {
		// Standard same-day window (e.g., 08:00 to 18:00)
		if currMin >= startMin && currMin < endMin {
			return matchesDay(t.Weekday())
		}
		return false
	}

	// Overnight window crossing midnight (e.g., 22:00 to 06:00)
	if currMin >= startMin {
		return matchesDay(t.Weekday())
	}
	if currMin < endMin {
		yesterday := t.AddDate(0, 0, -1).Weekday()
		return matchesDay(yesterday)
	}

	return false
}

func parseHHMM(s string) (int, int, error) {
	var h, m int
	n, err := fmt.Sscanf(s, "%d:%d", &h, &m)
	if err != nil || n != 2 || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("invalid HH:MM format: %s", s)
	}
	return h, m, nil
}
