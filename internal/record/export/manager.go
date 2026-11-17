package export

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"cerberus/internal/record/catalog"
	"cerberus/internal/record/engine"
)

var (
	ErrInvalidTimeRange  = errors.New("end_time must be strictly after start_time")
	ErrUnsupportedFormat = errors.New("unsupported export format (supported: mp4, mkv)")
	ErrUnsupportedCodec  = errors.New("unsupported export codec (supported: h264, h265)")
	ErrJobNotFound       = errors.New("export job not found")
)

type CatalogProvider interface {
	GetClip(id string) (catalog.Clip, error)
	ListClips(filter catalog.FilterParams) ([]catalog.Clip, error)
	RegisterClip(filePath string) (catalog.Clip, error)
	ScanStorage() error
}

type ExportManager struct {
	mu        sync.RWMutex
	outputDir string
	urlPrefix string
	catalog   CatalogProvider
	jobs      map[string]*ExportJob
}

func NewExportManager(outputDir string, cat CatalogProvider, urlPrefix ...string) (*ExportManager, error) {
	prefix := "/api/v1/export/"
	if len(urlPrefix) > 0 && urlPrefix[0] != "" {
		prefix = urlPrefix[0]
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}

	exportDir := filepath.Join(outputDir, "exports")
	if err := os.MkdirAll(exportDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create export directory: %w", err)
	}

	return &ExportManager{
		outputDir: exportDir,
		urlPrefix: prefix,
		catalog:   cat,
		jobs:      make(map[string]*ExportJob),
	}, nil
}

func generateID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Validate checks request validity and compatibility.
func (m *ExportManager) Validate(req *ExportRequest) error {
	if req.EndTime.Before(req.StartTime) || req.EndTime.Equal(req.StartTime) {
		return ErrInvalidTimeRange
	}

	if req.Format == "" {
		req.Format = FormatMP4
	}
	if req.Format != FormatMP4 && req.Format != FormatMKV {
		return ErrUnsupportedFormat
	}

	if req.Mode == "" {
		req.Mode = ModeCopy
	}

	if req.Mode == ModeReencode {
		if req.Codec == "" {
			req.Codec = CodecH264
		}
		if req.Codec != CodecH264 && req.Codec != CodecH265 {
			return ErrUnsupportedCodec
		}
	}

	return nil
}

func (m *ExportManager) CreateJob(req ExportRequest) (*ExportJob, error) {
	if err := m.Validate(&req); err != nil {
		return nil, err
	}

	jobID := "exp-" + generateID()
	duration := req.EndTime.Sub(req.StartTime).Seconds()

	filename := fmt.Sprintf("%s_%s_%s.%s",
		req.StreamID,
		req.StartTime.UTC().Format("20060102_150405"),
		jobID,
		req.Format,
	)
	outPath := filepath.Join(m.outputDir, filename)

	job := &ExportJob{
		ID:          jobID,
		StreamID:    req.StreamID,
		ClipID:      req.ClipID,
		StartTime:   req.StartTime,
		EndTime:     req.EndTime,
		DurationSec: duration,
		Format:      req.Format,
		Mode:        req.Mode,
		Codec:       req.Codec,
		Quality:     req.Quality,
		BurnOverlay: req.BurnOverlay,
		OverlayText: req.OverlayText,
		Status:      StatusPending,
		Progress:    0,
		OutputPath:  outPath,
		DownloadURL: fmt.Sprintf("%s%s/download", m.urlPrefix, jobID),
		CreatedAt:   time.Now().UTC(),
	}

	m.mu.Lock()
	m.jobs[jobID] = job
	m.mu.Unlock()

	cpy := *job
	go m.runJob(job)
	return &cpy, nil
}

func (m *ExportManager) GetJob(id string) (*ExportJob, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	job, ok := m.jobs[id]
	if !ok {
		return nil, ErrJobNotFound
	}
	// return copy
	c := *job
	return &c, nil
}

func (m *ExportManager) ListJobs(streamID string) []*ExportJob {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]*ExportJob, 0, len(m.jobs))
	for _, j := range m.jobs {
		if streamID == "" || j.StreamID == streamID {
			c := *j
			out = append(out, &c)
		}
	}
	return out
}

