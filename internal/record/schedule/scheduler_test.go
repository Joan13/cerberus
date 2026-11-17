package schedule

import (
	"sync"
	"testing"
	"time"

	"cerberus/internal/record/engine"
)

type mockRecordingEngine struct {
	mu             sync.Mutex
	recordingTypes map[string]engine.RecordingType
}

func newMockRecordingEngine() *mockRecordingEngine {
	return &mockRecordingEngine{
		recordingTypes: make(map[string]engine.RecordingType),
	}
}

func (m *mockRecordingEngine) StartScheduled(streamID string, segmentDuration time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.recordingTypes[streamID]; exists {
		return engine.ErrSessionExists
	}
	m.recordingTypes[streamID] = engine.RecordingTypeScheduled
	return nil
}

func (m *mockRecordingEngine) StopScheduled(streamID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.recordingTypes[streamID] == engine.RecordingTypeScheduled {
		delete(m.recordingTypes, streamID)
	}
	return nil
}

func (m *mockRecordingEngine) IsRecording(streamID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.recordingTypes[streamID]
	return ok
}

func (m *mockRecordingEngine) GetRecordingType(streamID string) (engine.RecordingType, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.recordingTypes[streamID]
	return t, ok
}

func (m *mockRecordingEngine) SetManualRecording(streamID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recordingTypes[streamID] = engine.RecordingTypeManual
}

func TestIsScheduleActive_SameDay(t *testing.T) {
	sched := Schedule{
		ID:         "sched_day",
		StreamID:   "cam1",
		Enabled:    true,
		DaysOfWeek: []time.Weekday{time.Monday, time.Wednesday},
		StartTime:  "08:00",
		EndTime:    "18:00",
	}

	// Monday 10:00 -> active
	t1 := time.Date(2026, 8, 31, 10, 0, 0, 0, time.UTC) // Aug 31 2026 is Monday
	if !IsScheduleActive(sched, t1) {
		t.Errorf("expected schedule to be active on Monday 10:00")
	}

	// Monday 07:00 -> inactive
	t2 := time.Date(2026, 8, 31, 7, 0, 0, 0, time.UTC)
	if IsScheduleActive(sched, t2) {
		t.Errorf("expected schedule to be inactive on Monday 07:00")
	}

	// Tuesday 10:00 -> inactive (not in DaysOfWeek)
	t3 := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	if IsScheduleActive(sched, t3) {
		t.Errorf("expected schedule to be inactive on Tuesday 10:00")
	}
}

func TestIsScheduleActive_Overnight(t *testing.T) {
	sched := Schedule{
		ID:         "sched_overnight",
		StreamID:   "cam1",
		Enabled:    true,
		DaysOfWeek: []time.Weekday{time.Monday},
		StartTime:  "22:00",
		EndTime:    "06:00",
	}

	// Monday 23:00 -> active
	t1 := time.Date(2026, 8, 31, 23, 0, 0, 0, time.UTC)
	if !IsScheduleActive(sched, t1) {
		t.Errorf("expected overnight schedule to be active on Monday 23:00")
	}

	// Tuesday 03:00 -> active (part of Monday 22:00-06:00 overnight window)
	t2 := time.Date(2026, 9, 1, 3, 0, 0, 0, time.UTC)
	if !IsScheduleActive(sched, t2) {
		t.Errorf("expected overnight schedule to be active on Tuesday 03:00")
	}

	// Tuesday 07:00 -> inactive
	t3 := time.Date(2026, 9, 1, 7, 0, 0, 0, time.UTC)
	if IsScheduleActive(sched, t3) {
		t.Errorf("expected overnight schedule to be inactive on Tuesday 07:00")
	}

	// Sunday 23:00 -> inactive (Sunday is not configured in DaysOfWeek)
	t4 := time.Date(2026, 8, 30, 23, 0, 0, 0, time.UTC)
	if IsScheduleActive(sched, t4) {
		t.Errorf("expected overnight schedule to be inactive on Sunday 23:00")
	}
}

