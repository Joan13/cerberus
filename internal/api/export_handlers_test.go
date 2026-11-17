package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"cerberus/internal/record/export"
	"cerberus/internal/stream/store"
)

func TestExportHandlers(t *testing.T) {
	st := store.NewStore()
	srv := NewServer(st)
	tok := testAdminToken(t, srv)

	now := time.Now().UTC()
	reqBody := export.ExportRequest{
		StreamID:  "cam-export-test",
		StartTime: now.Add(-60 * time.Second),
		EndTime:   now,
		Format:    export.FormatMP4,
		Mode:      export.ModeCopy,
	}

	bodyBytes, _ := json.Marshal(reqBody)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/export", bytes.NewReader(bodyBytes))
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()

	srv.mux.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected status 202 Accepted, got %d: %s", w.Code, w.Body.String())
	}

	var job export.ExportJob
	if err := json.NewDecoder(w.Body).Decode(&job); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if job.ID == "" {
		t.Fatal("expected non-empty job ID")
	}

	// Test GET job status
	reqStatus := httptest.NewRequest(http.MethodGet, "/api/v1/export/"+job.ID, nil)
	reqStatus.Header.Set("Authorization", "Bearer "+tok)
	wStatus := httptest.NewRecorder()
	srv.mux.ServeHTTP(wStatus, reqStatus)

	if wStatus.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", wStatus.Code)
	}

	// Test GET list
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/export?stream_id=cam-export-test", nil)
	reqList.Header.Set("Authorization", "Bearer "+tok)
	wList := httptest.NewRecorder()
	srv.mux.ServeHTTP(wList, reqList)

	if wList.Code != http.StatusOK {
		t.Fatalf("expected status 200 on list, got %d", wList.Code)
	}

	var list []export.ExportJob
	if err := json.NewDecoder(wList.Body).Decode(&list); err != nil {
		t.Fatalf("failed to decode list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 job in list, got %d", len(list))
	}
}
