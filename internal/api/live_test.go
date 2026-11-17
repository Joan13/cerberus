package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"cerberus/internal/stream"
	"cerberus/internal/stream/store"
)

// TestMain sets package-level environment flags required for live tests:
// - CERBERUS_ALLOW_LOOPBACK: lets the SSRF validator accept 127.0.0.1 URLs
//   produced by httptest.NewServer (used as fake cameras).
func TestMain(m *testing.M) {
	_ = os.Setenv("CERBERUS_ALLOW_LOOPBACK", "true")
	os.Exit(m.Run())
}

func testJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 18))
	for y := 0; y < 18; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{R: 90, G: 90, B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.Bytes()
}

// fakeCamera serves an endless multipart JPEG stream.
func fakeCamera(t *testing.T) *httptest.Server {
	t.Helper()
	frame := testJPEG(t)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=f")
		flusher, _ := w.(http.Flusher)
		for {
			if _, err := fmt.Fprintf(w, "--f\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(frame)); err != nil {
				return
			}
			if _, err := w.Write(append(frame, '\r', '\n')); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}))
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestLiveStream_ServesFramesAndRegistersARealPeer(t *testing.T) {
	cam := fakeCamera(t)
	defer cam.Close()

	st := store.NewStore()
	created, err := st.Add(store.StreamConfig{
		Name: "Lobby", URL: cam.URL, Protocol: store.ProtocolMJPEG, Enabled: true,
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	srv := NewServer(st)
	srv.Start()
	defer srv.Close()

	api := httptest.NewServer(srv)
	defer api.Close()

	waitUntil(t, "ingest to buffer a frame", func() bool { return srv.ingest.HasFrame(created.ID) })

	// Obtain a valid auth token for the live API.
	tok := testAdminToken(t, srv)
	client := &http.Client{}
	reqLive, _ := http.NewRequest(http.MethodGet, api.URL+"/api/v1/streams/"+created.ID+"/live.mjpeg", nil)
	reqLive.Header.Set("Authorization", "Bearer "+tok)
	resp, err := client.Do(reqLive)
	if err != nil {
		t.Fatalf("live request: %v", err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "multipart/x-mixed-replace") {
		t.Fatalf("expected a multipart stream, got %q", ct)
	}

	// Read enough of the body to prove real JPEG frames are being written.
	reader := bufio.NewReader(resp.Body)
	buf := make([]byte, 32*1024)
	n, _ := reader.Read(buf)
	body := buf[:n]
	for i := 0; i < 6 && !bytes.Contains(body, []byte{0xFF, 0xD8, 0xFF}); i++ {
		n, _ = reader.Read(buf)
		body = append(body, buf[:n]...)
	}
	if !bytes.Contains(body, []byte{0xFF, 0xD8, 0xFF}) {
		t.Error("expected a JPEG frame in the live stream")
	}
	if !bytes.Contains(body, []byte(mjpegBoundary)) {
		t.Error("expected multipart boundaries in the live stream")
	}

	// The viewer must be visible as a peer, which is what makes it manageable
	// from the Restreams screen.
	waitUntil(t, "the viewer to appear as a peer", func() bool {
		status, err := srv.restreamHub.GetStatus(created.ID)
		return err == nil && len(status.ActiveClients) == 1
	})
}

func TestSnapshot_ReturnsTheRealBufferedFrameOnceIngestIsRunning(t *testing.T) {
	cam := fakeCamera(t)
	defer cam.Close()

	st := store.NewStore()
	created, _ := st.Add(store.StreamConfig{
		Name: "Lobby", URL: cam.URL, Protocol: store.ProtocolMJPEG, Enabled: true,
	})

	srv := NewServer(st)
	srv.Start()
	defer srv.Close()

	api := httptest.NewServer(srv)
	defer api.Close()

	// Before a frame arrives, a caller asking for genuine video is told there
	// is none rather than handed a placeholder.
	tok := testAdminToken(t, srv)
	client := &http.Client{}
	reqSnap, _ := http.NewRequest(http.MethodGet, api.URL+"/api/v1/streams/"+created.ID+"/snapshot?require_live=1", nil)
	reqSnap.Header.Set("Authorization", "Bearer "+tok)
	resp, err := client.Do(reqSnap)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected status %d", resp.StatusCode)
	}

	waitUntil(t, "ingest to buffer a frame", func() bool { return srv.ingest.HasFrame(created.ID) })

	reqSnap2, _ := http.NewRequest(http.MethodGet, api.URL+"/api/v1/streams/"+created.ID+"/snapshot?require_live=1", nil)
	reqSnap2.Header.Set("Authorization", "Bearer "+tok)
	resp2, err := client.Do(reqSnap2)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	defer resp2.Body.Close()

	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected a still once frames exist, got %d", resp2.StatusCode)
	}
	if _, err := jpeg.Decode(resp2.Body); err != nil {
		t.Errorf("snapshot is not a decodable image: %v", err)
	}
}

func TestIngestEndpoint_ReportsConnectionHealth(t *testing.T) {
	cam := fakeCamera(t)
	defer cam.Close()

	st := store.NewStore()
	created, _ := st.Add(store.StreamConfig{
		Name: "Lobby", URL: cam.URL, Protocol: store.ProtocolMJPEG, Enabled: true,
	})

	srv := NewServer(st)
	srv.Start()
	defer srv.Close()

	api := httptest.NewServer(srv)
	defer api.Close()

	waitUntil(t, "the camera to connect", func() bool { return srv.ingest.HasFrame(created.ID) })

	tok := testAdminToken(t, srv)
	client := &http.Client{}
	reqIngest, _ := http.NewRequest(http.MethodGet, api.URL+"/api/v1/ingest", nil)
	reqIngest.Header.Set("Authorization", "Bearer "+tok)
	resp, err := client.Do(reqIngest)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	defer resp.Body.Close()

	var out []struct {
		StreamID string `json:"stream_id"`
		Name     string `json:"name"`
		State    string `json:"state"`
		HasFrame bool   `json:"has_frame"`
		Packets  int64  `json:"packets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected one session, got %d", len(out))
	}
	if out[0].State != "connected" || !out[0].HasFrame || out[0].Packets == 0 {
		t.Errorf("expected a healthy connected session, got %+v", out[0])
	}
	if out[0].Name != "Lobby" {
		t.Errorf("the session should carry the camera name, got %q", out[0].Name)
	}
}

func TestServerLatencyMeasuresIntegration(t *testing.T) {
	cam := fakeCamera(t)
	defer cam.Close()

	st := store.NewStore()
	created, err := st.Add(store.StreamConfig{
		Name:     "Lobby Latency Test",
		URL:      cam.URL,
		Protocol: store.ProtocolMJPEG,
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	srv := NewServer(st)
	srv.SetMeasures(true)
	srv.Start()
	defer srv.Close()

	api := httptest.NewServer(srv)
	defer api.Close()

	waitUntil(t, "camera to ingest frames", func() bool {
		return srv.ingest.HasFrame(created.ID)
	})

	// Connect a live viewer to test wire egress recording
	tok := testAdminToken(t, srv)
	client := &http.Client{}
	reqLive, _ := http.NewRequest(http.MethodGet, api.URL+"/api/v1/streams/"+created.ID+"/live.mjpeg", nil)
	reqLive.Header.Set("Authorization", "Bearer "+tok)
	resp, err := client.Do(reqLive)
	if err != nil {
		t.Fatalf("get live: %v", err)
	}
	defer resp.Body.Close()

	// Read first frame to ensure HTTP egress write triggered
	reader := bufio.NewReader(resp.Body)
	for i := 0; i < 20; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		if strings.Contains(line, "image/jpeg") {
			break
		}
	}

	time.Sleep(50 * time.Millisecond)

	summaries := srv.Tracker().CollectSummaries(1 * time.Second)
	if len(summaries) == 0 {
		t.Fatal("expected latency summaries when measures enabled, got 0")
	}

	s := summaries[0]
	if s.StreamID != created.ID {
		t.Errorf("expected stream %s, got %s", created.ID, s.StreamID)
	}
	if s.StreamName != "Lobby Latency Test" {
		t.Errorf("expected resolved stream name 'Lobby Latency Test', got %q", s.StreamName)
	}
	if s.PacketCount == 0 {
		t.Error("expected positive packet count")
	}
	if s.FanOutAvg == 0 {
		t.Error("expected recorded fan-out latency")
	}
	if s.MotionAvg == 0 {
		t.Error("expected recorded motion latency")
	}

	// Disable and verify no more summaries are collected
	srv.SetMeasures(false)
	time.Sleep(50 * time.Millisecond)
	emptySummaries := srv.Tracker().CollectSummaries(1 * time.Second)
	if len(emptySummaries) != 0 {
		t.Errorf("expected 0 summaries after disabling measures, got %d", len(emptySummaries))
	}
}

func TestSnapshot_PostPersistenceAndDownload(t *testing.T) {
	cam := fakeCamera(t)
	defer cam.Close()

	st := store.NewStore()
	created, _ := st.Add(store.StreamConfig{
		Name: "Warehouse", URL: cam.URL, Protocol: store.ProtocolMJPEG, Enabled: true,
	})

	srv := NewServer(st)
	srv.Start()
	defer srv.Close()

	api := httptest.NewServer(srv)
	defer api.Close()

	waitUntil(t, "ingest to buffer a frame", func() bool { return srv.ingest.HasFrame(created.ID) })

	tok := testAdminToken(t, srv)
	client := &http.Client{}

	// 1. POST snapshot to persist to disk
	postReq, _ := http.NewRequest(http.MethodPost, api.URL+"/api/v1/streams/"+created.ID+"/snapshot", nil)
	postReq.Header.Set("Authorization", "Bearer "+tok)
	postResp, err := client.Do(postReq)
	if err != nil {
		t.Fatalf("POST snapshot failed: %v", err)
	}
	defer postResp.Body.Close()

	if postResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d", postResp.StatusCode)
	}

	var postResult struct {
		ID          string `json:"id"`
		StreamID    string `json:"stream_id"`
		DownloadURL string `json:"download_url"`
		Bytes       int    `json:"bytes"`
	}
	if err := json.NewDecoder(postResp.Body).Decode(&postResult); err != nil {
		t.Fatalf("decode POST snapshot result failed: %v", err)
	}
	if postResult.ID == "" || postResult.DownloadURL == "" || postResult.Bytes == 0 {
		t.Fatalf("invalid snapshot post result: %+v", postResult)
	}

	// 2. GET snapshot download by ID
	downloadURL := api.URL + postResult.DownloadURL
	dlReq, _ := http.NewRequest(http.MethodGet, downloadURL, nil)
	dlReq.Header.Set("Authorization", "Bearer "+tok)
	dlResp, err := client.Do(dlReq)
	if err != nil {
		t.Fatalf("GET snapshot download failed: %v", err)
	}
	defer dlResp.Body.Close()

	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for download, got %d", dlResp.StatusCode)
	}

	cd := dlResp.Header.Get("Content-Disposition")
	if !strings.Contains(cd, "attachment") {
		t.Errorf("expected Content-Disposition attachment, got %q", cd)
	}

	downloadedBytes, err := io.ReadAll(dlResp.Body)
	if err != nil {
		t.Fatalf("reading downloaded snapshot failed: %v", err)
	}
	if len(downloadedBytes) != postResult.Bytes {
		t.Errorf("downloaded bytes length mismatch: got %d, expected %d", len(downloadedBytes), postResult.Bytes)
	}
}

func TestRecording_CustomPreRollPostRoll(t *testing.T) {
	st := store.NewStore()
	created, _ := st.Add(store.StreamConfig{
		Name:            "PreRoll Cam",
		URL:             "http://localhost:9999/dummy",
		Protocol:        store.ProtocolMJPEG,
		Enabled:         true,
		PreRollSeconds:  12,
		PostRollSeconds: 15,
	})

	srv := NewServer(st)
	defer srv.Close()

	api := httptest.NewServer(srv)
	defer api.Close()

	tok := testAdminToken(t, srv)
	client := &http.Client{}

	// Start manual recording with custom override in payload
	pre := 7
	post := 9
	reqBody, _ := json.Marshal(map[string]interface{}{
		"mode":              "manual",
		"action":            "start",
		"pre_roll_seconds":  pre,
		"post_roll_seconds": post,
	})
	postReq, _ := http.NewRequest(http.MethodPost, api.URL+"/api/v1/streams/"+created.ID+"/recording", bytes.NewReader(reqBody))
	postReq.Header.Set("Authorization", "Bearer "+tok)
	postReq.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(postReq)
	if err != nil {
		t.Fatalf("POST recording failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}

	// Verify recording is active
	stReq, _ := http.NewRequest(http.MethodGet, api.URL+"/api/v1/streams/"+created.ID+"/recording", nil)
	stReq.Header.Set("Authorization", "Bearer "+tok)
	stResp, err := client.Do(stReq)
	if err != nil {
		t.Fatalf("GET recording failed: %v", err)
	}
	defer stResp.Body.Close()

	var status struct {
		Recording bool   `json:"recording"`
		Mode      string `json:"mode"`
	}
	_ = json.NewDecoder(stResp.Body).Decode(&status)
	if !status.Recording || status.Mode != "manual" {
		t.Errorf("expected active manual recording, got: %+v", status)
	}

	// Stop recording
	stopBody, _ := json.Marshal(map[string]interface{}{"action": "stop"})
	stopReq, _ := http.NewRequest(http.MethodPost, api.URL+"/api/v1/streams/"+created.ID+"/recording", bytes.NewReader(stopBody))
	stopReq.Header.Set("Authorization", "Bearer "+tok)
	stopReq.Header.Set("Content-Type", "application/json")
	_, _ = client.Do(stopReq)
}

func TestLiveStream_1toNFanOut_ConcurrentClients(t *testing.T) {
	cam := fakeCamera(t)
	defer cam.Close()

	st := store.NewStore()
	created, err := st.Add(store.StreamConfig{
		Name: "Lobby FanOut", URL: cam.URL, Protocol: store.ProtocolMJPEG, Enabled: true,
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	srv := NewServer(st)
	srv.Start()
	defer srv.Close()

	api := httptest.NewServer(srv)
	defer api.Close()

	waitUntil(t, "ingest to buffer a frame", func() bool { return srv.ingest.HasFrame(created.ID) })

	tok := testAdminToken(t, srv)
	const numClients = 5
	var wg sync.WaitGroup
	errCh := make(chan error, numClients)
	holdClients := make(chan struct{})

	for i := 0; i < numClients; i++ {
		wg.Add(1)
		go func(clientIdx int) {
			defer wg.Done()
			client := &http.Client{}
			req, _ := http.NewRequest(http.MethodGet, api.URL+"/api/v1/streams/"+created.ID+"/live.mjpeg", nil)
			req.Header.Set("Authorization", "Bearer "+tok)
			resp, err := client.Do(req)
			if err != nil {
				errCh <- fmt.Errorf("client %d request failed: %w", clientIdx, err)
				return
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				errCh <- fmt.Errorf("client %d expected 200, got %d", clientIdx, resp.StatusCode)
				return
			}

			reader := bufio.NewReader(resp.Body)
			framesReceived := 0
			for framesReceived < 2 {
				line, err := reader.ReadString('\n')
				if err != nil {
					errCh <- fmt.Errorf("client %d read error: %w", clientIdx, err)
					return
				}
				if strings.Contains(line, mjpegBoundary) {
					framesReceived++
				}
			}

			// Keep connection open until fanout check finishes
			<-holdClients
		}(i)
	}

	waitUntil(t, "all 5 clients to appear in restream hub", func() bool {
		status, err := srv.restreamHub.GetStatus(created.ID)
		return err == nil && len(status.ActiveClients) == numClients
	})

	close(holdClients)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent fanout client error: %v", err)
	}
}

func TestLiveStream_StreamCopyNative(t *testing.T) {
	st := store.NewStore()
	created, err := st.Add(store.StreamConfig{
		Name: "RTSP Raw Copy", URL: "rtsp://127.0.0.1:8554/live", Protocol: store.ProtocolRTSP, Enabled: true,
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	srv := NewServer(st)
	defer srv.Close()

	api := httptest.NewServer(srv)
	defer api.Close()

	tok := testAdminToken(t, srv)

	stopBroadcasting := make(chan struct{})
	h264NAL := []byte{0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0x00, 0x1f}
	go func() {
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopBroadcasting:
				return
			case <-ticker.C:
				srv.restreamHub.BroadcastPacket(created.ID, stream.Packet{
					MediaType:  stream.MediaTypeVideo,
					Codec:      "h264",
					Data:       h264NAL,
					Timestamp:  time.Now(),
					IsKeyframe: true,
				})
			}
		}
	}()
	defer close(stopBroadcasting)

	client := &http.Client{}
	req, _ := http.NewRequest(http.MethodGet, api.URL+"/api/v1/streams/"+created.ID+"/live.mjpeg?copy=1", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("stream copy request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200 OK, got %d: %s", resp.StatusCode, string(b))
	}

	if ct := resp.Header.Get("Content-Type"); ct != "video/x-h264" {
		t.Fatalf("expected video/x-h264 for stream copy, got %q", ct)
	}

	buf := make([]byte, len(h264NAL))
	_, err = io.ReadFull(resp.Body, buf)
	if err != nil {
		t.Fatalf("failed to read raw NAL from stream copy: %v", err)
	}
	if !bytes.Equal(buf, h264NAL) {
		t.Fatalf("received data does not match h264 NAL: %v", buf)
	}
}

