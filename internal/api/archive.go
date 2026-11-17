package api

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"cerberus/internal/record/catalog"
	"cerberus/internal/record/engine"
	"cerberus/internal/record/schedule"
	"cerberus/internal/stream"
)

// Ingest, the recorded archive and the recording schedules were all
// implemented but unreachable over HTTP. These handlers expose them.

// handleIngestCollection reports the live camera connections: what is
// connected, what is failing and why, and how many frames have arrived.
func (s *Server) handleIngestCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	type ingestView struct {
		StreamID   string    `json:"stream_id"`
		Name       string    `json:"name"`
		State      string    `json:"state"`
		Error      string    `json:"error,omitempty"`
		Packets    int64     `json:"packets"`
		Keyframes  int64     `json:"keyframes"`
		HasFrame   bool      `json:"has_frame"`
		LastPacket time.Time `json:"last_packet,omitempty"`
		Motion     bool      `json:"motion_armed"`
		MotionLive bool      `json:"motion_active"`
	}

	names := map[string]string{}
	for _, cfg := range s.store.List("", nil) {
		names[cfg.ID] = cfg.Name
	}

	out := []ingestView{}
	for _, st := range s.ingest.Statuses() {
		m := s.motion.State(st.StreamID)
		out = append(out, ingestView{
			StreamID:   st.StreamID,
			Name:       names[st.StreamID],
			State:      st.State,
			Error:      st.Error,
			Packets:    st.Packets,
			Keyframes:  st.Keyframes,
			HasFrame:   s.ingest.HasFrame(st.StreamID) || (st.State == string(stream.StatusConnected) && st.Packets > 0),
			LastPacket: st.LastPacket,
			Motion:     m.Armed,
			MotionLive: m.Active,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleClipsCollection lists the recorded archive on disk.
func (s *Server) handleClipsCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// The catalogue indexes lazily, so re-scan before answering: clips written
	// since the last request would otherwise be invisible.
	if err := s.catalog.ScanStorage(); err != nil {
		http.Error(w, "catalog scan failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	filter := catalog.FilterParams{
		StreamID: r.URL.Query().Get("stream_id"),
		Type:     catalog.ClipType(r.URL.Query().Get("type")),
		Search:   r.URL.Query().Get("search"),
	}
	if pStr := r.URL.Query().Get("protected"); pStr != "" {
		pBool := pStr == "true" || pStr == "1"
		filter.Protected = &pBool
	}
	if v := r.URL.Query().Get("start_date"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			filter.StartDate = t
		}
	}
	if v := r.URL.Query().Get("end_date"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			filter.EndDate = t
		}
	}

	clips, err := s.catalog.ListClips(filter)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if clips == nil {
		clips = []catalog.Clip{}
	}
	writeJSON(w, http.StatusOK, clips)
}

func (s *Server) handleClipItem(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/clips/")
	if path == "" {
		http.Error(w, "missing clip ID", http.StatusBadRequest)
		return
	}

	if strings.HasSuffix(path, "/snapshot") {
		s.handleClipSnapshot(w, r, strings.TrimSuffix(path, "/snapshot"))
		return
	}

	isStream := false
	id := path
	if strings.HasSuffix(path, "/stream") {
		isStream = true
		id = strings.TrimSuffix(path, "/stream")
	} else if strings.HasSuffix(path, "/download") {
		isStream = true
		id = strings.TrimSuffix(path, "/download")
	}

	switch r.Method {
	case http.MethodGet, http.MethodHead:
		clip, err := s.catalog.GetClip(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}

		if isStream || r.URL.Query().Get("stream") == "true" || r.URL.Query().Get("download") == "true" {
			if clip.FilePath == "" {
				http.Error(w, "media file path missing", http.StatusNotFound)
				return
			}
			if strings.HasSuffix(path, "/download") || r.URL.Query().Get("download") == "true" {
				ext := filepath.Ext(clip.FilePath)
				filename := clip.Name
				if filename == "" {
					filename = clip.ID
				}
				if filepath.Ext(filename) == "" && ext != "" {
					filename += ext
				}
				w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filename))
				http.ServeFile(w, r, clip.FilePath)
				return
			}

			// In-browser stream playback: ensure the file is browser-playable (e.g. MP4 for MJPEG or raw H264)
			streamPath := s.ensurePlayableMedia(clip.FilePath)
			http.ServeFile(w, r, streamPath)
			return
		}
		writeJSON(w, http.StatusOK, clip)

	case http.MethodPatch, http.MethodPut:
		var update catalog.ClipUpdate
		if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
			http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
			return
		}
		updated, err := s.catalog.UpdateClip(id, update)
		if err != nil {
			if errors.Is(err, catalog.ErrClipNotFound) {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, updated)

	case http.MethodDelete:
		clip, err := s.catalog.GetClip(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		if clip.Protected {
			http.Error(w, "cannot delete protected clip", http.StatusForbidden)
			return
		}
		if err := s.catalog.DeleteClip(id); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// scheduleRequest mirrors schedule.Schedule but takes the duration in seconds,
// which is what JSON callers can express naturally.
type scheduleRequest struct {
	ID                 string `json:"id"`
	StreamID           string `json:"stream_id"`
	Enabled            bool   `json:"enabled"`
	DaysOfWeek         []int  `json:"days_of_week"`
	StartTime          string `json:"start_time"`
	EndTime            string `json:"end_time"`
	SegmentDurationSec int    `json:"segment_duration_seconds"`
}

func (r scheduleRequest) toSchedule() schedule.Schedule {
	days := make([]time.Weekday, 0, len(r.DaysOfWeek))
	for _, d := range r.DaysOfWeek {
		days = append(days, time.Weekday(d))
	}
	return schedule.Schedule{
		ID:              r.ID,
		StreamID:        r.StreamID,
		Enabled:         r.Enabled,
		DaysOfWeek:      days,
		StartTime:       r.StartTime,
		EndTime:         r.EndTime,
		SegmentDuration: time.Duration(r.SegmentDurationSec) * time.Second,
	}
}

func scheduleView(s schedule.Schedule) scheduleRequest {
	days := make([]int, 0, len(s.DaysOfWeek))
	for _, d := range s.DaysOfWeek {
		days = append(days, int(d))
	}
	return scheduleRequest{
		ID:                 s.ID,
		StreamID:           s.StreamID,
		Enabled:            s.Enabled,
		DaysOfWeek:         days,
		StartTime:          s.StartTime,
		EndTime:            s.EndTime,
		SegmentDurationSec: int(s.SegmentDuration / time.Second),
	}
}

func (s *Server) handleSchedulesCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list := s.scheduler.ListSchedules(r.URL.Query().Get("stream_id"))
		out := make([]scheduleRequest, 0, len(list))
		for _, sched := range list {
			out = append(out, scheduleView(sched))
		}
		writeJSON(w, http.StatusOK, out)

	case http.MethodPost:
		var req scheduleRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := s.scheduler.AddSchedule(req.toSchedule()); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusCreated, req)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleScheduleItem(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/schedules/")
	if id == "" {
		http.Error(w, "missing schedule ID", http.StatusBadRequest)
		return
	}

	switch r.Method {
	case http.MethodGet:
		sched, ok := s.scheduler.GetSchedule(id)
		if !ok {
			http.Error(w, "schedule not found", http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, scheduleView(sched))

	case http.MethodPut:
		var req scheduleRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
			return
		}
		req.ID = id
		if err := s.scheduler.UpdateSchedule(req.toSchedule()); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, req)

	case http.MethodDelete:
		if err := s.scheduler.RemoveSchedule(id); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleClipsBatch(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimPrefix(r.URL.Path, "/api/v1/clips/batch/")
	action = strings.TrimSuffix(action, "/")

	switch action {
	case "download":
		s.handleBatchDownload(w, r)
	case "protect":
		s.handleBatchProtect(w, r)
	case "delete":
		s.handleBatchDelete(w, r)
	default:
		http.Error(w, "unknown batch action", http.StatusNotFound)
	}
}

func (s *Server) handleBatchDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		ClipIDs []string `json:"clip_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
		return
	}

	if len(req.ClipIDs) == 0 {
		http.Error(w, "no clip IDs provided", http.StatusBadRequest)
		return
	}

	type manifestItem struct {
		ID        string    `json:"id"`
		StreamID  string    `json:"stream_id"`
		Name      string    `json:"name"`
		Type      string    `json:"type"`
		StartTime time.Time `json:"start_time"`
		EndTime   time.Time `json:"end_time"`
		Duration        string    `json:"duration"`
		DurationSeconds float64   `json:"duration_seconds"`
		Protected       bool      `json:"protected"`
		SHA256    string    `json:"sha256"`
		FileName  string    `json:"file_name"`
	}

	type exportManifest struct {
		ExportTime time.Time      `json:"export_time"`
		ClipCount  int            `json:"clip_count"`
		Clips      []manifestItem `json:"clips"`
	}

	zipFilename := fmt.Sprintf("cerberus_clips_%s.zip", time.Now().UTC().Format("20060102_150405"))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, zipFilename))

	zw := zip.NewWriter(w)
	defer zw.Close()

	manifest := exportManifest{
		ExportTime: time.Now().UTC(),
		Clips:      make([]manifestItem, 0, len(req.ClipIDs)),
	}

	for _, id := range req.ClipIDs {
		clip, err := s.catalog.GetClip(id)
		if err != nil || clip.FilePath == "" {
			continue
		}

		file, err := os.Open(clip.FilePath)
		if err != nil {
			continue
		}

		ext := filepath.Ext(clip.FilePath)
		if ext == "" {
			ext = ".mp4"
		}
		cleanName := clip.Name
		if cleanName == "" {
			cleanName = clip.ID
		}
		cleanName = strings.ReplaceAll(cleanName, "/", "_")
		cleanName = strings.ReplaceAll(cleanName, "\\", "_")
		if !strings.HasSuffix(strings.ToLower(cleanName), strings.ToLower(ext)) {
			cleanName += ext
		}
		entryFilename := fmt.Sprintf("%s_%s", clip.StreamID, cleanName)

		entryWriter, err := zw.Create(entryFilename)
		if err != nil {
			file.Close()
			continue
		}

		hasher := sha256.New()
		tee := io.TeeReader(file, hasher)

		_, err = io.Copy(entryWriter, tee)
		file.Close()
		if err != nil {
			continue
		}

		hashHex := hex.EncodeToString(hasher.Sum(nil))
		manifest.Clips = append(manifest.Clips, manifestItem{
			ID:        clip.ID,
			StreamID:  clip.StreamID,
			Name:      clip.Name,
			Type:      string(clip.Type),
			StartTime: clip.StartTime,
			EndTime:   clip.EndTime,
			Duration:        clip.Duration.String(),
			DurationSeconds: clip.Duration.Seconds(),
			Protected:       clip.Protected,
			SHA256:    hashHex,
			FileName:  entryFilename,
		})
	}

	manifest.ClipCount = len(manifest.Clips)

	// Write manifest.json inside zip
	if manifestWriter, err := zw.Create("manifest.json"); err == nil {
		enc := json.NewEncoder(manifestWriter)
		enc.SetIndent("", "  ")
		_ = enc.Encode(manifest)
	}
}

func (s *Server) handleBatchProtect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		ClipIDs   []string `json:"clip_ids"`
		Protected bool     `json:"protected"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
		return
	}

	updatedCount := 0
	for _, id := range req.ClipIDs {
		_, err := s.catalog.UpdateClip(id, catalog.ClipUpdate{
			Protected: &req.Protected,
		})
		if err == nil {
			updatedCount++
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"updated": updatedCount,
	})
}

