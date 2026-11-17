package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cerberus/internal/onvif"
	"cerberus/internal/record/catalog"
	"cerberus/internal/restream"
	"cerberus/internal/stream/store"
)

// testAdminToken obtains a signed token from the server by calling the login endpoint.
func testAdminToken(t *testing.T, server *Server) string {
	t.Helper()
	body := `{"username":"admin","password":"cerberus123"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("login failed: status %d body %s", w.Code, w.Body.String())
	}
	var resp map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse login response: %v", err)
	}
	tok := resp["token"]
	if tok == "" {
		t.Fatal("login response contained no token")
	}
	return tok
}

// authReq creates an httptest.Request pre-loaded with a Bearer token.
func authReq(method, target string, body *bytes.Buffer, token string) *http.Request {
	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, target, body)
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestAuthFlow(t *testing.T) {
	server := NewServer(nil)

	// -- Good credentials -------------------------------------------------
	loginBody := `{"username":"admin","password":"cerberus123"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(loginBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on valid login, got %d: %s", w.Code, w.Body.String())
	}
	var tokenResp map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &tokenResp); err != nil {
		t.Fatalf("failed to parse login response: %v", err)
	}
	token := tokenResp["token"]
	if token == "" {
		t.Fatal("expected non-empty token in login response")
	}

	// -- Bad credentials --------------------------------------------------
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login",
		bytes.NewBufferString(`{"username":"admin","password":"wrong"}`))
	badReq.Header.Set("Content-Type", "application/json")
	wBad := httptest.NewRecorder()
	server.ServeHTTP(wBad, badReq)
	if wBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad credentials, got %d", wBad.Code)
	}

	// -- /me with valid token ---------------------------------------------
	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+token)
	wMe := httptest.NewRecorder()
	server.ServeHTTP(wMe, meReq)
	if wMe.Code != http.StatusOK {
		t.Fatalf("expected 200 on /me with valid token, got %d", wMe.Code)
	}
	var me map[string]interface{}
	_ = json.Unmarshal(wMe.Body.Bytes(), &me)
	if me["username"] != "admin" {
		t.Errorf("expected username admin, got %v", me["username"])
	}
	if me["role"] != "admin" {
		t.Errorf("expected role admin, got %v", me["role"])
	}

	// -- Protected route without token must get 401 -----------------------
	unauth := httptest.NewRequest(http.MethodGet, "/api/v1/streams", nil)
	wUnauth := httptest.NewRecorder()
	server.ServeHTTP(wUnauth, unauth)
	if wUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated request to /api/v1/streams, got %d", wUnauth.Code)
	}
}

