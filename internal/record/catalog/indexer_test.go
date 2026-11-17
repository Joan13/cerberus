package catalog

import (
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
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatalf("failed to write test file %s: %v", path, err)
	}
	if !modTime.IsZero() {
		_ = os.Chtimes(path, modTime, modTime)
	}
	return path
}

func TestCatalogIndexer_RegisterAndScan(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "catalog_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	t1 := time.Date(2026, 8, 31, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 8, 31, 12, 0, 0, 0, time.UTC)

	f1 := createTestFile(t, filepath.Join(tempDir, "cam1"), "cam1_20260831_100000_manual.mp4", 1024, t1)
	f2 := createTestFile(t, filepath.Join(tempDir, "cam1"), "cam1_20260831_120000_snapshot.jpg", 512, t2)

	indexer := NewCatalogIndexer(tempDir)
	if err := indexer.ScanStorage(); err != nil {
		t.Fatalf("ScanStorage failed: %v", err)
	}

	clips, err := indexer.ListClips(FilterParams{})
	if err != nil {
		t.Fatalf("ListClips failed: %v", err)
	}

	if len(clips) != 2 {
		t.Fatalf("expected 2 clips indexed, got %d", len(clips))
	}

	// Test direct registration of continuous clip
	f3 := createTestFile(t, filepath.Join(tempDir, "cam2"), "cam2_20260831_140000_continuous.h264", 2048, t2)
	registered, err := indexer.RegisterClip(f3)
	if err != nil {
		t.Fatalf("RegisterClip failed: %v", err)
	}

	if registered.StreamID != "cam2" || registered.Type != TypeContinuous {
		t.Errorf("unexpected clip metadata: %+v", registered)
	}

	// Test direct registration of scheduled clip
	f4 := createTestFile(t, filepath.Join(tempDir, "cam3"), "cam3_20260831_150000_scheduled.h264", 2048, t2)
	regSched, err := indexer.RegisterClip(f4)
	if err != nil {
		t.Fatalf("RegisterClip scheduled failed: %v", err)
	}

	if regSched.StreamID != "cam3" || regSched.Type != TypeScheduled {
		t.Errorf("expected TypeScheduled for scheduled clip, got %+v", regSched)
	}

	if _, err := indexer.GetClip(registered.ID); err != nil {
		t.Errorf("GetClip failed for newly registered clip: %v", err)
	}

	_ = f1
	_ = f2
}

