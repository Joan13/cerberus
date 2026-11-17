package motion

import (
	"testing"
	"time"
)

func TestMemoryEventStore_Lifecycle(t *testing.T) {
	tempDir := t.TempDir()
	store := NewMemoryEventStore(tempDir)

	start := time.Now().UTC().Add(-10 * time.Second)
	evID, err := store.RecordStart("cam-1", start, 0.42)
	if err != nil {
		t.Fatalf("failed to record start: %v", err)
	}

	if err := store.RecordUpdate(evID, 0.88); err != nil {
		t.Fatalf("failed to record update: %v", err)
	}

	end := time.Now().UTC()
	if err := store.RecordEnd(evID, end, "clip-123"); err != nil {
		t.Fatalf("failed to record end: %v", err)
	}

	ev, err := store.GetEvent(evID)
	if err != nil {
		t.Fatalf("failed to get event: %v", err)
	}

	if ev.StreamID != "cam-1" {
		t.Errorf("expected StreamID cam-1, got %s", ev.StreamID)
	}
	if ev.PeakScore != 0.88 {
		t.Errorf("expected peak score 0.88, got %f", ev.PeakScore)
	}
	if ev.ClipID != "clip-123" {
		t.Errorf("expected ClipID clip-123, got %s", ev.ClipID)
	}

	// Test persistence across reloads
	store2 := NewMemoryEventStore(tempDir)
	evReloaded, err := store2.GetEvent(evID)
	if err != nil {
		t.Fatalf("failed to get reloaded event: %v", err)
	}
	if evReloaded.ClipID != "clip-123" {
		t.Errorf("expected persistent ClipID clip-123, got %s", evReloaded.ClipID)
	}

	// Test range query
	events, err := store2.GetEvents("cam-1", start.Add(-time.Minute), end.Add(time.Minute))
	if err != nil {
		t.Fatalf("failed to query events: %v", err)
	}
	if len(events) != 1 {
		t.Errorf("expected 1 event, got %d", len(events))
	}
}

func TestNotifier_SubscribeAndBroadcast(t *testing.T) {
	notifier := NewNotifier()

	subID, ch := notifier.Subscribe("cam-1", nil)
	defer notifier.Unsubscribe(subID)

	testNotif := MotionNotification{
		EventID:   "evt-1",
		StreamID:  "cam-1",
		State:     "started",
		Score:     0.55,
		Timestamp: time.Now().UTC(),
	}

	notifier.Broadcast(testNotif)

	select {
	case received := <-ch:
		if received.EventID != "evt-1" || received.Score != 0.55 {
			t.Errorf("unexpected notification received: %+v", received)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for notification")
	}

	// Test filter: notifications for cam-2 should not arrive on cam-1 subscription
	notifier.Broadcast(MotionNotification{
		EventID:  "evt-2",
		StreamID: "cam-2",
		State:    "started",
	})

	select {
	case unexpected := <-ch:
		t.Fatalf("received unexpected notification for different stream: %+v", unexpected)
	case <-time.After(50 * time.Millisecond):
		// Success: filtered out
	}
}

func TestNotifier_TagFiltering(t *testing.T) {
	notifier := NewNotifier()
	notifier.SetTagResolver(func(streamID string) []string {
		if streamID == "cam-north" {
			return []string{"perimeter", "outdoor"}
		}
		if streamID == "cam-lobby" {
			return []string{"indoor"}
		}
		return nil
	})

	subPerimeter, chPerimeter := notifier.Subscribe("", []string{"perimeter"})
	defer notifier.Unsubscribe(subPerimeter)

	subIndoor, chIndoor := notifier.Subscribe("", []string{"indoor"})
	defer notifier.Unsubscribe(subIndoor)

	notifier.Broadcast(MotionNotification{
		EventID:  "evt-north",
		StreamID: "cam-north",
		State:    "started",
	})

	select {
	case rec := <-chPerimeter:
		if rec.EventID != "evt-north" {
			t.Errorf("expected evt-north, got %s", rec.EventID)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("timeout waiting for perimeter tag notification")
	}

	select {
	case unexpected := <-chIndoor:
		t.Fatalf("indoor sub received unexpected notification: %+v", unexpected)
	case <-time.After(50 * time.Millisecond):
		// Success: filtered out
	}
}
