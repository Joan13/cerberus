package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cerberus/internal/record/motion"
	"cerberus/internal/stream/store"
)

// authGet is a helper that performs an authenticated GET request.
func authGet(t *testing.T, srv *Server, token, url string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s failed: %v", url, err)
	}
	return resp
}

func TestMotionAPI_ConfigAndArm(t *testing.T) {
	st := store.NewStore()
	created, err := st.Add(store.StreamConfig{
		Name:     "Test Cam",
		URL:      "http://test/mjpeg",
		Protocol: store.ProtocolMJPEG,
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("failed to add stream: %v", err)
	}

	server := NewServer(st)
	ts := httptest.NewServer(server)
	defer ts.Close()

	tok := testAdminToken(t, server)

	// 1. GET initial motion config
	configURL := fmt.Sprintf("%s/api/v1/streams/%s/motion/config", ts.URL, created.ID)
	resp := authGet(t, server, tok, configURL)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var initCfg motion.CameraConfig
	if err := json.NewDecoder(resp.Body).Decode(&initCfg); err != nil {
		t.Fatalf("decode initCfg failed: %v", err)
	}

	// 2. PUT updated config with exclusion zones
	updateCfg := motion.CameraConfig{
		Threshold:   18,
		MinArea:     0.05,
		MinDuration: 300 * time.Millisecond,
		Cooldown:    6 * time.Second,
		ExclusionZones: []motion.ExclusionZone{
			{
				ID:     "zone-road",
				Label:  "Street Traffic",
				X:      0.0,
				Y:      0.7,
				Width:  1.0,
				Height: 0.3,
			},
		},
	}

	bodyBytes, _ := json.Marshal(updateCfg)
	req, _ := http.NewRequest(http.MethodPut, configURL, bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	putResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT config failed: %v", err)
	}
	defer putResp.Body.Close()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", putResp.StatusCode)
	}

	var savedCfg motion.CameraConfig
	if err := json.NewDecoder(putResp.Body).Decode(&savedCfg); err != nil {
		t.Fatalf("decode savedCfg failed: %v", err)
	}
	if savedCfg.Threshold != 18 || len(savedCfg.ExclusionZones) != 1 {
		t.Errorf("saved config mismatch: %+v", savedCfg)
	}

	// 3. POST arm motion
	armURL := fmt.Sprintf("%s/api/v1/streams/%s/motion/arm", ts.URL, created.ID)
	armReq, _ := http.NewRequest(http.MethodPost, armURL, strings.NewReader(`{"armed":true}`))
	armReq.Header.Set("Content-Type", "application/json")
	armReq.Header.Set("Authorization", "Bearer "+tok)
	armResp, err := http.DefaultClient.Do(armReq)
	if err != nil {
		t.Fatalf("POST arm failed: %v", err)
	}
	defer armResp.Body.Close()
	if armResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", armResp.StatusCode)
	}

	if !server.motion.IsArmed(created.ID) {
		t.Errorf("expected stream %s to be armed", created.ID)
	}
}

func TestMotionAPI_EventsAndSSEStream(t *testing.T) {
	st := store.NewStore()
	created, err := st.Add(store.StreamConfig{
		Name:     "Test Cam",
		URL:      "http://test/mjpeg",
		Protocol: store.ProtocolMJPEG,
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("failed to add stream: %v", err)
	}

	server := NewServer(st)
	ts := httptest.NewServer(server)
	defer ts.Close()

	tok := testAdminToken(t, server)

	// Connect SSE client
	sseURL := fmt.Sprintf("%s/api/v1/motion/events/stream?stream_id=%s", ts.URL, created.ID)
	req, err := http.NewRequest(http.MethodGet, sseURL, nil)
	if err != nil {
		t.Fatalf("failed to create SSE request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE connect failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for SSE, got %d", resp.StatusCode)
	}

	reader := bufio.NewReader(resp.Body)

	// Broadcast an event via notifier
	go func() {
		time.Sleep(50 * time.Millisecond)
		server.motion.Notifier().Broadcast(motion.MotionNotification{
			EventID:   "ev-test-1",
			StreamID:  created.ID,
			State:     "started",
			Score:     0.77,
			Timestamp: time.Now().UTC(),
		})
	}()

	foundMotion := false
	for i := 0; i < 5; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		if strings.Contains(line, "event: motion") {
			foundMotion = true
			break
		}
	}

	if !foundMotion {
		t.Errorf("did not receive motion SSE event in stream")
	}

	// Check historical events endpoint
	eventsURL := fmt.Sprintf("%s/api/v1/motion/events?stream_id=%s", ts.URL, created.ID)
	evReq, _ := http.NewRequest(http.MethodGet, eventsURL, nil)
	evReq.Header.Set("Authorization", "Bearer "+tok)
	evResp, err := http.DefaultClient.Do(evReq)
	if err != nil {
		t.Fatalf("failed to GET motion events: %v", err)
	}
	defer evResp.Body.Close()
	if evResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", evResp.StatusCode)
	}
}

func TestMotionAPI_SSEStream_TagFiltering(t *testing.T) {
	st := store.NewStore()
	cam1, _ := st.Add(store.StreamConfig{
		Name:     "Exterior Gate",
		URL:      "http://test/gate",
		Protocol: store.ProtocolMJPEG,
		Enabled:  true,
		Tags:     []string{"exterior", "gate"},
	})
	cam2, _ := st.Add(store.StreamConfig{
		Name:     "Indoor Hall",
		URL:      "http://test/hall",
		Protocol: store.ProtocolMJPEG,
		Enabled:  true,
		Tags:     []string{"indoor"},
	})

	server := NewServer(st)
	ts := httptest.NewServer(server)
	defer ts.Close()

	tok := testAdminToken(t, server)

	// Subscribe to SSE with tag filter "exterior"
	sseURL := fmt.Sprintf("%s/api/v1/motion/events/stream?tag=exterior", ts.URL)
	req, _ := http.NewRequest(http.MethodGet, sseURL, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("failed to connect to SSE: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for SSE, got %d", resp.StatusCode)
	}

	reader := bufio.NewReader(resp.Body)

	// Broadcast an indoor event (should be filtered out)
	server.motion.Notifier().Broadcast(motion.MotionNotification{
		EventID:   "ev-indoor",
		StreamID:  cam2.ID,
		State:     "started",
		Score:     0.5,
		Timestamp: time.Now().UTC(),
	})

	// Broadcast an exterior event (should be received)
	go func() {
		time.Sleep(50 * time.Millisecond)
		server.motion.Notifier().Broadcast(motion.MotionNotification{
			EventID:   "ev-exterior",
			StreamID:  cam1.ID,
			State:     "started",
			Score:     0.8,
			Timestamp: time.Now().UTC(),
		})
	}()

	receivedExpected := false
	for i := 0; i < 10; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		if strings.Contains(line, "ev-indoor") {
			t.Fatalf("received filtered indoor event in exterior stream: %s", line)
		}
		if strings.Contains(line, "ev-exterior") {
			receivedExpected = true
			break
		}
	}

	if !receivedExpected {
		t.Errorf("did not receive expected exterior motion event")
	}
}