// sourceSegment represents one recording file that overlaps the requested export window.
type sourceSegment struct {
	Path     string
	StartOff float64 // seconds into this file where content begins
	Duration float64 // seconds to read from this file
}

// resolveSourceSegments returns all recording segments that overlap [job.StartTime, job.EndTime],
// sorted by start time. Returns at least one segment or an error. (CLIP-01)
func (m *ExportManager) resolveSourceSegments(job *ExportJob) ([]sourceSegment, error) {
	var segments []sourceSegment

	// Helper: add a segment from a catalog clip
	addClip := func(filePath string, clipStart, clipEnd time.Time) {
		if _, statErr := os.Stat(filePath); statErr != nil {
			return
		}
		if !clipStart.Before(job.EndTime) || !clipEnd.After(job.StartTime) {
			return // no overlap
		}
		off := job.StartTime.Sub(clipStart).Seconds()
		if off < 0 {
			off = 0
		}
		// Duration within this segment = min(job.EndTime, clipEnd) - max(job.StartTime, clipStart)
		effStart := job.StartTime
		if clipStart.After(effStart) {
			effStart = clipStart
		}
		effEnd := job.EndTime
		if clipEnd.Before(effEnd) {
			effEnd = clipEnd
		}
		dur := effEnd.Sub(effStart).Seconds()
		if dur <= 0 {
			return
		}
		segments = append(segments, sourceSegment{Path: filePath, StartOff: off, Duration: dur})
	}

	// 1. If ClipID provided, use that single clip directly
	if job.ClipID != "" && m.catalog != nil {
		_ = m.catalog.ScanStorage()
		if clip, err := m.catalog.GetClip(job.ClipID); err == nil && clip.FilePath != "" {
			addClip(clip.FilePath, clip.StartTime, clip.EndTime)
		}
	}

	// 2. Search catalog clips for the stream
	if m.catalog != nil {
		_ = m.catalog.ScanStorage()
		clips, err := m.catalog.ListClips(catalog.FilterParams{StreamID: job.StreamID})
		if err == nil {
			for _, clip := range clips {
				if clip.FilePath != "" {
					addClip(clip.FilePath, clip.StartTime, clip.EndTime)
				}
			}
		}
	}

	// 3. Direct filesystem search fallback
	searchDirs := []string{filepath.Dir(m.outputDir), m.outputDir}
	for _, sDir := range searchDirs {
		entries, readErr := os.ReadDir(sDir)
		if readErr != nil {
			continue
		}
		type fileCandidate struct {
			path      string
			startTime time.Time
			modTime   time.Time
		}
		var candidates []fileCandidate
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".tmp") {
				continue
			}
			if !strings.HasPrefix(name, job.StreamID) && !strings.Contains(name, job.StreamID) {
				continue
			}
			fullPath := filepath.Join(sDir, name)
			info, statErr := entry.Info()
			if statErr != nil || info.Size() == 0 {
				continue
			}
			startTime := info.ModTime().UTC()
			parts := strings.Split(name, "_")
			if len(parts) >= 3 {
				timeStr := parts[1] + "_" + parts[2]
				if len(parts[2]) > 6 {
					timeStr = parts[1] + "_" + parts[2][:6]
				}
				if t, parseErr := time.ParseInLocation("20060102_150405", timeStr, time.UTC); parseErr == nil {
					startTime = t.UTC()
				}
			}
			candidates = append(candidates, fileCandidate{path: fullPath, startTime: startTime, modTime: info.ModTime().UTC()})
		}
		for _, cand := range candidates {
			addClip(cand.path, cand.startTime, cand.modTime)
		}
	}

	if len(segments) == 0 {
		return nil, errors.New("no source recording file found for the requested stream/time range")
	}

	// De-duplicate by path and sort by StartOff ascending
	seen := make(map[string]bool)
	unique := segments[:0]
	for _, s := range segments {
		if !seen[s.Path] {
			seen[s.Path] = true
			unique = append(unique, s)
		}
	}
	sort.Slice(unique, func(i, j int) bool {
		return unique[i].StartOff < unique[j].StartOff
	})
	return unique, nil
}

