package storage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// RetentionConfig defines automated retention rules.
type RetentionConfig struct {
	MaxAgeDays            int   `json:"max_age_days"`
	MaxStorageBytes       int64 `json:"max_storage_bytes"`
	MaxCameraStorageBytes int64 `json:"max_camera_storage_bytes"`
	Enabled               bool  `json:"enabled"`
}

// DefaultRetentionConfig provides system default retention settings (7 days max age).
func DefaultRetentionConfig() RetentionConfig {
	return RetentionConfig{
		MaxAgeDays:            7,
		MaxStorageBytes:       0,
		MaxCameraStorageBytes: 0,
		Enabled:               true,
	}
}

// ActiveFileTracker interface checks if a given file path belongs to an active recording session.
type ActiveFileTracker interface {
	IsActiveFile(path string) bool
}

// ActiveFileTrackerFunc helper type for function based active file tracking.
type ActiveFileTrackerFunc func(path string) bool

// IsActiveFile implements ActiveFileTracker.
func (f ActiveFileTrackerFunc) IsActiveFile(path string) bool {
	if f == nil {
		return false
	}
	return f(path)
}

// ProtectionChecker interface checks if a file path is explicitly protected from eviction.
type ProtectionChecker interface {
	IsProtected(path string) bool
}

// ProtectionCheckerFunc helper type for function-based protection checking.
type ProtectionCheckerFunc func(path string) bool

// IsProtected implements ProtectionChecker.
func (f ProtectionCheckerFunc) IsProtected(path string) bool {
	if f == nil {
		return false
	}
	return f(path)
}

type fileCandidate struct {
	path     string
	streamID string
	size     int64
	modTime  time.Time
}

// RetentionEngine evaluates storage cleanup against configured policies.
type RetentionEngine struct {
	outputDir     string
	config        RetentionConfig
	activeTracker ActiveFileTracker
	protection    ProtectionChecker
}

// NewRetentionEngine creates a new RetentionEngine instance.
func NewRetentionEngine(outputDir string, cfg RetentionConfig, tracker ActiveFileTracker) *RetentionEngine {
	return &RetentionEngine{
		outputDir:     outputDir,
		config:        cfg,
		activeTracker: tracker,
	}
}

// SetProtectionChecker configures a checker to guard protected clips from retention eviction.
func (r *RetentionEngine) SetProtectionChecker(checker ProtectionChecker) {
	r.protection = checker
}

// EvaluateAndClean executes a cleanup pass according to the retention policy.
func (r *RetentionEngine) EvaluateAndClean(ctx context.Context) (CleanupSummary, error) {
	start := time.Now()
	summary := CleanupSummary{}

	if !r.config.Enabled {
		summary.Duration = time.Since(start)
		return summary, nil
	}

	cfg := r.config
	// Sensible system defaults if enabled but no explicit constraints specified
	if cfg.MaxAgeDays <= 0 && cfg.MaxStorageBytes <= 0 && cfg.MaxCameraStorageBytes <= 0 {
		cfg.MaxAgeDays = 7
	}

	var candidates []fileCandidate
	cameraTotalBytes := make(map[string]int64)
	var globalTotalBytes int64

	err := filepath.WalkDir(r.outputDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}

		// Check if active session file or protected clip
		if (r.activeTracker != nil && r.activeTracker.IsActiveFile(path)) ||
			(r.protection != nil && r.protection.IsProtected(path)) {
			id, _, size, ok := parseFileInfo(r.outputDir, path, d)
			if ok {
				cameraTotalBytes[id] += size
				globalTotalBytes += size
			}
			return nil
		}

		id, fileTime, size, ok := parseFileInfo(r.outputDir, path, d)
		if !ok {
			return nil
		}

		candidates = append(candidates, fileCandidate{
			path:     path,
			streamID: id,
			size:     size,
			modTime:  fileTime,
		})

		cameraTotalBytes[id] += size
		globalTotalBytes += size

		return nil
	})

	if err != nil && !os.IsNotExist(err) {
		summary.Duration = time.Since(start)
		return summary, fmt.Errorf("failed to scan candidates: %w", err)
	}

	// Sort candidates strictly FIFO (oldest modTime first)
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].modTime.Before(candidates[j].modTime)
	})

	// Age-based retention pass
	if cfg.MaxAgeDays > 0 {
		cutoff := start.Add(-time.Duration(cfg.MaxAgeDays) * 24 * time.Hour)
		var remaining []fileCandidate
		for _, file := range candidates {
			select {
			case <-ctx.Done():
				summary.Duration = time.Since(start)
				return summary, ctx.Err()
			default:
			}

			if file.modTime.Before(cutoff) {
				if err := os.Remove(file.path); err == nil || os.IsNotExist(err) {
					summary.FilesRemoved++
					summary.BytesFreed += file.size
					cameraTotalBytes[file.streamID] -= file.size
					globalTotalBytes -= file.size
				} else {
					summary.Errors = append(summary.Errors, fmt.Sprintf("failed to delete %s: %v", file.path, err))
				}
			} else {
				remaining = append(remaining, file)
			}
		}
		candidates = remaining
	}

	// Per-camera storage cap pass
	if cfg.MaxCameraStorageBytes > 0 {
		var remaining []fileCandidate
		for _, file := range candidates {
			select {
			case <-ctx.Done():
				summary.Duration = time.Since(start)
				return summary, ctx.Err()
			default:
			}

			if cameraTotalBytes[file.streamID] > cfg.MaxCameraStorageBytes {
				if err := os.Remove(file.path); err == nil || os.IsNotExist(err) {
					summary.FilesRemoved++
					summary.BytesFreed += file.size
					cameraTotalBytes[file.streamID] -= file.size
					globalTotalBytes -= file.size
				} else {
					summary.Errors = append(summary.Errors, fmt.Sprintf("failed to delete %s: %v", file.path, err))
					remaining = append(remaining, file)
				}
			} else {
				remaining = append(remaining, file)
			}
		}
		candidates = remaining
	}

	// Global storage cap pass
	if cfg.MaxStorageBytes > 0 && globalTotalBytes > cfg.MaxStorageBytes {
		var remaining []fileCandidate
		for _, file := range candidates {
			select {
			case <-ctx.Done():
				summary.Duration = time.Since(start)
				return summary, ctx.Err()
			default:
			}

			if globalTotalBytes > cfg.MaxStorageBytes {
				if err := os.Remove(file.path); err == nil || os.IsNotExist(err) {
					summary.FilesRemoved++
					summary.BytesFreed += file.size
					cameraTotalBytes[file.streamID] -= file.size
					globalTotalBytes -= file.size
				} else {
					summary.Errors = append(summary.Errors, fmt.Sprintf("failed to delete %s: %v", file.path, err))
					remaining = append(remaining, file)
				}
			} else {
				remaining = append(remaining, file)
			}
		}
		candidates = remaining
	}

	cleanEmptyDirs(r.outputDir)

	summary.Duration = time.Since(start)
	return summary, nil
}

func cleanEmptyDirs(rootDir string) {
	_ = filepath.WalkDir(rootDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == rootDir {
			return nil
		}
		entries, err := os.ReadDir(path)
		if err == nil && len(entries) == 0 {
			_ = os.Remove(path)
		}
		return nil
	})
}