func TestAPIRoutes(t *testing.T) {
	st := store.NewStore()
	server := NewServer(st)
	tok := testAdminToken(t, server)

	// 1. Create Stream via POST /api/v1/streams
	createBody := `{
		"name": "Entrance Camera",
		"url": "rtsp://192.168.1.50/stream1",
		"protocol": "RTSP",
		"enabled": true,
		"tags": ["entrance", "outdoor"],
		"credentials": {
			"type": "basic",
			"username": "admin",
			"password": "secretpassword"
		}
	}`

	req := authReq(http.MethodPost, "/api/v1/streams", bytes.NewBufferString(createBody), tok)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected status 201 Created, got %d", w.Code)
	}

	var created store.StreamConfig
	err := json.Unmarshal(w.Body.Bytes(), &created)
	if err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}

	if created.ID == "" {
		t.Error("expected ID to be assigned")
	}
	if created.Credentials.Password != "******" {
		t.Errorf("expected redacted password, got '%s'", created.Credentials.Password)
	}

	// 2. List Streams via GET /api/v1/streams
	reqList := authReq(http.MethodGet, "/api/v1/streams", nil, tok)
	wList := httptest.NewRecorder()
	server.ServeHTTP(wList, reqList)

	if wList.Code != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", wList.Code)
	}

	var list []store.StreamConfig
	_ = json.Unmarshal(wList.Body.Bytes(), &list)
	if len(list) != 1 {
		t.Fatalf("expected 1 stream in list, got %d", len(list))
	}

	// 3. Toggle Stream via POST /api/v1/streams/{id}/toggle
	reqToggle := authReq(http.MethodPost, "/api/v1/streams/"+created.ID+"/toggle", nil, tok)
	wToggle := httptest.NewRecorder()
	server.ServeHTTP(wToggle, reqToggle)

	if wToggle.Code != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", wToggle.Code)
	}

	var toggled store.StreamConfig
	_ = json.Unmarshal(wToggle.Body.Bytes(), &toggled)
	if toggled.Enabled != false {
		t.Error("expected stream to be disabled after toggle")
	}

	// 4. Delete Stream with Purge via DELETE /api/v1/streams/{id}?purge_storage=true
	reqDelete := authReq(http.MethodDelete, "/api/v1/streams/"+created.ID+"?purge_storage=true", nil, tok)
	wDelete := httptest.NewRecorder()
	server.ServeHTTP(wDelete, reqDelete)

	if wDelete.Code != http.StatusNoContent {
		t.Fatalf("expected status 204 No Content, got %d", wDelete.Code)
	}

	if !st.IsPurged(created.ID) {
		t.Error("expected storage purge flag to be set in store")
	}
}

func TestAPIImportExport(t *testing.T) {
	st := store.NewStore()
	server := NewServer(st)
	tok := testAdminToken(t, server)

	// Test Import JSON (admin-only route)
	jsonPayload := `[{"name": "Lobby", "url": "rtsp://10.0.0.1/live"}]`
	reqImp := authReq(http.MethodPost, "/api/v1/streams/import", bytes.NewBufferString(jsonPayload), tok)
	wImp := httptest.NewRecorder()
	server.ServeHTTP(wImp, reqImp)

	if wImp.Code != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", wImp.Code)
	}

	// Add stream with sensitive credentials
	_, _ = st.Add(store.StreamConfig{
		Name: "Secure Cam",
		URL:  "rtsp://10.0.0.2/live",
		Credentials: store.Credentials{
			Type:     store.CredBasic,
			Username: "admin",
			Password: "SuperSecretPassword123",
		},
	})

	// Test Export JSON with include_credentials=true - must be sanitized
	reqExpSec := authReq(http.MethodGet, "/api/v1/streams/export?include_credentials=true", nil, tok)
	wExpSec := httptest.NewRecorder()
	server.ServeHTTP(wExpSec, reqExpSec)
	if wExpSec.Code != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", wExpSec.Code)
	}
	if strings.Contains(wExpSec.Body.String(), "SuperSecretPassword123") {
		t.Error("CRITICAL: exported JSON contained plaintext password")
	}

	// Test Export CSV
	reqExp := authReq(http.MethodGet, "/api/v1/streams/export?format=csv", nil, tok)
	wExp := httptest.NewRecorder()
	server.ServeHTTP(wExp, reqExp)

	if wExp.Code != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", wExp.Code)
	}
	if wExp.Header().Get("Content-Type") != "text/csv" {
		t.Errorf("expected Content-Type text/csv, got %s", wExp.Header().Get("Content-Type"))
	}
	if strings.Contains(wExp.Body.String(), "SuperSecretPassword123") {
		t.Error("CRITICAL: exported CSV contained plaintext password")
	}
}

func TestONVIFDiscover(t *testing.T) {
	server := NewServer(nil)
	tok := testAdminToken(t, server)

	req := authReq(http.MethodGet, "/api/v1/onvif/discover", nil, tok)
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200 OK, got %d", w.Code)
	}

	var devices []onvif.DiscoveredDevice
	err := json.Unmarshal(w.Body.Bytes(), &devices)
	if err != nil {
		t.Fatalf("failed to parse discovered devices JSON: %v", err)
	}

	if len(devices) > 0 {
		for _, d := range devices {
			if d.ID == "urn:uuid:9f34-45a1-89b2-onvif-cam-1" {
				t.Errorf("CRITICAL: discovered fake fallback camera %s", d.ID)
			}
		}
	}
}

