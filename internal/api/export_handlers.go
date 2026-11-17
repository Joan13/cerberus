package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"cerberus/internal/record/export"
)

func (s *Server) handleExportCollection(w http.ResponseWriter, r *http.Request) {
	if s.exporter == nil {
		http.Error(w, "export service not initialized", http.StatusInternalServerError)
		return
	}

	switch r.Method {
	case http.MethodPost:
		var req export.ExportRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
			return
		}

		job, err := s.exporter.CreateJob(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		writeJSON(w, http.StatusAccepted, job)

	case http.MethodGet:
		streamID := r.URL.Query().Get("stream_id")
		jobs := s.exporter.ListJobs(streamID)
		writeJSON(w, http.StatusOK, jobs)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleExportItem(w http.ResponseWriter, r *http.Request) {
	if s.exporter == nil {
		http.Error(w, "export service not initialized", http.StatusInternalServerError)
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/v1/export/")
	if path == "" {
		s.handleExportCollection(w, r)
		return
	}

	isDownload := false
	id := path
	if strings.HasSuffix(path, "/download") {
		isDownload = true
		id = strings.TrimSuffix(path, "/download")
	}

	job, err := s.exporter.GetJob(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	if isDownload || r.URL.Query().Get("download") == "true" {
		if job.Status != export.StatusCompleted {
			http.Error(w, "export job not completed yet", http.StatusConflict)
			return
		}
		if job.OutputPath == "" {
			http.Error(w, "exported file missing", http.StatusNotFound)
			return
		}

		filename := fmt.Sprintf("%s_%s.%s", job.StreamID, job.ID, job.Format)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filename))

		switch job.Format {
		case export.FormatMP4:
			w.Header().Set("Content-Type", "video/mp4")
		case export.FormatMKV:
			w.Header().Set("Content-Type", "video/x-matroska")
		default:
			w.Header().Set("Content-Type", "application/octet-stream")
		}

		http.ServeFile(w, r, job.OutputPath)
		return
	}

	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, job)
		return
	}

	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}
