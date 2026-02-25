package state

import (
	"context"
	"log/slog"
	"time"
)

const defaultFlushInterval = 60 * time.Second

// Flusher periodically flushes in-memory state to SQLite.
// It mirrors the lifecycle pattern of TokenRotator in the scheduler package.
type Flusher struct {
	mgr      *Manager
	interval time.Duration
	log      *slog.Logger
}

// NewFlusher constructs a Flusher. If interval is <= 0, defaultFlushInterval (60 s) is used.
func NewFlusher(mgr *Manager, interval time.Duration, log *slog.Logger) *Flusher {
	if interval <= 0 {
		interval = defaultFlushInterval
	}
	return &Flusher{mgr: mgr, interval: interval, log: log}
}

// Start begins the periodic flush loop. It blocks until ctx is cancelled.
// Typical usage: go flusher.Start(ctx).
func (f *Flusher) Start(ctx context.Context) {
	ticker := time.NewTicker(f.interval)
	defer ticker.Stop()

	f.log.Info("state flusher started", "interval", f.interval)

	for {
		select {
		case <-ctx.Done():
			f.log.Info("state flusher stopped")
			return
		case <-ticker.C:
			if err := f.mgr.Flush(ctx); err != nil {
				f.log.Warn("periodic state flush failed", "err", err)
			} else {
				f.log.Debug("periodic state flush complete")
			}
		}
	}
}