func TestAPIRestreams(t *testing.T) {
	server := NewServer(nil)
	tok := testAdminToken(t, server)

	// Register restream in hub
	_ = server.RestreamHub().RegisterRestream(restream.RestreamConfig{
		ID:       "rs-1",
		StreamID: "stream-rs-1",
		Enabled:  true,
		Slug:     "/live/cam1",
		Port:     8554,
	})

	_, _ = server.RestreamHub().SubscribeClient("stream-rs-1", "peer-10", "192.168.1.100", "")

	// 1. GET /api/v1/restreams
	reqList := authReq(http.MethodGet, "/api/v1/restreams", nil, tok)
	wList := httptest.NewRecorder()
	server.ServeHTTP(wList, reqList)

	if wList.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", wList.Code)
	}

	var restreams []restream.RestreamStatus
	_ = json.Unmarshal(wList.Body.Bytes(), &restreams)
	if len(restreams) != 1 {
		t.Fatalf("expected 1 restream in list, got %d", len(restreams))
	}
	if len(restreams[0].ActiveClients) != 1 {
		t.Errorf("expected 1 active client, got %d", len(restreams[0].ActiveClients))
	}

	// 2. POST /api/v1/restreams/validate-conflict (Conflict case: same port and same slug)
	conflictBody := `{"slug": "/live/cam1", "port": 8554, "stream_id": "other-stream"}`
	reqConf := authReq(http.MethodPost, "/api/v1/restreams/validate-conflict", bytes.NewBufferString(conflictBody), tok)
	wConf := httptest.NewRecorder()
	server.ServeHTTP(wConf, reqConf)

	if wConf.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict, got %d", wConf.Code)
	}

	// 3. DELETE /api/v1/restreams/stream-rs-1/clients/peer-10 (Admin kick)
	reqKick := authReq(http.MethodDelete, "/api/v1/restreams/stream-rs-1/clients/peer-10", nil, tok)
	wKick := httptest.NewRecorder()
	server.ServeHTTP(wKick, reqKick)

	if wKick.Code != http.StatusNoContent {
		t.Fatalf("expected 204 No Content, got %d", wKick.Code)
	}
}

