package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cerberus/internal/audit"
	"cerberus/internal/ingest"
	"cerberus/internal/measure"
	"cerberus/internal/onvif"
	"cerberus/internal/record/catalog"
	"cerberus/internal/record/engine"
	"cerberus/internal/record/export"
	"cerberus/internal/record/motion"
	"cerberus/internal/record/schedule"
	"cerberus/internal/record/snapshot"
	"cerberus/internal/record/storage"
	"cerberus/internal/restream"
	"cerberus/internal/security/auth"
	"cerberus/internal/stream/store"
)

type Server struct {
	store          *store.Store
	onvifService   *onvif.DiscoveryService
	restreamHub    *restream.Hub
	recorder       *engine.Recorder
	snapshots      *snapshot.Generator
	ingest         *ingest.Supervisor
	motion         *motion.Detector
	catalog        *catalog.CatalogIndexer
	scheduler      *schedule.Scheduler
	tracker        *measure.Tracker
	exporter       *export.ExportManager
	storageMetrics  *storage.MetricsManager
	retentionWorker *storage.RetentionWorker
	authMgr         *auth.Manager
	mux            *http.ServeMux
	outputDir      string
	rtspPullers    *rtspPullerManager

	snapMu      sync.RWMutex
	snapshotLog []snapshotRecord

	// started gates every background worker. Constructing a Server must not
	// open camera connections as a side effect: callers that only want the
	// HTTP surface (tests, tooling) get one without any network activity.
	started atomic.Bool
}

func NewServer(st *store.Store) *Server {
	if st == nil {
		st = store.NewStore()
	}
	outputDir := filepath.Join(os.TempDir(), "cerberus-recordings")
	_ = os.MkdirAll(outputDir, 0o755)
	snapDir := filepath.Join(outputDir, "snapshots")
	_ = os.MkdirAll(snapDir, 0o755)

	recorder := engine.NewRecorder(engine.RecorderConfig{OutputDir: outputDir})

	_ = audit.Init(outputDir)

	s := &Server{
		store:        st,
		onvifService: onvif.NewDiscoveryService(1 * time.Second),
		restreamHub:  restream.NewHub(),
		recorder:     recorder,
		snapshots:    snapshot.NewGenerator(),
		ingest:       ingest.NewSupervisor(recorder, 10*time.Second),
		motion:       motion.New(motion.DefaultConfig()),
		catalog:      catalog.NewCatalogIndexer(outputDir, "/api/v1/clips/"),
		scheduler:    schedule.NewScheduler(recorder),
		tracker:        measure.NewTracker(),
		exporter:       nil,
		storageMetrics: storage.NewMetricsManager(outputDir),
		authMgr:        auth.NewManager(),
		mux:            http.NewServeMux(),
		outputDir:      outputDir,
	}
	s.rtspPullers = newRTSPPullerManager(s)

	// Load existing snapshot records from disk
	if entries, err := os.ReadDir(snapDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext == ".jpg" || ext == ".png" {
				id := strings.TrimSuffix(e.Name(), ext)
				fmtName := "jpeg"
				if ext == ".png" {
					fmtName = "png"
				}
				if fi, err := e.Info(); err == nil {
					s.snapshotLog = append(s.snapshotLog, snapshotRecord{
						ID:          id,
						FilePath:    filepath.Join(snapDir, e.Name()),
						Format:      fmtName,
						Bytes:       int(fi.Size()),
						DownloadURL: fmt.Sprintf("/api/v1/snapshots/%s/download", id),
						TakenAt:     fi.ModTime().UTC(),
					})
				}
			}
		}
	}

	catIndexer := catalog.NewCatalogIndexer(outputDir, "/api/v1/clips/")
	_ = catIndexer.ScanStorage()
	s.catalog = catIndexer
	if expMgr, err := export.NewExportManager(outputDir, catIndexer, "/api/v1/export/"); err == nil {
		s.exporter = expMgr
	}

	s.retentionWorker = storage.NewRetentionWorker(storage.RetentionWorkerConfig{
		OutputDir:         outputDir,
		RetentionCfg:      storage.DefaultRetentionConfig(),
		ScanInterval:      15 * time.Minute,
		ActiveTracker:     recorder,
		ProtectionChecker: catIndexer,
	})

	s.tracker.SetResolver(func(streamID string) string {
		if cfg, err := s.store.Get(streamID); err == nil && cfg.Name != "" {
			return cfg.Name
		}
		return streamID
	})

	// Persist motion events and fan out real-time notifications with tag resolution
	s.motion.SetEventStore(motion.NewMemoryEventStore(outputDir))
	notifier := motion.NewNotifier()
	notifier.SetTagResolver(func(streamID string) []string {
		if cfg, err := s.store.Get(streamID); err == nil {
			return cfg.Tags
		}
		return nil
	})
	s.motion.SetNotifier(notifier)

	s.motion.SetClipResolver(func(streamID string) string {
		return s.recorder.GetActiveSessionID(streamID)
	})

	// When motion is detected, start a motion recording session.
	// Consecutive detections coalesce to extend the active recording.
	s.motion.OnChange(func(streamID string, active bool) {
		if active {
			if s.recorder.IsRecording(streamID) {
				s.recorder.ExtendRecording(streamID)
				return
			}
			preRoll := defaultPreRoll
			postRoll := defaultPostRoll
			if cfg, err := s.store.Get(streamID); err == nil {
				if cfg.PreRollSeconds > 0 {
					preRoll = time.Duration(cfg.PreRollSeconds) * time.Second
				}
				if cfg.PostRollSeconds > 0 {
					postRoll = time.Duration(cfg.PostRollSeconds) * time.Second
				}
			}
			_, _ = s.recorder.StartMotion(streamID, preRoll, postRoll)
			return
		}
		// Only stop the recording if motion opened it: if the operator started
		// a manual or scheduled session independently, leave it running.
		if typ, ok := s.recorder.GetRecordingType(streamID); ok && typ == engine.RecordingTypeMotion {
			if s.motion.IsArmed(streamID) {
				_ = s.recorder.Stop(streamID)
			}
		}
	})
	// One read of each camera feeds recording, redistribution and motion.
	s.ingest.SetObserver(broadcaster{s})

	s.routes()
	return s
}

