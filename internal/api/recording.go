package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"cerberus/internal/record/engine"
	"cerberus/internal/record/snapshot"
	"cerberus/internal/stream"
)

// The recording engine and the snapshot generator were fully implemented but
// had no HTTP surface, so nothing outside Go could start a recording or take a
// still. These handlers expose them over the same /api/v1/streams/{id} tree the
// rest of the stream actions already live on.

// modeMotion is an API-level mode: it arms the detector rather than opening a
// clip, so it is not one of the engine's recording types.
const modeMotion engine.RecordingType = "motion"

const (
	defaultSegmentDuration = 60 * time.Second
	defaultPreRoll         = 5 * time.Second
	defaultPostRoll        = 5 * time.Second
)

type recordingRequest struct {
	Mode            string `json:"mode"`   // manual | continuous | scheduled
	Action          string `json:"action"` // start | stop
	PreRollSeconds  *int   `json:"pre_roll_seconds,omitempty"`
	PostRollSeconds *int   `json:"post_roll_seconds,omitempty"`
}

type recordingStatus struct {
	StreamID  string `json:"stream_id"`
	Recording bool   `json:"recording"`
	Mode      string `json:"mode,omitempty"`
	// Motion is a trigger rather than a clip type: a camera can be armed for
	// motion while no clip is open, and the clip it opens is an ordinary one.
	MotionArmed     bool   `json:"motion_armed"`
	MotionActive    bool   `json:"motion_active"`
	MotionSupported bool   `json:"motion_supported"`
	MotionReason    string `json:"motion_reason,omitempty"`
}

func (s *Server) statusFor(streamID string) recordingStatus {
	m := s.motion.State(streamID)
	st := recordingStatus{
		StreamID:        streamID,
		Recording:       s.recorder.IsRecording(streamID),
		MotionArmed:     m.Armed,
		MotionActive:    m.Active,
		MotionSupported: m.Supported,
		MotionReason:    m.Reason,
	}
	if typ, ok := s.recorder.GetRecordingType(streamID); ok {
		st.Mode = string(typ)
	}
	if m.Armed && st.Mode == "" {
		st.Mode = "motion"
	}
	return st
}

func (s *Server) handleRecording(w http.ResponseWriter, r *http.Request, streamID string) {
	if _, err := s.store.Get(streamID); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.statusFor(streamID))

	case http.MethodPost:
		var req recordingRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
			return
		}

		if err := s.applyRecording(streamID, req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, s.statusFor(streamID))

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) applyRecording(streamID string, req recordingRequest) error {
	mode := engine.RecordingType(req.Mode)

	if req.Action == "stop" {
		// Any stop disarms motion too: an operator stopping a manual recording
		// almost certainly does not want the motion trigger to immediately
		// reopen another one.
		s.motion.Arm(streamID, false)
		if sess, ok := s.recorder.GetSession(streamID); ok {
			sess.SignalStopImmediate()
			select {
			case <-sess.Done():
			case <-time.After(1 * time.Second):
			}
		} else {
			_ = s.recorder.StopImmediate(streamID)
		}
		return nil
	}
	if req.Action != "start" {
		return fmt.Errorf("unknown action %q: expected start or stop", req.Action)
	}

	if mode == modeMotion {
		s.motion.Arm(streamID, true)
		return nil
	}

	// If a session is already running, stop it immediately and wait.
	if sess, ok := s.recorder.GetSession(streamID); ok {
		sess.SignalStopImmediate()
		select {
		case <-sess.Done():
		case <-time.After(1 * time.Second):
		}
	}

	preRoll := defaultPreRoll
	postRoll := time.Duration(0) // Default post-roll for manual recordings is 0s for immediate stop
	if mode == modeMotion {
		postRoll = defaultPostRoll
	}
	if cfg, err := s.store.Get(streamID); err == nil {
		if cfg.PreRollSeconds > 0 {
			preRoll = time.Duration(cfg.PreRollSeconds) * time.Second
		}
		if cfg.PostRollSeconds > 0 {
			postRoll = time.Duration(cfg.PostRollSeconds) * time.Second
		}
	}
	if req.PreRollSeconds != nil && *req.PreRollSeconds >= 0 {
		preRoll = time.Duration(*req.PreRollSeconds) * time.Second
	}
	if req.PostRollSeconds != nil && *req.PostRollSeconds >= 0 {
		postRoll = time.Duration(*req.PostRollSeconds) * time.Second
	}

	switch mode {
	case engine.RecordingTypeManual:
		return s.recorder.StartManual(streamID, preRoll, postRoll)
	case engine.RecordingTypeContinuous:
		return s.recorder.StartContinuous(streamID, defaultSegmentDuration)
	case engine.RecordingTypeScheduled:
		return s.recorder.StartScheduled(streamID, defaultSegmentDuration)
	default:
		return fmt.Errorf(
			"unknown mode %q: expected manual, continuous, scheduled or motion",
			req.Mode,
		)
	}
}