func TestStorage_StatsAndPurge(t *testing.T) {
	tempDir := t.TempDir()
	st := store.NewStore()
	server := NewServer(st)
	defer server.Close()
	server.outputDir = tempDir
	server.catalog = catalog.NewCatalogIndexer(tempDir, "/api/v1/clips/")

	tok := testAdminToken(t, server)

	// 1. Check storage stats
	reqStats := authReq(http.MethodGet, "/api/v1/storage/stats", nil, tok)
	wStats := httptest.NewRecorder()
	server.ServeHTTP(wStats, reqStats)

	if wStats.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for storage stats, got %d", wStats.Code)
	}

	var stats map[string]interface{}
	if err := json.Unmarshal(wStats.Body.Bytes(), &stats); err != nil {
		t.Fatalf("failed to decode storage stats: %v", err)
	}
	if stats["retention_active"] != true {
		t.Errorf("expected retention_active true, got %v", stats["retention_active"])
	}

	// 2. Create 2 clips: one unprotected, one protected
	clip1Path := filepath.Join(tempDir, "cam1_20260919_010000_manual.mp4")
	_ = os.WriteFile(clip1Path, []byte("clip1 dummy content"), 0o644)
	_, err := server.catalog.RegisterClip(clip1Path)
	if err != nil {
		t.Fatalf("failed to register clip 1: %v", err)
	}

	clip2Path := filepath.Join(tempDir, "cam1_20260919_020000_manual.mp4")
	_ = os.WriteFile(clip2Path, []byte("clip2 protected content"), 0o644)
	c2, err := server.catalog.RegisterClip(clip2Path)
	if err != nil {
		t.Fatalf("failed to register clip 2: %v", err)
	}

	isTrue := true
	_, err = server.catalog.UpdateClip(c2.ID, catalog.ClipUpdate{Protected: &isTrue})
	if err != nil {
		t.Fatalf("failed to protect clip 2: %v", err)
	}

	// 3. Call storage purge
	reqPurge := authReq(http.MethodPost, "/api/v1/storage/purge", nil, tok)
	wPurge := httptest.NewRecorder()
	server.ServeHTTP(wPurge, reqPurge)

	if wPurge.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for purge, got %d: %s", wPurge.Code, wPurge.Body.String())
	}

	var purgeResult map[string]interface{}
	if err := json.Unmarshal(wPurge.Body.Bytes(), &purgeResult); err != nil {
		t.Fatalf("failed to decode purge response: %v", err)
	}
	if int(purgeResult["deleted_clips"].(float64)) != 1 {
		t.Errorf("expected 1 deleted clip, got %v", purgeResult["deleted_clips"])
	}

	// 4. Verify c1 file is gone, c2 file remains
	if _, err := os.Stat(clip1Path); !os.IsNotExist(err) {
		t.Errorf("expected clip 1 file to be deleted from disk")
	}
	if _, err := os.Stat(clip2Path); err != nil {
		t.Errorf("expected clip 2 file to remain on disk: %v", err)
	}

	// 5. Verify catalog only contains c2
	clips, _ := server.catalog.ListClips(catalog.FilterParams{})
	if len(clips) != 1 || clips[0].ID != c2.ID {
		t.Errorf("expected only clip 2 in catalog, got %+v", clips)
	}
}

func TestSnapshot_CatalogRegistration(t *testing.T) {
	tempDir := t.TempDir()
	st := store.NewStore()
	_, _ = st.Add(store.StreamConfig{
		ID:       "cam-snap",
		Name:     "Snapshot Cam",
		URL:      "rtsp://127.0.0.1:8554/cam",
		Protocol: "RTSP",
		Enabled:  true,
	})

	server := NewServer(st)
	defer server.Close()
	server.outputDir = tempDir
	server.catalog = catalog.NewCatalogIndexer(tempDir, "/api/v1/clips/")

	tok := testAdminToken(t, server)

	// POST snapshot
	req := authReq(http.MethodPost, "/api/v1/streams/cam-snap/snapshot", nil, tok)
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for snapshot, got %d: %s", w.Code, w.Body.String())
	}

	var snapResp struct {
		ID          string `json:"id"`
		StreamID    string `json:"stream_id"`
		DownloadURL string `json:"download_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &snapResp); err != nil {
		t.Fatalf("failed to parse snapshot response: %v", err)
	}

	// Verify catalog index has the snapshot registered under TypeSnapshot
	snapType := catalog.TypeSnapshot
	clips, err := server.catalog.ListClips(catalog.FilterParams{Type: snapType})
	if err != nil {
		t.Fatalf("failed to list snapshot clips: %v", err)
	}
	if len(clips) == 0 {
		t.Fatalf("expected snapshot clip registered in catalog, found none")
	}
	if clips[0].StreamID != "cam-snap" {
		t.Errorf("expected stream_id 'cam-snap', got %q", clips[0].StreamID)
	}

	// Download the snapshot
	dlReq := authReq(http.MethodGet, snapResp.DownloadURL, nil, tok)
	dlW := httptest.NewRecorder()
	server.ServeHTTP(dlW, dlReq)

	if dlW.Code != http.StatusOK {
		t.Fatalf("expected 200 OK downloading snapshot, got %d", dlW.Code)
	}
	if len(dlW.Body.Bytes()) == 0 {
		t.Errorf("downloaded snapshot body is empty")
	}
}
