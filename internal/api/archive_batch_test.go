package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"cerberus/internal/stream/store"
)

// testMuxReq creates an httptest.Request with the Bearer token and calls srv.mux directly.
func testMuxReq(t *testing.T, srv *Server, method, target string, body *bytes.Buffer) *httptest.ResponseRecorder {
	t.Helper()
	tok := testAdminToken(t, srv)
	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, target, body)
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)
	return w
}

func TestArchiveBatchAndSnapshot(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "cerberus_batch_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	st := store.NewStore()
	srv := NewServer(st)

	// Create test files in temp directory and register them
	camDir := filepath.Join(tempDir, "cam_test")
	_ = os.MkdirAll(camDir, 0755)

	f1Path := filepath.Join(camDir, "cam_test_20260901_120000_clip1.mp4")
	f2Path := filepath.Join(camDir, "cam_test_20260901_121000_clip2.mp4")
	_ = os.WriteFile(f1Path, []byte("dummy video content for clip 1"), 0644)
	_ = os.WriteFile(f2Path, []byte("dummy video content for clip 2"), 0644)

	clip1, err := srv.catalog.RegisterClip(f1Path)
	if err != nil {
		t.Fatalf("failed to register clip 1: %v", err)
	}
	clip2, err := srv.catalog.RegisterClip(f2Path)
	if err != nil {
		t.Fatalf("failed to register clip 2: %v", err)
	}

	// Obtain a token once for the whole test.
	tok := testAdminToken(t, srv)

	// 1. Test batch protect
	protectPayload := map[string]interface{}{
		"clip_ids":  []string{clip1.ID},
		"protected": true,
	}
	pb, _ := json.Marshal(protectPayload)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/clips/batch/protect", bytes.NewReader(pb))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("batch protect failed with code %d: %s", w.Code, w.Body.String())
	}
	var protectResp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &protectResp)
	if protectResp["updated"].(float64) != 1 {
		t.Errorf("expected 1 updated clip, got %v", protectResp["updated"])
	}

	// Verify clip1 is protected
	c1, err := srv.catalog.GetClip(clip1.ID)
	if err != nil || !c1.Protected {
		t.Fatalf("expected clip1 to be protected, got %+v", c1)
	}

	// 2. Test single DELETE on protected clip returns 403 Forbidden
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/clips/"+clip1.ID, nil)
	delReq.Header.Set("Authorization", "Bearer "+tok)
	delW := httptest.NewRecorder()
	srv.mux.ServeHTTP(delW, delReq)
	if delW.Code != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden when deleting protected clip, got %d", delW.Code)
	}

	// 3. Test batch download (ZIP generation with manifest)
	dlPayload := map[string]interface{}{
		"clip_ids": []string{clip1.ID, clip2.ID},
	}
	db, _ := json.Marshal(dlPayload)
	dlReq := httptest.NewRequest(http.MethodPost, "/api/v1/clips/batch/download", bytes.NewReader(db))
	dlReq.Header.Set("Authorization", "Bearer "+tok)
	dlW := httptest.NewRecorder()
	srv.mux.ServeHTTP(dlW, dlReq)

	if dlW.Code != http.StatusOK {
		t.Fatalf("batch download failed with code %d: %s", dlW.Code, dlW.Body.String())
	}
	if ct := dlW.Header().Get("Content-Type"); ct != "application/zip" {
		t.Errorf("expected application/zip, got %s", ct)
	}

	// Inspect ZIP
	zipBytes := dlW.Body.Bytes()
	zipReader, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("failed to read generated zip archive: %v", err)
	}

	manifestFound := false
	fileCount := 0
	for _, f := range zipReader.File {
		fileCount++
		if f.Name == "manifest.json" {
			manifestFound = true
			rc, openErr := f.Open()
			if openErr != nil {
				t.Fatalf("failed to open manifest.json in zip: %v", openErr)
			}
			manifestData, _ := io.ReadAll(rc)
			rc.Close()

			var m struct {
				ClipCount int `json:"clip_count"`
				Clips     []struct {
					ID     string `json:"id"`
					SHA256 string `json:"sha256"`
				} `json:"clips"`
			}
			if err := json.Unmarshal(manifestData, &m); err != nil {
				t.Fatalf("failed to parse manifest.json: %v", err)
			}
			if m.ClipCount != 2 || len(m.Clips) != 2 {
				t.Errorf("expected 2 clips in manifest, got %d", m.ClipCount)
			}
			for _, clipItem := range m.Clips {
				if clipItem.SHA256 == "" {
					t.Errorf("expected non-empty SHA-256 in manifest for clip %s", clipItem.ID)
				}
			}
		}
	}

	if !manifestFound {
		t.Error("manifest.json not found in batch zip archive")
	}
	if fileCount != 3 { // 2 clips + manifest.json
		t.Errorf("expected 3 files in zip, found %d", fileCount)
	}

	// 4. Test batch delete
	batchDelPayload := map[string]interface{}{
		"clip_ids": []string{clip1.ID, clip2.ID},
	}
	bdb, _ := json.Marshal(batchDelPayload)
	bdelReq := httptest.NewRequest(http.MethodPost, "/api/v1/clips/batch/delete", bytes.NewReader(bdb))
	bdelReq.Header.Set("Authorization", "Bearer "+tok)
	bdelW := httptest.NewRecorder()
	srv.mux.ServeHTTP(bdelW, bdelReq)

	if bdelW.Code != http.StatusOK {
		t.Fatalf("batch delete failed with code %d: %s", bdelW.Code, bdelW.Body.String())
	}
	var bdelResp map[string]interface{}
	_ = json.Unmarshal(bdelW.Body.Bytes(), &bdelResp)

	// Clip1 is protected -> skipped. Clip2 is unprotected -> deleted.
	if bdelResp["deleted"].(float64) != 1 {
		t.Errorf("expected 1 deleted clip, got %v", bdelResp["deleted"])
	}
	if bdelResp["skipped_protected"].(float64) != 1 {
		t.Errorf("expected 1 skipped protected clip, got %v", bdelResp["skipped_protected"])
	}

	// Verify clip2 is gone from catalog
	if _, err := srv.catalog.GetClip(clip2.ID); err == nil {
		t.Error("expected clip2 to be deleted from catalog")
	}
	// Verify clip1 still exists
	if _, err := srv.catalog.GetClip(clip1.ID); err != nil {
		t.Error("expected protected clip1 to still exist in catalog")
	}

	// 5. Test clip snapshot endpoint
	snapPath := filepath.Join(camDir, "cam_test_20260901_122000_snap.jpg")
	_ = os.WriteFile(snapPath, []byte("fake jpeg content"), 0644)
	snapClip, err := srv.catalog.RegisterClip(snapPath)
	if err != nil {
		t.Fatalf("failed to register snapshot clip: %v", err)
	}

	snapReq := httptest.NewRequest(http.MethodGet, "/api/v1/clips/"+snapClip.ID+"/snapshot?format=jpeg&download=1", nil)
	snapReq.Header.Set("Authorization", "Bearer "+tok)
	snapW := httptest.NewRecorder()
	srv.mux.ServeHTTP(snapW, snapReq)

	if snapW.Code != http.StatusOK {
		t.Fatalf("snapshot request failed with code %d: %s", snapW.Code, snapW.Body.String())
	}
	if ct := snapW.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("expected Content-Type image/jpeg, got %s", ct)
	}
	if cd := snapW.Header().Get("Content-Disposition"); cd == "" {
		t.Errorf("expected Content-Disposition header when download=1")
	}
}
