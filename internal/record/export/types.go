package export

import (
	"time"
)

// ExportFormat specifies the target container format.
type ExportFormat string

const (
	FormatMP4 ExportFormat = "mp4"
	FormatMKV ExportFormat = "mkv"
)

// ExportMode specifies whether stream-copy or re-encoding is applied.
type ExportMode string

const (
	ModeCopy     ExportMode = "copy"
	ModeReencode ExportMode = "reencode"
)

// ExportCodec specifies video codec for re-encoding.
type ExportCodec string

const (
	CodecH264 ExportCodec = "h264"
	CodecH265 ExportCodec = "h265"
)

// ExportQuality specifies compression presets.
type ExportQuality string

const (
	QualityOriginal ExportQuality = "original"
	QualityHigh     ExportQuality = "high"
	QualityMedium   ExportQuality = "medium"
	QualityLow      ExportQuality = "low"
)

// JobStatus tracks asynchronous progress of an export task.
type JobStatus string

const (
	StatusPending    JobStatus = "pending"
	StatusProcessing JobStatus = "processing"
	StatusCompleted  JobStatus = "completed"
	StatusFailed     JobStatus = "failed"
)

// ExportRequest carries the parameters needed to trigger a clip export.
type ExportRequest struct {
	StreamID    string        `json:"stream_id"`
	ClipID      string        `json:"clip_id,omitempty"`
	StartTime   time.Time     `json:"start_time"`
	EndTime     time.Time     `json:"end_time"`
	Format      ExportFormat  `json:"format"`
	Mode        ExportMode    `json:"mode"`
	Codec       ExportCodec   `json:"codec,omitempty"`
	Quality     ExportQuality `json:"quality,omitempty"`
	BurnOverlay bool          `json:"burn_overlay,omitempty"`
	OverlayText string        `json:"overlay_text,omitempty"`
}

// ExportJob represents a tracked export task.
type ExportJob struct {
	ID          string        `json:"id"`
	StreamID    string        `json:"stream_id"`
	ClipID      string        `json:"clip_id,omitempty"`
	StartTime   time.Time     `json:"start_time"`
	EndTime     time.Time     `json:"end_time"`
	DurationSec float64       `json:"duration_seconds"`
	Format      ExportFormat  `json:"format"`
	Mode        ExportMode    `json:"mode"`
	Codec       ExportCodec   `json:"codec,omitempty"`
	Quality     ExportQuality `json:"quality,omitempty"`
	BurnOverlay bool          `json:"burn_overlay,omitempty"`
	OverlayText string        `json:"overlay_text,omitempty"`
	Status      JobStatus     `json:"status"`
	Progress    int           `json:"progress"` // 0 to 100
	OutputPath  string        `json:"output_path,omitempty"`
	DownloadURL string        `json:"download_url,omitempty"`
	SizeBytes   int64         `json:"size_bytes,omitempty"`
	Error       string        `json:"error,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
	CompletedAt *time.Time    `json:"completed_at,omitempty"`
}