// Start brings up the background workers: it opens every enabled camera and
// begins evaluating recording schedules. Until it is called the server answers
// HTTP without touching the network.
func (s *Server) Start() {
	if !s.started.CompareAndSwap(false, true) {
		return
	}
	s.ensureRestreams()
	s.ingest.Sync(s.store.List("", nil))
	_ = s.scheduler.Start()
	if s.retentionWorker != nil {
		_ = s.retentionWorker.Start()
	}
}

// ensureRestreams gives every configured camera a restream endpoint. Streams
// seeded straight into the store never went through the API, so they would
// otherwise advertise no endpoint and accept no viewers.
func (s *Server) ensureRestreams() {
	for _, cfg := range s.store.List("", nil) {
		s.ensureRestream(cfg.ID)
	}
}

func (s *Server) ensureRestream(streamID string) {
	if _, err := s.restreamHub.GetStatus(streamID); err == nil {
		return
	}
	_ = s.restreamHub.RegisterRestream(restream.RestreamConfig{
		ID:       streamID,
		StreamID: streamID,
		Enabled:  true,
		Slug:     "/live/" + streamID,
		Port:     8554,
	})
}

// Recorder exposes the recording engine backing the API.
func (s *Server) Recorder() *engine.Recorder { return s.recorder }

// Ingest exposes the camera ingest supervisor.
func (s *Server) Ingest() *ingest.Supervisor { return s.ingest }

// syncIngest re-opens or closes camera connections after a configuration
// change, once the server has been started.
func (s *Server) syncIngest() {
	if !s.started.Load() {
		return
	}
	s.ingest.Sync(s.store.List("", nil))
}

// Close releases every background worker the server owns.
func (s *Server) Close() {
	s.started.Store(false)
	s.tracker.Disable()
	s.scheduler.Stop()
	if s.retentionWorker != nil {
		s.retentionWorker.Stop()
	}
	s.ingest.Close()
	s.recorder.Close()
	if s.rtspPullers != nil {
		s.rtspPullers.StopAll()
	}
}

// SetMeasures enables or disables real-time console latency measurement logging.
func (s *Server) SetMeasures(enabled bool) {
	if enabled {
		s.tracker.Enable(2 * time.Second)
	} else {
		s.tracker.Disable()
	}
}

// Tracker returns the latency measurement tracker.
func (s *Server) Tracker() *measure.Tracker {
	return s.tracker
}

// RestreamHub returns the restream hub instance.
func (s *Server) RestreamHub() *restream.Hub {
	return s.restreamHub
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Enable CORS for UI development
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	s.mux.ServeHTTP(w, r)
}

// protected wraps an http.HandlerFunc with the authentication middleware.
func (s *Server) protected(fn http.HandlerFunc) http.Handler {
	return s.authMgr.Middleware(http.HandlerFunc(fn))
}

