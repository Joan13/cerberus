package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// CameraStats holds storage metrics for a specific camera/stream.
type CameraStats struct {
	StreamID  string    `json:"stream_id"`
	Bytes     int64     `json:"bytes"`
	ClipCount int64     `json:"clip_count"`
	Oldest    time.Time `json:"oldest"`
	Newest    time.Time `json:"newest"`
}

// GlobalStats holds storage metrics across all cameras and underlying disk information.
type GlobalStats struct {
	TotalBytes         int64                  `json:"total_bytes"`
	TotalClips         int64                  `json:"total_clips"`
	DiskTotalBytes     uint64                 `json:"disk_total_bytes"`
	DiskUsedBytes      uint64                 `json:"disk_used_bytes"`
	DiskAvailableBytes uint64                 `json:"disk_available_bytes"`
	// Projection fields (REC-05)
	WriteBytesPerDay int64   `json:"write_bytes_per_day"` // average bytes written per day (-1 = insufficient history)
	DaysRemaining    float64 `json:"days_remaining"`      // estimated days until disk full (-1 = unknown)
	ThresholdAlert   bool    `json:"threshold_alert"`     // true when DaysRemaining < 7
	RetentionActive  bool    `json:"retention_active"`
	RetentionDays    int     `json:"retention_days"`
	CameraStats        map[string]CameraStats `json:"camera_stats"`
}

// MetricsManager provides real-time storage and disk usage tracking.
type MetricsManager struct {
	outputDir string
}

// NewMetricsManager creates a new storage metrics tracking manager.
func NewMetricsManager(outputDir string) *MetricsManager {
	return &MetricsManager{
		outputDir: outputDir,
	}
}

// GetCameraStorageStats scans storage for clips belonging to streamID.
func (m *MetricsManager) GetCameraStorageStats(streamID string) (CameraStats, error) {
	if streamID == "" {
		return CameraStats{}, fmt.Errorf("streamID cannot be empty")
	}

	stats := CameraStats{
		StreamID: streamID,
	}

	err := filepath.WalkDir(m.outputDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}

		id, fileTime, size, ok := parseFileInfo(m.outputDir, path, d)
		if !ok || id != streamID {
			return nil
		}

		stats.Bytes += size
		stats.ClipCount++
		if stats.Oldest.IsZero() || fileTime.Before(stats.Oldest) {
			stats.Oldest = fileTime
		}
		if stats.Newest.IsZero() || fileTime.After(stats.Newest) {
			stats.Newest = fileTime
		}

		return nil
	})

	if err != nil && !os.IsNotExist(err) {
		return CameraStats{}, fmt.Errorf("failed to scan camera storage stats: %w", err)
	}

	return stats, nil
}

// GetGlobalStorageStats calculates aggregate metrics across all streams and disk filesystem stats.
func (m *MetricsManager) GetGlobalStorageStats() (GlobalStats, error) {
	global := GlobalStats{
		CameraStats:     make(map[string]CameraStats),
		RetentionActive: true,
		RetentionDays:   7,
	}

	m.populateDiskStats(&global)

	err := filepath.WalkDir(m.outputDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}

		id, fileTime, size, ok := parseFileInfo(m.outputDir, path, d)
		if !ok {
			return nil
		}

		cs, exists := global.CameraStats[id]
		if !exists {
			cs = CameraStats{
				StreamID: id,
			}
		}

		cs.Bytes += size
		cs.ClipCount++
		if cs.Oldest.IsZero() || fileTime.Before(cs.Oldest) {
			cs.Oldest = fileTime
		}
		if cs.Newest.IsZero() || fileTime.After(cs.Newest) {
			cs.Newest = fileTime
		}
		global.CameraStats[id] = cs

		global.TotalBytes += size
		global.TotalClips++

		return nil
	})

	if err != nil && !os.IsNotExist(err) {
		return GlobalStats{}, fmt.Errorf("failed to scan global storage stats: %w", err)
	}

	// REC-05: Project days remaining based on observed write rate.
	// Find the oldest file across all cameras.
	var oldest time.Time
	for _, cs := range global.CameraStats {
		if !cs.Oldest.IsZero() && (oldest.IsZero() || cs.Oldest.Before(oldest)) {
			oldest = cs.Oldest
		}
	}
	global.WriteBytesPerDay = -1
	global.DaysRemaining = -1
	if !oldest.IsZero() && global.TotalBytes > 0 {
		ageDays := time.Since(oldest).Hours() / 24.0
		if ageDays >= 1.0 { // need at least 1 day of history
			bytesPerDay := int64(float64(global.TotalBytes) / ageDays)
			global.WriteBytesPerDay = bytesPerDay
			if bytesPerDay > 0 && global.DiskAvailableBytes > 0 {
				global.DaysRemaining = float64(global.DiskAvailableBytes) / float64(bytesPerDay)
				global.ThresholdAlert = global.DaysRemaining < 7.0
			}
		}
	}

	return global, nil
}

func (m *MetricsManager) populateDiskStats(global *GlobalStats) {
	target := m.outputDir
	if target == "" {
		target = "."
	}
	if _, err := os.Stat(target); os.IsNotExist(err) {
		target = filepath.Dir(target)
		if target == "" {
			target = "."
		}
	}

	var stat syscall.Statfs_t
	if err := syscall.Statfs(target, &stat); err == nil {
		bsize := uint64(stat.Bsize)
		global.DiskTotalBytes = stat.Blocks * bsize
		diskFree := stat.Bfree * bsize
		global.DiskAvailableBytes = stat.Bavail * bsize
		global.DiskUsedBytes = global.DiskTotalBytes - diskFree
	}
}

// parseFileInfo parses streamID, file timestamp, size and validity for a recording/snapshot file.
func parseFileInfo(rootDir, path string, d os.DirEntry) (string, time.Time, int64, bool) {
	info, err := d.Info()
	if err != nil {
		return "", time.Time{}, 0, false
	}

	// Skip hidden files or lock files
	filename := filepath.Base(path)
	if strings.HasPrefix(filename, ".") || strings.HasSuffix(filename, ".tmp") {
		return "", time.Time{}, 0, false
	}

	rel, err := filepath.Rel(rootDir, path)
	if err != nil {
		return "", time.Time{}, 0, false
	}

	parts := strings.Split(filepath.ToSlash(rel), "/")
	var streamID string
	if len(parts) > 1 {
		streamID = parts[0]
	} else {
		nameParts := strings.Split(filename, "_")
		streamID = nameParts[0]
		if ext := filepath.Ext(streamID); ext != "" {
			streamID = strings.TrimSuffix(streamID, ext)
		}
	}

	if streamID == "" {
		return "", time.Time{}, 0, false
	}

	fileTime := info.ModTime().UTC()
	// Try parsing timestamp pattern YYYYMMDD_HHMMSS from filename if present
	nameParts := strings.Split(filename, "_")
	if len(nameParts) >= 3 {
		timeStr := nameParts[1] + "_" + nameParts[2]
		if len(nameParts[2]) > 6 {
			timeStr = nameParts[1] + "_" + nameParts[2][:6]
		}
		if t, err := time.ParseInLocation("20060102_150405", timeStr, time.UTC); err == nil {
			fileTime = t.UTC()
		}
	}

	return streamID, fileTime, info.Size(), true
}