func TestCatalogIndexer_ListAndFilter(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "catalog_filter_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	t1 := time.Date(2026, 8, 31, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 8, 31, 14, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)

	_ = createTestFile(t, tempDir, "cam1_20260831_100000_manual.mp4", 100, t1)
	_ = createTestFile(t, tempDir, "cam1_20260831_140000_snapshot.jpg", 100, t2)
	_ = createTestFile(t, tempDir, "cam2_20260901_100000_continuous.mp4", 100, t3)

	indexer := NewCatalogIndexer(tempDir)
	_ = indexer.ScanStorage()

	// Filter by StreamID
	cam1Clips, err := indexer.ListClips(FilterParams{StreamID: "cam1"})
	if err != nil || len(cam1Clips) != 2 {
		t.Errorf("expected 2 clips for cam1, got %d", len(cam1Clips))
	}

	// Filter by Type
	snapshotClips, err := indexer.ListClips(FilterParams{Type: TypeSnapshot})
	if err != nil || len(snapshotClips) != 1 {
		t.Errorf("expected 1 snapshot clip, got %d", len(snapshotClips))
	}

	// Filter by Date Range
	rangeClips, err := indexer.ListClips(FilterParams{
		StartDate: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil || len(rangeClips) != 1 {
		t.Errorf("expected 1 clip in date range, got %d", len(rangeClips))
	}
}

func TestCatalogIndexer_DeleteClip(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "catalog_delete_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	f1 := createTestFile(t, tempDir, "cam1_20260831_100000_manual.mp4", 500, time.Now().UTC())

	indexer := NewCatalogIndexer(tempDir)
	clip, err := indexer.RegisterClip(f1)
	if err != nil {
		t.Fatalf("RegisterClip failed: %v", err)
	}

	if err := indexer.DeleteClip(clip.ID); err != nil {
		t.Fatalf("DeleteClip failed: %v", err)
	}

	if _, err := indexer.GetClip(clip.ID); err != ErrClipNotFound {
		t.Errorf("expected ErrClipNotFound after deletion, got %v", err)
	}

	if _, err := os.Stat(f1); !os.IsNotExist(err) {
		t.Errorf("expected clip file %s to be deleted from disk", f1)
	}
}

func TestCatalogIndexer_MetadataAndProtection(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "catalog_meta_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	f1 := createTestFile(t, tempDir, "cam1_20260831_100000_manual.mp4", 500, time.Now().UTC())

	indexer := NewCatalogIndexer(tempDir)
	clip, err := indexer.RegisterClip(f1)
	if err != nil {
		t.Fatalf("RegisterClip failed: %v", err)
	}

	if indexer.IsProtected(f1) {
		t.Error("new clip should not be protected by default")
	}

	name := "Suspect Vehicle Entry"
	isProtected := true
	notes := "Red sedan entered gate without badge"
	tags := []string{"security", "gate", "vehicle"}

	updated, err := indexer.UpdateClip(clip.ID, ClipUpdate{
		Name:      &name,
		Protected: &isProtected,
		Notes:     &notes,
		Tags:      &tags,
	})
	if err != nil {
		t.Fatalf("UpdateClip failed: %v", err)
	}

	if updated.Name != name || !updated.Protected || updated.Notes != notes || len(updated.Tags) != 3 {
		t.Errorf("unexpected updated clip: %+v", updated)
	}

	if !indexer.IsProtected(f1) {
		t.Error("clip should now be protected")
	}

	// Filter by search
	matched, err := indexer.ListClips(FilterParams{Search: "vehicle"})
	if err != nil || len(matched) != 1 {
		t.Errorf("expected 1 match for search 'vehicle', got %d", len(matched))
	}

	// Filter by protected
	protTrue := true
	protClips, err := indexer.ListClips(FilterParams{Protected: &protTrue})
	if err != nil || len(protClips) != 1 {
		t.Errorf("expected 1 protected clip, got %d", len(protClips))
	}
	protFalse := false
	unprotClips, err := indexer.ListClips(FilterParams{Protected: &protFalse})
	if err != nil || len(unprotClips) != 0 {
		t.Errorf("expected 0 unprotected clips, got %d", len(unprotClips))
	}

	// Test persistence reload
	indexer2 := NewCatalogIndexer(tempDir)
	if err := indexer2.ScanStorage(); err != nil {
		t.Fatalf("ScanStorage failed on reloaded indexer: %v", err)
	}
	reloaded, err := indexer2.GetClip(clip.ID)
	if err != nil {
		t.Fatalf("GetClip failed on reloaded indexer: %v", err)
	}
	if reloaded.Name != name || !reloaded.Protected || reloaded.Notes != notes {
		t.Errorf("persisted metadata did not survive reload: %+v", reloaded)
	}
}

func TestCatalogIndexer_SessionMetaSidecar(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "catalog_sidecar_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	t2 := time.Date(2026, 9, 17, 10, 0, 15, 750000000, time.UTC)

	// Create media file
	f1 := createTestFile(t, tempDir, "cam-acc_20260917_100005_manual.mjpeg", 1024, t2)

	// Create sidecar .meta.json with exact millisecond duration (10,500ms)
	metaJSON := `{
  "stream_id": "cam-acc",
  "mode": "manual",
  "codec": "mjpeg",
  "start_time": "2026-09-17T10:00:05.250Z",
  "end_time": "2026-09-17T10:00:15.750Z",
  "duration_ms": 10500,
  "packet_count": 210,
  "fps": 20.0
}`
	if err := os.WriteFile(f1+".meta.json", []byte(metaJSON), 0644); err != nil {
		t.Fatalf("failed to write meta.json: %v", err)
	}

	indexer := NewCatalogIndexer(tempDir)
	clip, err := indexer.RegisterClip(f1)
	if err != nil {
		t.Fatalf("RegisterClip failed: %v", err)
	}

	expectedDur := 10500 * time.Millisecond
	if clip.Duration != expectedDur {
		t.Errorf("expected Duration %v from sidecar, got %v", expectedDur, clip.Duration)
	}
	if clip.StreamID != "cam-acc" {
		t.Errorf("expected StreamID 'cam-acc', got '%s'", clip.StreamID)
	}

	// Ensure .meta.json is not indexed as an independent clip in ScanStorage
	if err := indexer.ScanStorage(); err != nil {
		t.Fatalf("ScanStorage failed: %v", err)
	}
	clips, _ := indexer.ListClips(FilterParams{})
	if len(clips) != 1 {
		t.Errorf("expected only 1 media clip indexed, got %d", len(clips))
	}
	if clip.DurationSeconds != 10.5 {
		t.Errorf("expected DurationSeconds 10.5 from sidecar, got %v", clip.DurationSeconds)
	}
}

func TestCatalogIndexer_DurationSecondsAccuracy(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "catalog_dur_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	f1 := createTestFile(t, tempDir, "cam1_20260831_100000_manual.mp4", 1024, time.Now())
	metaJSON := `{
  "stream_id": "cam1",
  "start_time": "2026-08-31T10:00:00Z",
  "end_time": "2026-08-31T10:00:05.500Z",
  "duration_ms": 5500
}`
	_ = os.WriteFile(f1+".meta.json", []byte(metaJSON), 0644)

	indexer := NewCatalogIndexer(tempDir)
	clip, err := indexer.RegisterClip(f1)
	if err != nil {
		t.Fatalf("RegisterClip failed: %v", err)
	}

	if clip.DurationSeconds != 5.5 {
		t.Errorf("expected DurationSeconds 5.5, got %v", clip.DurationSeconds)
	}
}