// handleSnapshot returns a still for a camera. GET serves the image itself so a
// tile can point an <img> straight at it; POST returns the metadata envelope.
func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request, streamID string) {
	cfg, err := s.store.Get(streamID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	format := snapshot.FormatJPEG
	if r.URL.Query().Get("format") == "png" {
		format = snapshot.FormatPNG
	}

	// A caller that wants a genuine video frame (the wall) gets "no content"
	// rather than the diagnostic placeholder dressed up as one. Only an
	// explicit capture falls back to the generated card.
	if r.URL.Query().Get("require_live") == "1" && !s.hasLiveSource(streamID) {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Prefer the newest keyframe the ingest supervisor has buffered. With no
	// camera reachable the generator still renders a frame carrying the camera
	// identity and capture time, so a still is always available.
	meta := snapshot.Metadata{CameraID: cfg.Name, Codec: string(cfg.Protocol)}
	var snap *snapshot.Snapshot
	if cfg.Protocol == "RTSP" || strings.HasPrefix(strings.ToLower(cfg.URL), "rtsp://") {
		snap, err = s.snapshots.GenerateFromRTSP(streamID, cfg.URL, format, meta)
	} else {
		snap, err = s.snapshots.GenerateFromBuffer(streamID, s.ingest.Buffer(streamID), format, meta)
	}
	if err != nil {
		http.Error(w, "snapshot failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	switch r.Method {
	case http.MethodGet:
		contentType := "image/jpeg"
		if format == snapshot.FormatPNG {
			contentType = "image/png"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(snap.ImageBytes)

	case http.MethodPost:
		rec := s.recordSnapshot(streamID, cfg.Name, snap)
		writeJSON(w, http.StatusCreated, map[string]interface{}{
			"id":           rec.ID,
			"stream_id":    streamID,
			"name":         cfg.Name,
			"format":       snap.Format,
			"metadata":     snap.Metadata,
			"bytes":        len(snap.ImageBytes),
			"download_url": rec.DownloadURL,
			"taken_at":     rec.TakenAt,
		})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// hasLiveSource reports whether a genuine decoded frame is available, which is
// true once the ingest supervisor has buffered a keyframe from the camera.
func (s *Server) hasLiveSource(streamID string) bool {
	if s.ingest.HasFrame(streamID) {
		return true
	}
	if cfg, err := s.store.Get(streamID); err == nil {
		if cfg.Protocol == "RTSP" || strings.HasPrefix(strings.ToLower(cfg.URL), "rtsp://") {
			if stat, ok := s.ingest.Status(streamID); ok && stat.State == string(stream.StatusConnected) {
				return true
			}
			return cfg.Enabled
		}
	}
	return false
}

type snapshotRecord struct {
	ID          string    `json:"id"`
	StreamID    string    `json:"stream_id"`
	Name        string    `json:"name"`
	Format      string    `json:"format"`
	Bytes       int       `json:"bytes"`
	FilePath    string    `json:"-"`
	DownloadURL string    `json:"download_url"`
	TakenAt     time.Time `json:"taken_at"`
}

func (s *Server) recordSnapshot(streamID, name string, snap *snapshot.Snapshot) snapshotRecord {
	s.snapMu.Lock()
	defer s.snapMu.Unlock()

	rawID := uuid.New().String()
	shortID := strings.ReplaceAll(rawID, "-", "")
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	ext := "jpg"
	if snap.Format == snapshot.FormatPNG {
		ext = "png"
	}

	snapDir := filepath.Join(s.outputDir, "snapshots")
	_ = os.MkdirAll(snapDir, 0o755)

	safeStream := streamID
	if safeStream == "" {
		safeStream = "unknown"
	}
	now := time.Now().UTC()
	fileName := fmt.Sprintf("%s_%s_%s_snapshot.%s", safeStream, now.Format("20060102_150405"), shortID, ext)
	filePath := filepath.Join(snapDir, fileName)
	if len(snap.ImageBytes) > 0 {
		_ = os.WriteFile(filePath, snap.ImageBytes, 0o644)
	}

	id := rawID
	if s.catalog != nil && len(snap.ImageBytes) > 0 {
		if clip, err := s.catalog.RegisterClip(filePath); err == nil {
			id = clip.ID
		}
	}

	rec := snapshotRecord{
		ID:          id,
		StreamID:    streamID,
		Name:        name,
		Format:      string(snap.Format),
		Bytes:       len(snap.ImageBytes),
		FilePath:    filePath,
		DownloadURL: fmt.Sprintf("/api/v1/snapshots/%s/download", id),
		TakenAt:     now,
	}

	s.snapshotLog = append(s.snapshotLog, rec)
	// The log is an operator-facing trail, not an archive: keep it bounded.
	if len(s.snapshotLog) > 200 {
		s.snapshotLog = s.snapshotLog[len(s.snapshotLog)-200:]
	}
	return rec
}

func (s *Server) handleSnapshotsCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.snapMu.RLock()
	out := make([]snapshotRecord, len(s.snapshotLog))
	copy(out, s.snapshotLog)
	s.snapMu.RUnlock()

	sort.Slice(out, func(i, j int) bool { return out[i].TakenAt.After(out[j].TakenAt) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSnapshotItem(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/snapshots/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.Error(w, "snapshot id required", http.StatusBadRequest)
		return
	}
	id := parts[0]
	isDownload := len(parts) > 1 && parts[1] == "download"

	s.snapMu.RLock()
	var found *snapshotRecord
	for _, rec := range s.snapshotLog {
		if rec.ID == id {
			cpy := rec
			found = &cpy
			break
		}
	}
	s.snapMu.RUnlock()

	if found == nil && s.catalog != nil {
		if clip, err := s.catalog.GetClip(id); err == nil {
			fmtName := "jpeg"
			if strings.HasSuffix(strings.ToLower(clip.FilePath), ".png") {
				fmtName = "png"
			}
			found = &snapshotRecord{
				ID:          clip.ID,
				StreamID:    clip.StreamID,
				Name:        clip.Name,
				Format:      fmtName,
				Bytes:       int(clip.SizeBytes),
				FilePath:    clip.FilePath,
				DownloadURL: fmt.Sprintf("/api/v1/snapshots/%s/download", clip.ID),
				TakenAt:     clip.StartTime,
			}
		}
	}

	if found == nil {
		snapDir := filepath.Join(s.outputDir, "snapshots")
		for _, ext := range []string{"jpg", "png", "jpeg"} {
			candidate := filepath.Join(snapDir, id+"."+ext)
			if fi, err := os.Stat(candidate); err == nil {
				fmtName := "jpeg"
				if ext == "png" {
					fmtName = "png"
				}
				found = &snapshotRecord{
					ID:          id,
					FilePath:    candidate,
					Format:      fmtName,
					Bytes:       int(fi.Size()),
					DownloadURL: fmt.Sprintf("/api/v1/snapshots/%s/download", id),
					TakenAt:     fi.ModTime().UTC(),
				}
				break
			}
		}
	}

	if found == nil {
		snapDir := filepath.Join(s.outputDir, "snapshots")
		if matches, _ := filepath.Glob(filepath.Join(snapDir, "*"+id+"*")); len(matches) > 0 {
			for _, match := range matches {
				if fi, err := os.Stat(match); err == nil && !fi.IsDir() {
					ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(match)), ".")
					fmtName := "jpeg"
					if ext == "png" {
						fmtName = "png"
					}
					found = &snapshotRecord{
						ID:          id,
						FilePath:    match,
						Format:      fmtName,
						Bytes:       int(fi.Size()),
						DownloadURL: fmt.Sprintf("/api/v1/snapshots/%s/download", id),
						TakenAt:     fi.ModTime().UTC(),
					}
					break
				}
			}
		}
	}

	if found == nil {
		http.Error(w, "snapshot not found", http.StatusNotFound)
		return
	}

	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	data, err := os.ReadFile(found.FilePath)
	if err != nil {
		http.Error(w, "snapshot file not found on disk: "+err.Error(), http.StatusNotFound)
		return
	}

	contentType := "image/jpeg"
	ext := "jpg"
	if strings.ToLower(found.Format) == "png" {
		contentType = "image/png"
		ext = "png"
	}
	w.Header().Set("Content-Type", contentType)

	if isDownload {
		filename := fmt.Sprintf("snapshot_%s_%s.%s", found.StreamID, found.ID, ext)
		if found.StreamID == "" {
			filename = fmt.Sprintf("snapshot_%s.%s", found.ID, ext)
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// handleRecordingsCollection reports every stream the recorder currently holds
// a session for, so the UI can show what is actually being written.
func (s *Server) handleRecordingsCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	active := []recordingStatus{}
	for _, cfg := range s.store.List("", nil) {
		m := s.motion.State(cfg.ID)
		if s.recorder.IsRecording(cfg.ID) || m.Armed || m.Active {
			active = append(active, s.statusFor(cfg.ID))
		}
	}
	writeJSON(w, http.StatusOK, active)
}

func writeJSON(w http.ResponseWriter, code int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}
