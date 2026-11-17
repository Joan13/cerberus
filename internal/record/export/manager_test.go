package export

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cerberus/internal/record/catalog"
)

type mockCatalog struct {
	clips map[string]catalog.Clip
}

func (m *mockCatalog) GetClip(id string) (catalog.Clip, error) {
	if c, ok := m.clips[id]; ok {
		return c, nil
	}
	return catalog.Clip{}, catalog.ErrClipNotFound
}

func (m *mockCatalog) ListClips(filter catalog.FilterParams) ([]catalog.Clip, error) {
	out := make([]catalog.Clip, 0, len(m.clips))
	for _, c := range m.clips {
		if filter.StreamID == "" || c.StreamID == filter.StreamID {
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *mockCatalog) RegisterClip(filePath string) (catalog.Clip, error) {
	return catalog.Clip{
		ID:       "registered-1",
		FilePath: filePath,
	}, nil
}

func (m *mockCatalog) ScanStorage() error {
	return nil
}

func TestExportManager_Validation(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "export-test-*")
	if err != nil {
		t.Fatalf("failed to create tmp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	mgr, err := NewExportManager(tmpDir, &mockCatalog{clips: make(map[string]catalog.Clip)})
	if err != nil {
		t.Fatalf("failed to create manager: %v", err)
	}

	now := time.Now()

	// Invalid time range
	err = mgr.Validate(&ExportRequest{
		StartTime: now,
		EndTime:   now.Add(-1 * time.Minute),
	})
	if err != ErrInvalidTimeRange {
		t.Errorf("expected ErrInvalidTimeRange, got %v", err)
	}

	// Invalid format
	err = mgr.Validate(&ExportRequest{
		StartTime: now,
		EndTime:   now.Add(1 * time.Minute),
		Format:    "avi",
	})
	if err != ErrUnsupportedFormat {
		t.Errorf("expected ErrUnsupportedFormat, got %v", err)
	}

	// Invalid codec for reencode
	err = mgr.Validate(&ExportRequest{
		StartTime: now,
		EndTime:   now.Add(1 * time.Minute),
		Format:    FormatMP4,
		Mode:      ModeReencode,
		Codec:     "vp9",
	})
	if err != ErrUnsupportedCodec {
		t.Errorf("expected ErrUnsupportedCodec, got %v", err)
	}

	// Valid request defaults
	validReq := ExportRequest{
		StartTime: now,
		EndTime:   now.Add(1 * time.Minute),
	}
	if err := mgr.Validate(&validReq); err != nil {
		t.Errorf("expected valid request, got %v", err)
	}
	if validReq.Format != FormatMP4 {
		t.Errorf("expected default format MP4, got %s", validReq.Format)
	}
	if validReq.Mode != ModeCopy {
		t.Errorf("expected default mode copy, got %s", validReq.Mode)
	}
}

func TestExportManager_CreateJob_MissingSource(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "export-test-create-*")
	if err != nil {
		t.Fatalf("failed to create tmp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	mgr, err := NewExportManager(tmpDir, &mockCatalog{clips: make(map[string]catalog.Clip)})
	if err != nil {
		t.Fatalf("failed to create manager: %v", err)
	}

	now := time.Now()
	job, err := mgr.CreateJob(ExportRequest{
		StreamID:  "cam-1",
		StartTime: now,
		EndTime:   now.Add(30 * time.Second),
		Format:    FormatMP4,
		Mode:      ModeCopy,
	})
	if err != nil {
		t.Fatalf("CreateJob failed: %v", err)
	}

	if job.ID == "" {
		t.Error("job ID should not be empty")
	}

	// Wait for job to finish: it should fail cleanly because no source recording exists
	var fetched *ExportJob
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		fetched, _ = mgr.GetJob(job.ID)
		if fetched != nil && (fetched.Status == StatusCompleted || fetched.Status == StatusFailed) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	if fetched == nil {
		t.Fatalf("job %s not found", job.ID)
	}

	if fetched.Status != StatusFailed {
		t.Errorf("expected status failed when source recording is missing, got %s", fetched.Status)
	}
	if fetched.Error == "" {
		t.Error("expected non-empty error message on failed job")
	}

	list := mgr.ListJobs("cam-1")
	if len(list) != 1 {
		t.Errorf("expected 1 job in list, got %d", len(list))
	}
}

func TestExportManager_CreateJob_WithSource(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "export-test-source-*")
	if err != nil {
		t.Fatalf("failed to create tmp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	streamID := "cam-real"
	now := time.Now().UTC().Truncate(time.Second)
	fileName := fmt.Sprintf("%s_%s_manual.mjpeg", streamID, now.Format("20060102_150405"))
	recPath := filepath.Join(tmpDir, fileName)
	if err := os.WriteFile(recPath, []byte("valid-recording-data"), 0o644); err != nil {
		t.Fatalf("failed to write rec file: %v", err)
	}

	mgr, err := NewExportManager(tmpDir, &mockCatalog{clips: make(map[string]catalog.Clip)})
	if err != nil {
		t.Fatalf("failed to create manager: %v", err)
	}

	job, err := mgr.CreateJob(ExportRequest{
		StreamID:  streamID,
		StartTime: now,
		EndTime:   now.Add(10 * time.Second),
		Format:    FormatMP4,
		Mode:      ModeCopy,
	})
	if err != nil {
		t.Fatalf("CreateJob failed: %v", err)
	}

	var fetched *ExportJob
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		fetched, _ = mgr.GetJob(job.ID)
		if fetched != nil && (fetched.Status == StatusCompleted || fetched.Status == StatusFailed) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	if fetched == nil {
		t.Fatalf("job %s not found", job.ID)
	}

	if fetched.Status != StatusCompleted {
		t.Fatalf("expected status completed, got %s (err: %s)", fetched.Status, fetched.Error)
	}
	if fetched.Progress != 100 {
		t.Errorf("expected progress 100, got %d", fetched.Progress)
	}
	if fetched.SizeBytes <= 0 {
		t.Errorf("expected non-zero size bytes, got %d", fetched.SizeBytes)
	}
}

func TestExportManager_ResolveSourceFile(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "export-resolve-*")
	if err != nil {
		t.Fatalf("failed to create tmp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create dummy recording file on disk
	streamID := "test-cam-123"
	fileName := fmt.Sprintf("%s_20260910_120000_manual.mjpeg", streamID)
	recPath := filepath.Join(tmpDir, fileName)
	if err := os.WriteFile(recPath, []byte("fake-jpeg-data"), 0o644); err != nil {
		t.Fatalf("failed to create rec file: %v", err)
	}

	mgr, err := NewExportManager(tmpDir, &mockCatalog{clips: make(map[string]catalog.Clip)})
	if err != nil {
		t.Fatalf("failed to create manager: %v", err)
	}

	startTime, _ := time.ParseInLocation("20060102_150405", "20260910_120030", time.UTC)
	endTime := startTime.Add(10 * time.Second)

	job := &ExportJob{
		ID:        "job-test",
		StreamID:  streamID,
		StartTime: startTime,
		EndTime:   endTime,
	}

	foundPath, offset, err := mgr.resolveSourceFile(job)
	if err != nil {
		t.Fatalf("resolveSourceFile failed: %v", err)
	}
	if foundPath != recPath {
		t.Errorf("expected foundPath %s, got %s", recPath, foundPath)
	}
	if offset != 30.0 {
		t.Errorf("expected offset 30s, got %f", offset)
	}
}

func TestBuildFFmpegArgs_FramerateInjection(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "export-fps-test-*")
	if err != nil {
		t.Fatalf("failed to create tmp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	mjpegPath := filepath.Join(tmpDir, "cam_test.mjpeg")
	_ = os.WriteFile(mjpegPath, []byte("fake-mjpeg"), 0o644)
	metaJSON := `{"stream_id":"cam_test","fps":15.0}`
	_ = os.WriteFile(mjpegPath+".meta.json", []byte(metaJSON), 0o644)

	job := &ExportJob{
		ID:         "job-fps",
		StreamID:   "cam_test",
		OutputPath: filepath.Join(tmpDir, "out.mp4"),
		Format:     FormatMP4,
		Mode:       ModeCopy,
	}

	args := buildFFmpegArgs(mjpegPath, 0, 10, job, false)

	framerateIdx := -1
	inputIdx := -1
	for i, a := range args {
		if a == "-framerate" {
			framerateIdx = i
		}
		if a == "-i" {
			inputIdx = i
		}
	}

	if framerateIdx == -1 {
		t.Errorf("expected -framerate in args, got: %v", args)
	}
	if inputIdx == -1 || framerateIdx >= inputIdx {
		t.Errorf("expected -framerate before -i, got framerateIdx=%d, inputIdx=%d", framerateIdx, inputIdx)
	}

	hasGenpts := false
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-fflags" && args[i+1] == "+genpts" {
			hasGenpts = true
			break
		}
	}
	if !hasGenpts {
		t.Errorf("expected -fflags +genpts in args, got: %v", args)
	}
}