// adminOnly wraps a handler requiring authentication AND the admin role.
func (s *Server) adminOnly(fn http.HandlerFunc) http.Handler {
	return s.authMgr.Middleware(
		auth.RequireRoleMiddleware(auth.RoleAdmin, http.HandlerFunc(fn)),
	)
}

func (s *Server) routes() {
	// ----------------------------------------------------------------
	// Public routes (no authentication required)
	// ----------------------------------------------------------------
	s.mux.HandleFunc("/api/v1/auth/login", s.handleLogin)
	s.mux.HandleFunc("/api/v1/auth/logout", s.handleLogout)
	s.mux.HandleFunc("/api/v1/auth/me", s.handleMe)

	// Live video slug – unauthenticated so external players can connect.
	s.mux.HandleFunc("/live/", s.handleLiveSlug)

	// ----------------------------------------------------------------
	// Protected routes (valid token required)
	// ----------------------------------------------------------------
	s.mux.Handle("/api/v1/streams", s.protected(s.handleStreamsCollection))
	s.mux.Handle("/api/v1/streams/", s.protected(s.handleStreamItem))
	s.mux.Handle("/api/v1/onvif/discover", s.protected(s.handleONVIFDiscover))

	// Restreaming & Active Client Management Endpoints
	s.mux.Handle("/api/v1/restreams", s.protected(s.handleRestreamsCollection))
	s.mux.Handle("/api/v1/restreams/", s.protected(s.handleRestreamItem))
	s.mux.Handle("/api/v1/restreams/validate-conflict", s.protected(s.handleValidateConflict))

	// Recording & stills
	s.mux.Handle("/api/v1/recordings", s.protected(s.handleRecordingsCollection))
	s.mux.Handle("/api/v1/snapshots", s.protected(s.handleSnapshotsCollection))
	s.mux.Handle("/api/v1/snapshots/", s.protected(s.handleSnapshotItem))

	// Ingest, archive catalogue and schedules
	s.mux.Handle("/api/v1/ingest", s.protected(s.handleIngestCollection))
	s.mux.Handle("/api/v1/clips", s.protected(s.handleClipsCollection))
	s.mux.Handle("/api/v1/clips/", s.protected(s.handleClipItem))
	s.mux.Handle("/api/v1/schedules", s.protected(s.handleSchedulesCollection))
	s.mux.Handle("/api/v1/schedules/", s.protected(s.handleScheduleItem))

	// Motion detection events & stream
	s.mux.Handle("/api/v1/motion/events", s.protected(s.handleMotionEvents))
	s.mux.Handle("/api/v1/motion/events/stream", s.protected(s.handleMotionEventsStream))

	// Unified camera events timeline
	s.mux.Handle("/api/v1/timeline", s.protected(s.handleTimeline))

	// ----------------------------------------------------------------
	// Admin-only routes (token + admin role required)
	// ----------------------------------------------------------------
	s.mux.Handle("/api/v1/streams/import", s.adminOnly(s.handleImport))
	s.mux.Handle("/api/v1/streams/export", s.adminOnly(s.handleExport))
	s.mux.Handle("/api/v1/clips/batch/", s.adminOnly(s.handleClipsBatch))

	// Clip export & trimming (operator+)
	s.mux.Handle("/api/v1/export", s.protected(s.handleExportCollection))
	s.mux.Handle("/api/v1/export/", s.protected(s.handleExportItem))

	// Storage metrics & capacity projection (REC-05)
	s.mux.Handle("/api/v1/storage/stats", s.protected(s.handleStorageStats))
	s.mux.Handle("/api/v1/storage/purge", s.adminOnly(s.handleStoragePurge))
}

func (s *Server) handleStorageStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	stats, err := s.storageMetrics.GetGlobalStorageStats()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(stats)
}

func (s *Server) handleStoragePurge(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	clips, err := s.catalog.ListClips(catalog.FilterParams{})
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to list clips: %v", err), http.StatusInternalServerError)
		return
	}

	deletedClips := 0
	var bytesFreed int64

	for _, c := range clips {
		if c.Protected {
			continue
		}
		if s.recorder != nil && s.recorder.IsActiveFile(c.FilePath) {
			continue
		}
		size := c.SizeBytes
		if err := s.catalog.DeleteClip(c.ID); err == nil {
			deletedClips++
			bytesFreed += size
		}
	}

	var cleanupSummary storage.CleanupSummary
	if s.retentionWorker != nil {
		cleanupSummary, _ = s.retentionWorker.RunCleanup(r.Context())
		bytesFreed += cleanupSummary.BytesFreed
	}

	// Rescan catalog to sync memory state
	_ = s.catalog.ScanStorage()

	// Clean up snapshot log for files deleted on disk
	s.snapMu.Lock()
	var keptSnapshots []snapshotRecord
	for _, snap := range s.snapshotLog {
		if _, err := os.Stat(snap.FilePath); err == nil {
			keptSnapshots = append(keptSnapshots, snap)
		}
	}
	s.snapshotLog = keptSnapshots
	s.snapMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"deleted_clips":     deletedClips,
		"bytes_freed":       bytesFreed,
		"retention_summary": cleanupSummary,
	})
}

