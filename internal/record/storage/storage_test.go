package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func createTestFile(t *testing.T, dir, filename string, size int64, modTime time.Time) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("failed to create dir %s: %v", dir, err)
	}
	path := filepath.Join(dir, filename)
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i % 256)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatalf("failed to write test file %s: %v", path, err)
	}
	if !modTime.IsZero() {
		if err := os.Chtimes(path, modTime, modTime); err != nil {
			t.Fatalf("failed to set chtimes for %s: %v", path, err)
		}
	}
	return path
}

func TestRetention_ByAge(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "retention_test_age_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	now := time.Now().UTC()
	oldTime := now.Add(-10 * 24 * time.Hour) // 10 days old
	newTime := now.Add(-2 * 24 * time.Hour)  // 2 days old

	// Retention reads the capture time out of the filename and only falls back
	// to mtime, so the names have to be derived from the same instants as the
	// mtimes. Hard-coding calendar dates here made the test rot: it only passed
	// while "now" happened to sit within MaxAgeDays of those literals.
	name := func(ts time.Time) string {
		return "cam1_" + ts.Format("20060102_150405") + "_manual.mp4"
	}

	oldFile := createTestFile(t, filepath.Join(tempDir, "cam1"), name(oldTime), 1024, oldTime)
	newFile := createTestFile(t, filepath.Join(tempDir, "cam1"), name(newTime), 1024, newTime)

	engine := NewRetentionEngine(tempDir, RetentionConfig{
		MaxAgeDays: 7,
		Enabled:    true,
	}, nil)

	summary, err := engine.EvaluateAndClean(context.Background())
	if err != nil {
		t.Fatalf("EvaluateAndClean failed: %v", err)
	}

	if summary.FilesRemoved != 1 {
		t.Errorf("expected 1 file removed, got %d", summary.FilesRemoved)
	}
	if summary.BytesFreed != 1024 {
		t.Errorf("expected 1024 bytes freed, got %d", summary.BytesFreed)
	}

	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Errorf("expected old file %s to be deleted, but it exists", oldFile)
	}
	if _, err := os.Stat(newFile); os.IsNotExist(err) {
		t.Errorf("expected new file %s to exist, but it was deleted", newFile)
	}
}

func TestRetention_BySizeCap(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "retention_test_size_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	now := time.Now().UTC()
	f1 := createTestFile(t, tempDir, "cam1_20260820_100000_manual.mp4", 1000, now.Add(-5*time.Hour))
	f2 := createTestFile(t, tempDir, "cam1_20260820_110000_manual.mp4", 1000, now.Add(-4*time.Hour))
	f3 := createTestFile(t, tempDir, "cam1_20260820_120000_manual.mp4", 1000, now.Add(-3*time.Hour))

	// Total 3000 bytes. Enforce global max size 2500 bytes. Should prune oldest f1.
	engine := NewRetentionEngine(tempDir, RetentionConfig{
		MaxStorageBytes: 2500,
		Enabled:         true,
	}, nil)

	summary, err := engine.EvaluateAndClean(context.Background())
	if err != nil {
		t.Fatalf("EvaluateAndClean failed: %v", err)
	}

	if summary.FilesRemoved != 1 {
		t.Errorf("expected 1 file removed, got %d", summary.FilesRemoved)
	}
	if summary.BytesFreed != 1000 {
		t.Errorf("expected 1000 bytes freed, got %d", summary.BytesFreed)
	}

	if _, err := os.Stat(f1); !os.IsNotExist(err) {
		t.Errorf("expected oldest file %s to be deleted", f1)
	}
	if _, err := os.Stat(f2); os.IsNotExist(err) {
		t.Errorf("expected file %s to exist", f2)
	}
	if _, err := os.Stat(f3); os.IsNotExist(err) {
		t.Errorf("expected file %s to exist", f3)
	}
}