// resolveSourceFile returns the primary recording file and offset for backwards-compatibility.
func (m *ExportManager) resolveSourceFile(job *ExportJob) (string, float64, error) {
	segs, err := m.resolveSourceSegments(job)
	if err != nil {
		return "", 0, err
	}
	if len(segs) == 0 {
		return "", 0, fmt.Errorf("no source segments found")
	}
	return segs[0].Path, segs[0].StartOff, nil
}

func (m *ExportManager) updateJob(id string, fn func(j *ExportJob)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		fn(j)
	}
}

func (m *ExportManager) runJob(job *ExportJob) {
	m.updateJob(job.ID, func(j *ExportJob) {
		j.Status = StatusProcessing
		j.Progress = 5
	})

	segments, err := m.resolveSourceSegments(job)
	if err != nil {
		now := time.Now().UTC()
		m.updateJob(job.ID, func(j *ExportJob) {
			j.Status = StatusFailed
			j.Error = fmt.Sprintf("source recording not found: %v", err)
			j.CompletedAt = &now
		})
		return
	}

	// Execute ffmpeg
	ffmpegPath, lookErr := exec.LookPath("ffmpeg")
	if lookErr != nil {
		// CLIP-02: fallback only valid when no trim needed (single segment covering exactly the whole file)
		if len(segments) == 1 && segments[0].StartOff == 0 {
			m.fallbackDirectCopy(job, segments[0].Path)
		} else {
			now := time.Now().UTC()
			m.updateJob(job.ID, func(j *ExportJob) {
				j.Status = StatusFailed
				j.Error = "ffmpeg is required for precise trimming or multi-segment export — install ffmpeg to enable exports"
				j.CompletedAt = &now
			})
		}
		return
	}

	durationSec := job.DurationSec
	if durationSec <= 0 {
		durationSec = 1.0
	}

	var cmdErr error
	var size int64

	if len(segments) == 1 {
		// Single segment — existing path with progress tracking
		seg := segments[0]
		args := buildFFmpegArgs(seg.Path, seg.StartOff, seg.Duration, job, true)
		cmd := exec.Command(ffmpegPath, args...)
		stdout, pipeErr := cmd.StdoutPipe()
		if pipeErr != nil {
			m.fallbackDirectCopy(job, seg.Path)
			return
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if startErr := cmd.Start(); startErr != nil {
			m.fallbackDirectCopy(job, seg.Path)
			return
		}
		go m.trackProgress(job.ID, stdout, seg.Duration)
		cmdErr = cmd.Wait()
		if cmdErr != nil {
			log.Printf("[ExportManager] ffmpeg error: %v, stderr: %s", cmdErr, stderr.String())
			m.fallbackDirectCopy(job, seg.Path)
			return
		}
		if info, statErr := os.Stat(job.OutputPath); statErr == nil {
			size = info.Size()
		}
		// Retry from start if output too small (offset beyond EOF)
		if size < 1024 && seg.StartOff > 0 {
			log.Printf("[ExportManager] Output too small (%d bytes); retrying from start of segment", size)
			retryArgs := buildFFmpegArgs(seg.Path, 0, seg.Duration, job, false)
			if retryErr := exec.Command(ffmpegPath, retryArgs...).Run(); retryErr == nil {
				if retryStat, statErr := os.Stat(job.OutputPath); statErr == nil {
					size = retryStat.Size()
				}
			}
		}
	} else {
		// CLIP-01: Multi-segment — write concat list file and call ffmpeg concat
		concatFile, tmpErr := os.CreateTemp("", "cerberus-concat-*.txt")
		if tmpErr != nil {
			now := time.Now().UTC()
			m.updateJob(job.ID, func(j *ExportJob) {
				j.Status = StatusFailed
				j.Error = "failed to create concat list: " + tmpErr.Error()
				j.CompletedAt = &now
			})
			return
		}
		concatPath := concatFile.Name()
		defer os.Remove(concatPath)

		for _, seg := range segments {
			_, _ = fmt.Fprintf(concatFile, "file '%s'\ninpoint %.6f\noutpoint %.6f\n",
				seg.Path, seg.StartOff, seg.StartOff+seg.Duration)
		}
		_ = concatFile.Close()

		args := buildConcatFFmpegArgs(concatPath, job)
		cmd := exec.Command(ffmpegPath, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		cmdErr = cmd.Run()
		if cmdErr != nil {
			log.Printf("[ExportManager] ffmpeg concat error: %v, stderr: %s", cmdErr, stderr.String())
			now := time.Now().UTC()
			m.updateJob(job.ID, func(j *ExportJob) {
				j.Status = StatusFailed
				j.Error = fmt.Sprintf("ffmpeg concat failed: %v", cmdErr)
				j.CompletedAt = &now
			})
			return
		}
		if info, statErr := os.Stat(job.OutputPath); statErr == nil {
			size = info.Size()
		}
	}

	now := time.Now().UTC()
	m.updateJob(job.ID, func(j *ExportJob) {
		j.Status = StatusCompleted
		j.Progress = 100
		j.SizeBytes = size
		j.CompletedAt = &now
	})

	// Optionally register in catalog
	if m.catalog != nil {
		_, _ = m.catalog.RegisterClip(job.OutputPath)
	}
}

func buildFFmpegArgs(sourcePath string, startOffset, durationSec float64, job *ExportJob, withProgress bool) []string {
	isMJPEG := strings.HasSuffix(strings.ToLower(sourcePath), ".mjpeg") || strings.HasSuffix(strings.ToLower(sourcePath), ".mjpg")
	isRawH264 := strings.HasSuffix(strings.ToLower(sourcePath), ".h264") || strings.HasSuffix(strings.ToLower(sourcePath), ".264")

	realFPS := 0.0
	if sMeta, err := engine.ReadSessionMeta(sourcePath); err == nil && sMeta != nil {
		if sMeta.FPS > 0 {
			realFPS = sMeta.FPS
		} else if sMeta.PacketCount > 0 && sMeta.DurationMs > 0 {
			realFPS = float64(sMeta.PacketCount) / (float64(sMeta.DurationMs) / 1000.0)
		}
	}

	var args []string
	if isMJPEG {
		// For MJPEG pipes without container timestamps, input must precede -ss for accurate frame decoding
		args = []string{"-y"}
		if realFPS > 0 {
			args = append(args, "-framerate", fmt.Sprintf("%.2f", realFPS))
		}
		args = append(args,
			"-i", sourcePath,
			"-ss", fmt.Sprintf("%.3f", startOffset),
			"-t", fmt.Sprintf("%.3f", durationSec),
		)
	} else {
		// For containers (MP4, MKV) or raw H.264
		args = []string{"-y"}
		if isRawH264 && realFPS > 0 {
			args = append(args, "-r", fmt.Sprintf("%.2f", realFPS))
		}
		args = append(args,
			"-ss", fmt.Sprintf("%.3f", startOffset),
			"-t", fmt.Sprintf("%.3f", durationSec),
			"-i", sourcePath,
		)
	}

	if (isMJPEG || isRawH264) && realFPS > 0 {
		args = append(args, "-fflags", "+genpts")
	}

	// If source is MJPEG and destination is MP4, stream copy produces MJPEG-in-MP4 which standard browsers
	// cannot play. For MP4 container, transcode into H.264 for universal playback compatibility.
	// Also if BurnOverlay is requested, re-encoding is required to apply the drawtext video filter.
	forceReencode := (isMJPEG && job.Format == FormatMP4) || job.BurnOverlay
	if job.Mode == ModeCopy && !forceReencode && (!isMJPEG || job.Format == FormatMKV) {
		args = append(args, "-c", "copy")
		if job.Format == FormatMP4 {
			args = append(args, "-movflags", "+faststart")
		}
	} else {
		// Reencode
		if job.Codec == CodecH265 {
			args = append(args, "-c:v", "libx265")
		} else {
			args = append(args, "-c:v", "libx264")
		}
		crf := "23"
		switch job.Quality {
		case QualityHigh:
			crf = "18"
		case QualityLow:
			crf = "28"
		}
		args = append(args, "-crf", crf, "-preset", "veryfast")

		if job.BurnOverlay {
			txt := job.OverlayText
			if txt == "" {
				txt = fmt.Sprintf("%s | %s", job.StreamID, job.StartTime.UTC().Format("2006-01-02 15:04:05 UTC"))
			}
			txt = strings.ReplaceAll(txt, "\\", "\\\\")
			txt = strings.ReplaceAll(txt, "'", "\\'")
			txt = strings.ReplaceAll(txt, ":", "\\:")
			filter := fmt.Sprintf("drawtext=text='%s':x=20:y=20:fontcolor=white:fontsize=18:box=1:boxcolor=black@0.6:boxborderw=4", txt)
			args = append(args, "-vf", filter)
		}

		if job.Format == FormatMP4 {
			args = append(args, "-movflags", "+faststart")
		}
	}

	if withProgress {
		args = append(args, "-progress", "pipe:1")
	}
	args = append(args, job.OutputPath)
	return args
}

func buildConcatFFmpegArgs(concatPath string, job *ExportJob) []string {
	args := []string{
		"-y",
		"-f", "concat",
		"-safe", "0",
		"-i", concatPath,
	}

	if job.Mode == ModeCopy && !job.BurnOverlay {
		args = append(args, "-c", "copy")
		if job.Format == FormatMP4 {
			args = append(args, "-movflags", "+faststart")
		}
	} else {
		if job.Codec == CodecH265 {
			args = append(args, "-c:v", "libx265")
		} else {
			args = append(args, "-c:v", "libx264")
		}
		crf := "23"
		switch job.Quality {
		case QualityHigh:
			crf = "18"
		case QualityLow:
			crf = "28"
		}
		args = append(args, "-crf", crf, "-preset", "veryfast")

		if job.BurnOverlay {
			txt := job.OverlayText
			if txt == "" {
				txt = fmt.Sprintf("%s | %s", job.StreamID, job.StartTime.UTC().Format("2006-01-02 15:04:05 UTC"))
			}
			txt = strings.ReplaceAll(txt, "\\", "\\\\")
			txt = strings.ReplaceAll(txt, "'", "\\'")
			txt = strings.ReplaceAll(txt, ":", "\\:")
			filter := fmt.Sprintf("drawtext=text='%s':x=20:y=20:fontcolor=white:fontsize=18:box=1:boxcolor=black@0.6:boxborderw=4", txt)
			args = append(args, "-vf", filter)
		}

		if job.Format == FormatMP4 {
			args = append(args, "-movflags", "+faststart")
		}
	}

	args = append(args, job.OutputPath)
	return args
}

func (m *ExportManager) trackProgress(jobID string, r io.Reader, totalDurationSec float64) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "out_time_ms=") {
			usStr := strings.TrimPrefix(line, "out_time_ms=")
			if us, err := strconv.ParseInt(usStr, 10, 64); err == nil && totalDurationSec > 0 {
				secs := float64(us) / 1000000.0
				pct := int((secs / totalDurationSec) * 90.0)
				if pct < 5 {
					pct = 5
				}
				if pct > 95 {
					pct = 95
				}
				m.updateJob(jobID, func(j *ExportJob) {
					j.Progress = pct
				})
			}
		}
	}
}