func (s *Server) handleStreamsCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		tag := r.URL.Query().Get("tag")
		var enabledFilter *bool
		if enabledStr := r.URL.Query().Get("enabled"); enabledStr != "" {
			b := enabledStr == "true" || enabledStr == "1"
			enabledFilter = &b
		}

		streams := s.store.List(tag, enabledFilter)
		sanitized := make([]store.StreamConfig, len(streams))
		for i, item := range streams {
			sanitized[i] = item.Sanitize()
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(sanitized)

	case http.MethodPost:
		var cfg store.StreamConfig
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
			return
		}

		created, err := s.store.Add(cfg)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		// Register default restream config in hub
		_ = s.restreamHub.RegisterRestream(restream.RestreamConfig{
			ID:       created.ID,
			StreamID: created.ID,
			Enabled:  true,
			Slug:     "/live/" + created.ID,
			Port:     8554,
		})

		s.ensureRestreams()
		s.syncIngest()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(created.Sanitize())

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleStreamItem(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/streams/")
	if path == "" {
		http.Error(w, "missing stream ID", http.StatusBadRequest)
		return
	}

	parts := strings.Split(path, "/")
	id := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	if action == "toggle" && r.Method == http.MethodPost {
		toggled, err := s.store.Toggle(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		s.syncIngest()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(toggled.Sanitize())
		return
	}

	if action == "recording" {
		s.handleRecording(w, r, id)
		return
	}

	if action == "snapshot" {
		s.handleSnapshot(w, r, id)
		return
	}

	if action == "live.mjpeg" {
		s.handleLiveStream(w, r, id)
		return
	}

	if len(parts) >= 2 && parts[1] == "motion" {
		if len(parts) == 3 && parts[2] == "config" {
			s.handleStreamMotionConfig(w, r, id)
			return
		}
		if len(parts) == 3 && parts[2] == "arm" {
			s.handleStreamMotionArm(w, r, id)
			return
		}
	}

	if action == "status" && r.Method == http.MethodGet {
		cfg, err := s.store.Get(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		status := "connected"
		if !cfg.Enabled {
			status = "disconnected"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"id":     cfg.ID,
			"status": status,
		})
		return
	}

	switch r.Method {
	case http.MethodGet:
		cfg, err := s.store.Get(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cfg.Sanitize())

	case http.MethodPut:
		var cfg store.StreamConfig
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			http.Error(w, "invalid JSON payload: "+err.Error(), http.StatusBadRequest)
			return
		}

		updated, err := s.store.Update(id, cfg)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.syncIngest()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(updated.Sanitize())

	case http.MethodDelete:
		purgeStorage := r.URL.Query().Get("purge_storage") == "true" || r.URL.Query().Get("purge_storage") == "1"
		err := s.store.Delete(id, purgeStorage)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		s.restreamHub.UnregisterRestream(id)
		s.motion.Arm(id, false)
		s.syncIngest()
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	contentType := r.Header.Get("Content-Type")
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read body", http.StatusBadRequest)
		return
	}

	var count int
	if strings.Contains(contentType, "yaml") || strings.HasSuffix(r.URL.Query().Get("format"), "yaml") {
		count, err = s.store.ImportYAML(body)
	} else if strings.Contains(contentType, "csv") || strings.HasSuffix(r.URL.Query().Get("format"), "csv") {
		count, err = s.store.ImportCSV(body)
	} else {
		count, err = s.store.ImportJSON(body)
	}

	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.ensureRestreams()
	s.syncIngest()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"imported_count": count,
		"message":        "streams imported successfully",
	})
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	formatParam := strings.ToLower(r.URL.Query().Get("format"))
	// SEC-01: Raw credentials are never exported via unauthenticated HTTP export.
	// All exports via this endpoint are sanitized.
	includeCredentials := false
	var data []byte
	var err error

	switch formatParam {
	case "yaml", "yml":
		w.Header().Set("Content-Type", "application/x-yaml")
		w.Header().Set("Content-Disposition", "attachment; filename=\"streams.yaml\"")
		data, err = s.store.ExportYAML(includeCredentials)
	case "csv":
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", "attachment; filename=\"streams.csv\"")
		data, err = s.store.ExportCSV(includeCredentials)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", "attachment; filename=\"streams.json\"")
		data, err = s.store.ExportJSON(includeCredentials)
	}

	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_, _ = w.Write(data)
}