func TestScheduler_CRUD(t *testing.T) {
	engine := newMockRecordingEngine()
	s := NewScheduler(engine)

	sched := Schedule{
		ID:        "s1",
		StreamID:  "cam1",
		Enabled:   true,
		StartTime: "08:00",
		EndTime:   "18:00",
	}

	if err := s.AddSchedule(sched); err != nil {
		t.Fatalf("failed to add schedule: %v", err)
	}

	got, ok := s.GetSchedule("s1")
	if !ok || got.StreamID != "cam1" {
		t.Errorf("GetSchedule failed, got %+v, ok %v", got, ok)
	}

	sched.EndTime = "20:00"
	if err := s.UpdateSchedule(sched); err != nil {
		t.Fatalf("failed to update schedule: %v", err)
	}

	list := s.ListSchedules("cam1")
	if len(list) != 1 || list[0].EndTime != "20:00" {
		t.Errorf("ListSchedules returned invalid result: %+v", list)
	}

	if err := s.RemoveSchedule("s1"); err != nil {
		t.Fatalf("failed to remove schedule: %v", err)
	}

	if _, ok := s.GetSchedule("s1"); ok {
		t.Errorf("expected schedule to be removed")
	}
}

func TestScheduler_EvaluateSchedules(t *testing.T) {
	engine := newMockRecordingEngine()
	s := NewScheduler(engine)

	sched := Schedule{
		ID:         "s1",
		StreamID:   "cam1",
		Enabled:    true,
		DaysOfWeek: []time.Weekday{time.Monday},
		StartTime:  "08:00",
		EndTime:    "18:00",
	}
	_ = s.AddSchedule(sched)

	// Evaluate inside window
	tInside := time.Date(2026, 8, 31, 10, 0, 0, 0, time.UTC)
	s.EvaluateSchedules(tInside)

	if !engine.IsRecording("cam1") {
		t.Errorf("expected continuous recording to start for cam1 inside schedule window")
	}

	// Evaluate outside window
	tOutside := time.Date(2026, 8, 31, 19, 0, 0, 0, time.UTC)
	s.EvaluateSchedules(tOutside)

	if engine.IsRecording("cam1") {
		t.Errorf("expected continuous recording to stop for cam1 outside schedule window")
	}
}

func TestScheduler_BackgroundWorker(t *testing.T) {
	engine := newMockRecordingEngine()
	s := NewScheduler(engine, 50*time.Millisecond)

	if s.IsRunning() {
		t.Errorf("scheduler should not be running initially")
	}

	if err := s.Start(); err != nil {
		t.Fatalf("failed to start scheduler: %v", err)
	}
	if !s.IsRunning() {
		t.Errorf("scheduler should be running after Start")
	}

	time.Sleep(120 * time.Millisecond)
	s.Stop()

	if s.IsRunning() {
		t.Errorf("scheduler should not be running after Stop")
	}
}

func TestScheduler_DisambiguateManualAndScheduled(t *testing.T) {
	mockEng := newMockRecordingEngine()
	// Pre-populate manual recording session on cam1
	mockEng.SetManualRecording("cam1")

	s := NewScheduler(mockEng)
	sched := Schedule{
		ID:         "s1",
		StreamID:   "cam1",
		Enabled:    true,
		DaysOfWeek: []time.Weekday{time.Monday},
		StartTime:  "08:00",
		EndTime:    "18:00",
	}
	_ = s.AddSchedule(sched)

	// Evaluate inside window when manual recording is active
	tInside := time.Date(2026, 8, 31, 10, 0, 0, 0, time.UTC)
	s.EvaluateSchedules(tInside)

	// activeScheduled should NOT include cam1 because manual session was running
	s.mu.RLock()
	active := s.activeScheduled["cam1"]
	s.mu.RUnlock()
	if active {
		t.Errorf("expected activeScheduled to be false when manual session is active")
	}

	// Evaluate outside window -> manual recording should NOT be stopped by scheduler
	tOutside := time.Date(2026, 8, 31, 19, 0, 0, 0, time.UTC)
	s.EvaluateSchedules(tOutside)

	recType, ok := mockEng.GetRecordingType("cam1")
	if !ok || recType != engine.RecordingTypeManual {
		t.Errorf("expected manual session to remain active, got ok=%v, type=%v", ok, recType)
	}
}