func (s *Server) handleBatchDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		ClipIDs []string `json:"clip_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
		return
	}

	deletedCount := 0
	skippedProtected := 0
	for _, id := range req.ClipIDs {
		clip, err := s.catalog.GetClip(id)
		if err != nil {
			continue
		}
		if clip.Protected {
			skippedProtected++
			continue
		}
		if err := s.catalog.DeleteClip(id); err == nil {
			deletedCount++
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":           true,
		"deleted":           deletedCount,
		"skipped_protected": skippedProtected,
	})
}

func (s *Server) handleClipSnapshot(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	clip, err := s.catalog.GetClip(id)
	if err != nil {
		http.Error(w, "clip not found: "+err.Error(), http.StatusNotFound)
		return
	}
	if clip.FilePath == "" {
		http.Error(w, "clip file path missing", http.StatusNotFound)
		return
	}

	// Format: "jpeg" (default) or "png"
	format := strings.ToLower(r.URL.Query().Get("format"))
	if format != "png" {
		format = "jpeg"
	}

	// Offset in seconds
	offsetSec := 0.0
	if offStr := r.URL.Query().Get("offset"); offStr != "" {
		if v, parseErr := strconv.ParseFloat(offStr, 64); parseErr == nil && v >= 0 {
			offsetSec = v
		}
	}

	download := r.URL.Query().Get("download") == "true" || r.URL.Query().Get("download") == "1"

	contentType := "image/jpeg"
	ext := "jpg"
	vcodec := "mjpeg"
	if format == "png" {
		contentType = "image/png"
		ext = "png"
		vcodec = "png"
	}

	w.Header().Set("Content-Type", contentType)
	if download {
		filename := fmt.Sprintf("snapshot_%s_%.1fs.%s", clip.StreamID, offsetSec, ext)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filename))
	}

	// If the clip itself is already an image file, serve it directly
	isImage := clip.Type == catalog.TypeSnapshot ||
		strings.HasSuffix(strings.ToLower(clip.FilePath), ".jpg") ||
		strings.HasSuffix(strings.ToLower(clip.FilePath), ".jpeg") ||
		strings.HasSuffix(strings.ToLower(clip.FilePath), ".png")

	if isImage {
		http.ServeFile(w, r, clip.FilePath)
		return
	}

	ffmpegPath, lookErr := exec.LookPath("ffmpeg")
	if lookErr != nil {
		http.Error(w, "ffmpeg not available for snapshot extraction", http.StatusInternalServerError)
		return
	}

	isMJPEG := strings.HasSuffix(strings.ToLower(clip.FilePath), ".mjpeg") || strings.HasSuffix(strings.ToLower(clip.FilePath), ".mjpg")
	var args []string
	if isMJPEG {
		args = []string{
			"-i", clip.FilePath,
			"-ss", fmt.Sprintf("%.3f", offsetSec),
			"-vframes", "1",
			"-f", "image2pipe",
			"-vcodec", vcodec,
			"pipe:1",
		}
	} else {
		args = []string{
			"-ss", fmt.Sprintf("%.3f", offsetSec),
			"-i", clip.FilePath,
			"-vframes", "1",
			"-f", "image2pipe",
			"-vcodec", vcodec,
			"pipe:1",
		}
	}

	cmd := exec.Command(ffmpegPath, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		http.Error(w, "failed to open ffmpeg stdout: "+err.Error(), http.StatusInternalServerError)
		return
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		http.Error(w, "failed to start ffmpeg: "+err.Error(), http.StatusInternalServerError)
		return
	}

	_, _ = io.Copy(w, stdout)
	_ = cmd.Wait()
}

var transcodeMu sync.Mutex

// ensurePlayableMedia checks if sourcePath is already directly playable by browsers
// (e.g. .mp4, .webm, .ogg). For raw elementary formats like .mjpeg or raw .h264/.h265,
// it ensures a faststart MP4 container is prepared and cached beside the source file.
func (s *Server) ensurePlayableMedia(sourcePath string) string {
	if sourcePath == "" {
		return sourcePath
	}
	ext := strings.ToLower(filepath.Ext(sourcePath))
	switch ext {
	case ".mp4", ".webm", ".ogg", ".mov", ".jpg", ".jpeg", ".png":
		return sourcePath
	}

	srcInfo, err := os.Stat(sourcePath)
	if err != nil || srcInfo.Size() == 0 {
		return sourcePath
	}

	mp4Path := strings.TrimSuffix(sourcePath, ext) + ".mp4"
	if fi, err := os.Stat(mp4Path); err == nil && fi.Size() > 0 {
		return mp4Path
	}

	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		return sourcePath
	}

	transcodeMu.Lock()
	defer transcodeMu.Unlock()

	// Double check after acquiring lock
	if fi, err := os.Stat(mp4Path); err == nil && fi.Size() > 0 {
		return mp4Path
	}

	tmpPath := mp4Path + ".tmp"
	_ = os.Remove(tmpPath)

	var args []string
	if ext == ".h264" || ext == ".264" {
		// H.264 elementary stream: fast stream copy into MP4 container (<100ms)
		args = []string{"-y", "-i", sourcePath, "-c:v", "copy", "-f", "mp4", "-movflags", "+faststart", tmpPath}
	} else {
		// MJPEG / other: encode to H.264 with browser-friendly baseline/main profile
		realFPS := 0.0
		if sMeta, err := engine.ReadSessionMeta(sourcePath); err == nil && sMeta != nil {
			if sMeta.FPS > 0 {
				realFPS = sMeta.FPS
			} else if sMeta.PacketCount > 0 && sMeta.DurationMs > 0 {
				realFPS = float64(sMeta.PacketCount) / (float64(sMeta.DurationMs) / 1000.0)
			}
		}

		var inputArgs []string
		if realFPS > 0 {
			inputArgs = []string{"-y", "-framerate", fmt.Sprintf("%.2f", realFPS), "-i", sourcePath}
		} else {
			inputArgs = []string{"-y", "-i", sourcePath}
		}

		args = append(inputArgs,
			"-c:v", "libx264",
			"-preset", "ultrafast",
			"-crf", "23",
			"-pix_fmt", "yuv420p",
			"-f", "mp4",
			"-movflags", "+faststart",
			tmpPath,
		)
	}

	cmd := exec.Command(ffmpegPath, args...)
	if runErr := cmd.Run(); runErr != nil {
		if ext == ".h264" || ext == ".264" {
			// Fallback re-encode if copy fails
			args = []string{
				"-y",
				"-i", sourcePath,
				"-c:v", "libx264",
				"-preset", "ultrafast",
				"-crf", "23",
				"-pix_fmt", "yuv420p",
				"-f", "mp4",
				"-movflags", "+faststart",
				tmpPath,
			}
			cmd = exec.Command(ffmpegPath, args...)
			if runErr = cmd.Run(); runErr != nil {
				_ = os.Remove(tmpPath)
				return sourcePath
			}
		} else {
			_ = os.Remove(tmpPath)
			return sourcePath
		}
	}

	if fi, statErr := os.Stat(tmpPath); statErr == nil && fi.Size() > 0 {
		if renameErr := os.Rename(tmpPath, mp4Path); renameErr == nil {
			return mp4Path
		}
	}
	_ = os.Remove(tmpPath)
	return sourcePath
}

