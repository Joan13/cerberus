package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cerberus/internal/stream/store"
)

func TestTimelineHandler(t *testing.T) {
	// Allow localhost URLs used by this test's fake stream config.
	_ = os.Setenv("CERBERUS_ALLOW_LOOPBACK", "true")

	tempDir, err := os.MkdirTemp("", "timeline_test_*")
	if err != nil {
		t.Fatalf("mktemp: %v", err)
	}
	defer os.RemoveAll(tempDir)

	st := store.NewStore()
	cam, err := st.Add(store.StreamConfig{
		Name:     "Front Porch",
		URL:      "http://localhost:9000/mjpeg",
		Protocol: store.ProtocolMJPEG,
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("add stream: %v", err)
	}

	srv := NewServer(st)
	defer srv.Close()

	tok := testAdminToken(t, srv)

	// 1. Seed a motion event into the event store
	now := time.Now().UTC().Truncate(time.Second)
	evStore := srv.motion.EventStore()
	if evStore != nil {
		mID, err := evStore.RecordStart(cam.ID, now.Add(-10*time.Minute), 0.15)
		if err == nil {
			_ = evStore.RecordEnd(mID, now.Add(-8*time.Minute), "")
		}
	}

	// 2. Create a dummy recorded file and index it in the catalog
	clipFile := filepath.Join(tempDir, cam.ID+"_manual_test.mp4")
	if err := os.WriteFile(clipFile, []byte("fake-mp4-stream-data-bytes"), 0o644); err != nil {
		t.Fatalf("write fake clip: %v", err)
	}
	clip, err := srv.catalog.RegisterClip(clipFile)
	if err != nil {
		t.Fatalf("register clip: %v", err)
	}

	api := httptest.NewServer(srv)
	defer api.Close()

	// Test GET /api/v1/timeline (authenticated)
	req, _ := http.NewRequest(http.MethodGet, api.URL+"/api/v1/timeline?stream_id="+cam.ID, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get timeline: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}

	var items []TimelineItem
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		t.Fatalf("decode timeline: %v", err)
	}

	if len(items) == 0 {
		t.Fatal("expected at least 1 timeline item, got 0")
	}

	// Check that stream name was resolved
	for _, it := range items {
		if it.StreamName != "Front Porch" {
			t.Errorf("expected StreamName 'Front Porch', got %q", it.StreamName)
		}
	}

	// Test streaming clip via /api/v1/clips/:id/stream with range request
	streamReq, err := http.NewRequest(http.MethodGet, api.URL+"/api/v1/clips/"+clip.ID+"/stream", nil)
	if err != nil {
		t.Fatalf("create stream req: %v", err)
	}
	streamReq.Header.Set("Range", "bytes=0-5")
	streamReq.Header.Set("Authorization", "Bearer "+tok)

	streamResp, err := http.DefaultClient.Do(streamReq)
	if err != nil {
		t.Fatalf("do stream req: %v", err)
	}
	defer streamResp.Body.Close()

	if streamResp.StatusCode != http.StatusPartialContent && streamResp.StatusCode != http.StatusOK {
		t.Errorf("expected 206 Partial Content or 200, got %d", streamResp.StatusCode)
	}

	// Test PATCH /api/v1/clips/:id to update metadata
	patchBody := `{"name":"Entrance Incident","protected":true,"notes":"Visitor car parked outside","tags":["visitor","car"]}`
	patchReq, err := http.NewRequest(http.MethodPatch, api.URL+"/api/v1/clips/"+clip.ID, strings.NewReader(patchBody))
	if err != nil {
		t.Fatalf("create patch req: %v", err)
	}
	patchReq.Header.Set("Content-Type", "application/json")
	patchReq.Header.Set("Authorization", "Bearer "+tok)
	patchResp, err := http.DefaultClient.Do(patchReq)
	if err != nil {
		t.Fatalf("do patch req: %v", err)
	}
	defer patchResp.Body.Close()
	if patchResp.StatusCode != http.StatusOK {
		t.Errorf("expected 200 OK for PATCH clip, got %d", patchResp.StatusCode)
	}

	// Test GET /api/v1/clips/:id/download with Content-Disposition
	dlReq, err := http.NewRequest(http.MethodGet, api.URL+"/api/v1/clips/"+clip.ID+"/download", nil)
	if err != nil {
		t.Fatalf("create dl req: %v", err)
	}
	dlReq.Header.Set("Authorization", "Bearer "+tok)
	dlResp, err := http.DefaultClient.Do(dlReq)
	if err != nil {
		t.Fatalf("do dl req: %v", err)
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK {
		t.Errorf("expected 200 OK for download, got %d", dlResp.StatusCode)
	}
	cd := dlResp.Header.Get("Content-Disposition")
	if !strings.Contains(cd, "Entrance Incident") {
		t.Errorf("expected Content-Disposition with clean clip name, got %q", cd)
	}
}

func TestTimelineHandlerTypeFilter(t *testing.T) {
	_ = os.Setenv("CERBERUS_ALLOW_LOOPBACK", "true")

	st := store.NewStore()
	cam, _ := st.Add(store.StreamConfig{
		Name:     "Driveway",
		URL:      "http://localhost:9001/mjpeg",
		Protocol: store.ProtocolMJPEG,
		Enabled:  true,
	})

	srv := NewServer(st)
	defer srv.Close()

	tok := testAdminToken(t, srv)

	now := time.Now().UTC()
	if evStore := srv.motion.EventStore(); evStore != nil {
		mID, _ := evStore.RecordStart(cam.ID, now.Add(-5*time.Minute), 0.2)
		_ = evStore.RecordEnd(mID, now.Add(-4*time.Minute), "")
	}

	api := httptest.NewServer(srv)
	defer api.Close()

	// Filter only manual (should return empty since we only seeded motion)
	req1, _ := http.NewRequest(http.MethodGet, api.URL+"/api/v1/timeline?stream_id="+cam.ID+"&types=manual", nil)
	req1.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req1)
	if err != nil {
		t.Fatalf("get timeline filtered: %v", err)
	}
	defer resp.Body.Close()

	var items []TimelineItem
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		t.Fatalf("decode items: %v", err)
	}
	if len(items) != 0 {
		t.Errorf("expected 0 items for manual filter, got %d", len(items))
	}

	// Filter motion
	req2, _ := http.NewRequest(http.MethodGet, api.URL+"/api/v1/timeline?stream_id="+cam.ID+"&types=motion", nil)
	req2.Header.Set("Authorization", "Bearer "+tok)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("get timeline motion: %v", err)
	}
	defer resp2.Body.Close()

	var motionItems []TimelineItem
	if err := json.NewDecoder(resp2.Body).Decode(&motionItems); err != nil {
		t.Fatalf("decode motion items: %v", err)
	}
	if len(motionItems) != 1 {
		t.Errorf("expected 1 motion item, got %d", len(motionItems))
	}
}