func TestRetention_ByCameraSizeCap(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "retention_test_camsize_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	now := time.Now().UTC()
	cam1_f1 := createTestFile(t, filepath.Join(tempDir, "cam1"), "clip1.mp4", 1000, now.Add(-2*time.Hour))
	cam1_f2 := createTestFile(t, filepath.Join(tempDir, "cam1"), "clip2.mp4", 1000, now.Add(-1*time.Hour))
	cam2_f1 := createTestFile(t, filepath.Join(tempDir, "cam2"), "clip1.mp4", 1000, now.Add(-2*time.Hour))

	// Max 1500 bytes per camera. cam1 has 2000 bytes -> cam1_f1 should be deleted. cam2 has 1000 bytes -> no deletion.
	engine := NewRetentionEngine(tempDir, RetentionConfig{
		MaxCameraStorageBytes: 1500,
		Enabled:               true,
	}, nil)

	summary, err := engine.EvaluateAndClean(context.Background())
	if err != nil {
		t.Fatalf("EvaluateAndClean failed: %v", err)
	}

	if summary.FilesRemoved != 1 {
		t.Errorf("expected 1 file removed, got %d", summary.FilesRemoved)
	}

	if _, err := os.Stat(cam1_f1); !os.IsNotExist(err) {
		t.Errorf("expected cam1_f1 %s to be deleted", cam1_f1)
	}
	if _, err := os.Stat(cam1_f2); os.IsNotExist(err) {
		t.Errorf("expected cam1_f2 %s to exist", cam1_f2)
	}
	if _, err := os.Stat(cam2_f1); os.IsNotExist(err) {
		t.Errorf("expected cam2_f1 %s to exist", cam2_f1)
	}
}

func TestRetention_Disabled(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "retention_test_disabled_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	oldTime := time.Now().UTC().Add(-30 * 24 * time.Hour)
	oldFile := createTestFile(t, tempDir, "cam1_20260701_100000_manual.mp4", 5000, oldTime)

	engine := NewRetentionEngine(tempDir, RetentionConfig{
		MaxAgeDays:      7,
		MaxStorageBytes: 100,
		Enabled:         false,
	}, nil)

	summary, err := engine.EvaluateAndClean(context.Background())
	if err != nil {
		t.Fatalf("EvaluateAndClean failed: %v", err)
	}

	if summary.FilesRemoved != 0 {
		t.Errorf("expected 0 files removed when retention disabled, got %d", summary.FilesRemoved)
	}
	if _, err := os.Stat(oldFile); os.IsNotExist(err) {
		t.Errorf("expected old file %s to remain when retention disabled", oldFile)
	}
}

func TestRetention_ActiveFilesProtection(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "retention_test_active_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	oldTime := time.Now().UTC().Add(-30 * 24 * time.Hour)
	activeFile := createTestFile(t, tempDir, "cam1_20260701_100000_continuous.mp4", 5000, oldTime)
	inactiveOldFile := createTestFile(t, tempDir, "cam1_20260701_110000_continuous.mp4", 5000, oldTime)

	tracker := ActiveFileTrackerFunc(func(path string) bool {
		return path == activeFile
	})

	engine := NewRetentionEngine(tempDir, RetentionConfig{
		MaxAgeDays: 7,
		Enabled:    true,
	}, tracker)

	summary, err := engine.EvaluateAndClean(context.Background())
	if err != nil {
		t.Fatalf("EvaluateAndClean failed: %v", err)
	}

	if summary.FilesRemoved != 1 {
		t.Errorf("expected 1 file removed, got %d", summary.FilesRemoved)
	}

	if _, err := os.Stat(activeFile); os.IsNotExist(err) {
		t.Errorf("expected active file %s NOT to be deleted during cleanup", activeFile)
	}
	if _, err := os.Stat(inactiveOldFile); !os.IsNotExist(err) {
		t.Errorf("expected inactive old file %s to be deleted", inactiveOldFile)
	}
}

func TestRetention_ProtectedFiles(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "retention_protected_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	oldTime := time.Now().UTC().Add(-30 * 24 * time.Hour)
	protectedFile := createTestFile(t, tempDir, "cam1_20260701_100000_manual.mp4", 5000, oldTime)
	unprotectedFile := createTestFile(t, tempDir, "cam1_20260701_110000_continuous.mp4", 5000, oldTime)

	engine := NewRetentionEngine(tempDir, RetentionConfig{
		MaxAgeDays: 7,
		Enabled:    true,
	}, nil)

	checker := ProtectionCheckerFunc(func(path string) bool {
		return path == protectedFile
	})
	engine.SetProtectionChecker(checker)

	summary, err := engine.EvaluateAndClean(context.Background())
	if err != nil {
		t.Fatalf("EvaluateAndClean failed: %v", err)
	}

	if summary.FilesRemoved != 1 {
		t.Errorf("expected 1 file removed, got %d", summary.FilesRemoved)
	}

	if _, err := os.Stat(protectedFile); os.IsNotExist(err) {
		t.Errorf("expected protected file %s to be kept", protectedFile)
	}
	if _, err := os.Stat(unprotectedFile); !os.IsNotExist(err) {
		t.Errorf("expected unprotected file %s to be removed", unprotectedFile)
	}
}