func (s *Server) handleONVIFDiscover(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	devices, err := s.onvifService.Discover(r.Context())
	if err != nil {
		http.Error(w, "discovery failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(devices)
}

func (s *Server) handleRestreamsCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	restreams := s.restreamHub.ListRestreams()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(restreams)
}

func (s *Server) handleRestreamItem(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/restreams/")
	if path == "" {
		s.handleRestreamsCollection(w, r)
		return
	}

	parts := strings.Split(path, "/")
	streamID := parts[0]

	// Check if path is /api/v1/restreams/:id/clients or /api/v1/restreams/:id/clients/:client_id
	if len(parts) >= 2 && parts[1] == "clients" {
		if len(parts) == 3 && r.Method == http.MethodDelete {
			clientID := parts[2]
			err := s.restreamHub.DisconnectClient(streamID, clientID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if r.Method == http.MethodGet {
			st, err := s.restreamHub.GetStatus(streamID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(st.ActiveClients)
			return
		}
	}

	if r.Method == http.MethodGet {
		st, err := s.restreamHub.GetStatus(streamID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(st)
		return
	}

	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func (s *Server) handleValidateConflict(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Slug     string `json:"slug"`
		Port     int    `json:"port"`
		StreamID string `json:"stream_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}

	err := s.restreamHub.ValidateConflict(req.Slug, req.Port, req.StreamID)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"conflict": true,
			"error":    err.Error(),
		})
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"conflict": false,
		"message":  "slug path and port are available",
	})
}

func (s *Server) handleLiveSlug(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimPrefix(r.URL.Path, "/live/")
	if target == "" {
		http.Error(w, "missing stream ID or slug", http.StatusBadRequest)
		return
	}

	// First try matching directly by stream ID
	if _, err := s.store.Get(target); err == nil {
		s.handleLiveStream(w, r, target)
		return
	}

	// Try matching by registered restream slug
	for _, cfg := range s.store.List("", nil) {
		st, err := s.restreamHub.GetStatus(cfg.ID)
		if err == nil {
			slugTrim := strings.TrimPrefix(st.Slug, "/live/")
			if slugTrim == target || st.Slug == "/live/"+target || st.Slug == "/"+target {
				s.handleLiveStream(w, r, cfg.ID)
				return
			}
		}
	}

	http.Error(w, "stream not found", http.StatusNotFound)
}

// --------------------------------------------------------------------------
// Authentication handlers
// --------------------------------------------------------------------------

// handleLogin validates credentials and returns a signed token.
//
//	POST /api/v1/auth/login
//	Body: {"username": "admin", "password": "cerberus123"}
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var creds struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&creds); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	ip := r.RemoteAddr

	token, err := s.authMgr.Login(creds.Username, creds.Password)
	if err != nil {
		audit.Log(audit.Entry{
			Actor:    creds.Username,
			Action:   audit.ActionLoginFailed,
			RemoteIP: ip,
			Success:  false,
			Detail:   "invalid credentials",
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid username or password"})
		return
	}

	audit.Log(audit.Entry{
		Actor:    creds.Username,
		Action:   audit.ActionLogin,
		RemoteIP: ip,
		Success:  true,
	})

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
}

// handleLogout is a client-side-driven logout: the backend just acks. A real
// token blacklist can be introduced when needed (Phase 4+).
//
//	POST /api/v1/auth/logout
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Best-effort: record who is logging out from their token if present.
	claims := auth.ClaimsFromContext(r.Context())
	actor := "anonymous"
	if claims != nil {
		actor = claims.Username
	}
	audit.Log(audit.Entry{
		Actor:    actor,
		Action:   audit.ActionLogout,
		RemoteIP: r.RemoteAddr,
		Success:  true,
	})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"message": "logged out"})
}

// handleMe returns the identity embedded in the bearer token.
//
//	GET /api/v1/auth/me   (requires valid token)
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Validate the token ourselves so this endpoint works without the middleware.
	token := ""
	if hdr := r.Header.Get("Authorization"); hdr != "" {
		parts := strings.SplitN(hdr, " ", 2)
		if len(parts) == 2 {
			token = strings.TrimSpace(parts[1])
		}
	}
	if token == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "not authenticated"})
		return
	}
	claims, err := s.authMgr.Validate(token)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"username":   claims.Username,
		"role":       string(claims.Role),
		"expires_at": claims.ExpiresAt.Unix(),
	})
}