func (m *ExportManager) fallbackDirectCopy(job *ExportJob, sourcePath string) {
	src, err := os.Open(sourcePath)
	if err != nil {
		now := time.Now().UTC()
		m.updateJob(job.ID, func(j *ExportJob) {
			j.Status = StatusFailed
			j.Error = "source read error: " + err.Error()
			j.CompletedAt = &now
		})
		return
	}
	defer src.Close()

	dst, err := os.Create(job.OutputPath)
	if err != nil {
		now := time.Now().UTC()
		m.updateJob(job.ID, func(j *ExportJob) {
			j.Status = StatusFailed
			j.Error = "destination create error: " + err.Error()
			j.CompletedAt = &now
		})
		return
	}
	defer dst.Close()

	n, err := io.Copy(dst, src)
	now := time.Now().UTC()
	if err != nil {
		m.updateJob(job.ID, func(j *ExportJob) {
			j.Status = StatusFailed
			j.Error = "copy error: " + err.Error()
			j.CompletedAt = &now
		})
		return
	}

	m.updateJob(job.ID, func(j *ExportJob) {
		j.Status = StatusCompleted
		j.Progress = 100
		j.SizeBytes = n
		j.CompletedAt = &now
	})

	if m.catalog != nil {
		_, _ = m.catalog.RegisterClip(job.OutputPath)
	}
}
