// Package audit records security-sensitive actions in an append-only log.
// Each entry captures who did what, from where, and when.
package audit

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Action labels the kind of event being recorded.
type Action string

const (
	ActionLogin          Action = "login"
	ActionLoginFailed    Action = "login_failed"
	ActionLogout         Action = "logout"
	ActionStreamCreate   Action = "stream_create"
	ActionStreamUpdate   Action = "stream_update"
	ActionStreamDelete   Action = "stream_delete"
	ActionClipDelete     Action = "clip_delete"
	ActionClipExport     Action = "clip_export"
	ActionBatchDelete    Action = "batch_delete"
	ActionBatchProtect   Action = "batch_protect"
	ActionConfigExport   Action = "config_export"
	ActionRecordingStart Action = "recording_start"
	ActionRecordingStop  Action = "recording_stop"
)

// Entry is a single audit log record.
type Entry struct {
	Timestamp time.Time `json:"ts"`
	Actor     string    `json:"actor"`   // username or "anonymous"
	Role      string    `json:"role"`    // actor's role at time of action
	Action    Action    `json:"action"`  // what happened
	Resource  string    `json:"resource,omitempty"` // ID of affected resource
	RemoteIP  string    `json:"ip,omitempty"`
	Success   bool      `json:"ok"`
	Detail    string    `json:"detail,omitempty"` // optional human-readable context
}

// Logger writes audit entries to a structured JSONL file.
type Logger struct {
	mu  sync.Mutex
	out io.Writer
}

// defaultLogger is the process-wide singleton.
var (
	defaultLogger *Logger
	once          sync.Once
)

// Init sets up the process-wide audit logger, writing to <outputDir>/audit.jsonl.
// Safe to call multiple times; only the first call takes effect.
func Init(outputDir string) error {
	var initErr error
	once.Do(func() {
		if err := os.MkdirAll(outputDir, 0o750); err != nil {
			initErr = fmt.Errorf("audit: cannot create output dir: %w", err)
			return
		}
		f, err := os.OpenFile(
			filepath.Join(outputDir, "audit.jsonl"),
			os.O_APPEND|os.O_CREATE|os.O_WRONLY,
			0o640,
		)
		if err != nil {
			initErr = fmt.Errorf("audit: cannot open log file: %w", err)
			return
		}
		defaultLogger = &Logger{out: f}
	})
	return initErr
}

// Log writes an audit entry to the process-wide logger.
// If Init was not called, the entry is written to stderr.
func Log(e Entry) {
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now().UTC()
	}
	if e.Actor == "" {
		e.Actor = "anonymous"
	}

	logger := defaultLogger
	if logger == nil {
		// fallback: stderr
		logger = &Logger{out: os.Stderr}
	}
	logger.write(e)
}

func (l *Logger) write(e Entry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	data, _ := json.Marshal(e)
	_, _ = l.out.Write(append(data, '\n'))
}