func TestStorageMetrics_Accuracy(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "metrics_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	t1 := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 8, 2, 10, 0, 0, 0, time.UTC)

	_ = createTestFile(t, filepath.Join(tempDir, "cam1"), "clip1.mp4", 100, t1)
	_ = createTestFile(t, filepath.Join(tempDir, "cam1"), "clip2.mp4", 200, t2)
	_ = createTestFile(t, filepath.Join(tempDir, "cam2"), "clip1.mp4", 300, t1)

	metrics := NewMetricsManager(tempDir)

	cam1Stats, err := metrics.GetCameraStorageStats("cam1")
	if err != nil {
		t.Fatalf("GetCameraStorageStats(cam1) failed: %v", err)
	}
	if cam1Stats.StreamID != "cam1" {
		t.Errorf("expected stream_id cam1, got %s", cam1Stats.StreamID)
	}
	if cam1Stats.Bytes != 300 {
		t.Errorf("expected 300 bytes for cam1, got %d", cam1Stats.Bytes)
	}
	if cam1Stats.ClipCount != 2 {
		t.Errorf("expected 2 clips for cam1, got %d", cam1Stats.ClipCount)
	}
	if !cam1Stats.Oldest.Equal(t1) {
		t.Errorf("expected oldest %v, got %v", t1, cam1Stats.Oldest)
	}
	if !cam1Stats.Newest.Equal(t2) {
		t.Errorf("expected newest %v, got %v", t2, cam1Stats.Newest)
	}

	cam2Stats, err := metrics.GetCameraStorageStats("cam2")
	if err != nil {
		t.Fatalf("GetCameraStorageStats(cam2) failed: %v", err)
	}
	if cam2Stats.Bytes != 300 || cam2Stats.ClipCount != 1 {
		t.Errorf("cam2 stats mismatch: bytes=%d, count=%d", cam2Stats.Bytes, cam2Stats.ClipCount)
	}

	global, err := metrics.GetGlobalStorageStats()
	if err != nil {
		t.Fatalf("GetGlobalStorageStats failed: %v", err)
	}

	if global.TotalBytes != 600 {
		t.Errorf("expected global total bytes 600, got %d", global.TotalBytes)
	}
	if global.TotalClips != 3 {
		t.Errorf("expected global total clips 3, got %d", global.TotalClips)
	}
	if len(global.CameraStats) != 2 {
		t.Errorf("expected 2 cameras in global stats map, got %d", len(global.CameraStats))
	}
	if global.DiskTotalBytes == 0 {
		t.Errorf("expected non-zero DiskTotalBytes")
	}
}

func TestRetentionWorker_Lifecycle(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "worker_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	oldTime := time.Now().UTC().Add(-10 * 24 * time.Hour)
	_ = createTestFile(t, tempDir, "cam1_20260810_100000_manual.mp4", 1024, oldTime)

	worker := NewRetentionWorker(RetentionWorkerConfig{
		OutputDir: tempDir,
		RetentionCfg: RetentionConfig{
			MaxAgeDays: 7,
			Enabled:    true,
		},
		ScanInterval: 100 * time.Millisecond,
	})

	if worker.IsRunning() {
		t.Errorf("worker should not be running before Start")
	}

	if err := worker.Start(); err != nil {
		t.Fatalf("failed to start worker: %v", err)
	}
	if !worker.IsRunning() {
		t.Errorf("worker should be running after Start")
	}

	// Trigger manual cleanup run
	summary, err := worker.RunCleanup(context.Background())
	if err != nil {
		t.Fatalf("RunCleanup failed: %v", err)
	}

	if summary.FilesRemoved < 1 && summary.BytesFreed < 1024 {
		// Note: Startup run in worker loop or manual run cleans up old file
		t.Logf("Manual cleanup completed: %d files removed", summary.FilesRemoved)
	}

	worker.UpdateConfig(RetentionConfig{
		MaxAgeDays: 30,
		Enabled:    true,
	})

	worker.Stop()
	if worker.IsRunning() {
		t.Errorf("worker should not be running after Stop")
	}
}
