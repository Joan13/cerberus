package storage

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"
)

// CleanupSummary contains results of a retention cleanup pass.
type CleanupSummary struct {
	FilesRemoved int           `json:"files_removed"`
	BytesFreed   int64         `json:"bytes_freed"`
	Duration     time.Duration `json:"duration"`
	Errors       []string      `json:"errors,omitempty"`
}

// RetentionWorkerConfig options for configuring the retention worker background daemon.
type RetentionWorkerConfig struct {
	OutputDir         string
	RetentionCfg      RetentionConfig
	ScanInterval      time.Duration
	ActiveTracker     ActiveFileTracker
	ProtectionChecker ProtectionChecker
}

// RetentionWorker manages background periodic and manual retention execution.
type RetentionWorker struct {
	mu       sync.Mutex
	config   RetentionWorkerConfig
	engine   *RetentionEngine
	metrics  *MetricsManager
	running  bool
	stopChan chan struct{}
	doneChan chan struct{}
}

// NewRetentionWorker creates a new RetentionWorker instance.
func NewRetentionWorker(cfg RetentionWorkerConfig) *RetentionWorker {
	if cfg.ScanInterval <= 0 {
		cfg.ScanInterval = 15 * time.Minute
	}

	engine := NewRetentionEngine(cfg.OutputDir, cfg.RetentionCfg, cfg.ActiveTracker)
	if cfg.ProtectionChecker != nil {
		engine.SetProtectionChecker(cfg.ProtectionChecker)
	}
	metrics := NewMetricsManager(cfg.OutputDir)

	return &RetentionWorker{
		config:  cfg,
		engine:  engine,
		metrics: metrics,
	}
}

// Start launches the background ticker worker.
func (w *RetentionWorker) Start() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.running {
		return fmt.Errorf("retention worker is already running")
	}

	w.running = true
	w.stopChan = make(chan struct{})
	w.doneChan = make(chan struct{})

	go w.runLoop()
	return nil
}

// Stop cleanly terminates the background retention worker.
func (w *RetentionWorker) Stop() {
	w.mu.Lock()
	if !w.running {
		w.mu.Unlock()
		return
	}
	w.running = false
	close(w.stopChan)
	done := w.doneChan
	w.mu.Unlock()

	if done != nil {
		<-done
	}
}

// IsRunning returns whether background worker loop is active.
func (w *RetentionWorker) IsRunning() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.running
}

// UpdateConfig dynamically updates retention policy config.
func (w *RetentionWorker) UpdateConfig(cfg RetentionConfig) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.config.RetentionCfg = cfg
	w.engine = NewRetentionEngine(w.config.OutputDir, cfg, w.config.ActiveTracker)
	if w.config.ProtectionChecker != nil {
		w.engine.SetProtectionChecker(w.config.ProtectionChecker)
	}
}

// Metrics returns underlying MetricsManager.
func (w *RetentionWorker) Metrics() *MetricsManager {
	return w.metrics
}

// RunCleanup executes a cleanup pass manually in a thread-safe manner.
func (w *RetentionWorker) RunCleanup(ctx context.Context) (CleanupSummary, error) {
	w.mu.Lock()
	engine := w.engine
	w.mu.Unlock()

	summary, err := engine.EvaluateAndClean(ctx)
	if err != nil {
		log.Printf("[RetentionWorker] Cleanup pass failed: %v", err)
	} else if summary.FilesRemoved > 0 {
		log.Printf("[RetentionWorker] Retention cleanup completed: %d files removed, %d bytes freed in %v",
			summary.FilesRemoved, summary.BytesFreed, summary.Duration)
	}

	return summary, err
}

func (w *RetentionWorker) runLoop() {
	defer close(w.doneChan)

	ticker := time.NewTicker(w.config.ScanInterval)
	defer ticker.Stop()

	// Perform initial cleanup run on startup
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	_, _ = w.RunCleanup(ctx)
	cancel()

	for {
		select {
		case <-w.stopChan:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			_, _ = w.RunCleanup(ctx)
			cancel()
		}
	}
}
