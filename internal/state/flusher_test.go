package state_test

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

func newTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestManager(t *testing.T) (*state.Manager, *sql.DB) {
	t.Helper()
	db, err := state.OpenDB(t.TempDir())
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	mgr, err := state.New(db, "", newTestLogger())
	if err != nil {
		_ = db.Close()
		t.Fatalf("state.New: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return mgr, db
}

func TestNewFlusher(t *testing.T) {
	mgr, _ := newTestManager(t)
	f := state.NewFlusher(mgr, 0, newTestLogger())
	if f == nil {
		t.Fatal("expected non-nil Flusher")
	}
}

func TestFlusherStopsOnContext(t *testing.T) {
	mgr, _ := newTestManager(t)
	ctx, cancel := context.WithCancel(context.Background())

	f := state.NewFlusher(mgr, time.Hour, newTestLogger())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.Start(ctx)
	}()

	cancel()
	select {
	case <-done:
		// flusher exited as expected
	case <-time.After(time.Second):
		t.Fatal("flusher did not stop within 1s after context cancellation")
	}
}

func TestFlusherFlushesOnTick(t *testing.T) {
	t.Parallel()

	mgr, db := newTestManager(t)

	// Record some state that should be persisted by the flusher.
	mgr.IncrementRequestCount("test-account")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	f := state.NewFlusher(mgr, 25*time.Millisecond, newTestLogger())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.Start(ctx)
	}()

	// Wait for at least 2 ticks.
	time.Sleep(100 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("flusher did not stop within 1s after context cancellation")
	}

	// Verify the in-memory increment was persisted to the DB.
	var count int64
	today := time.Now().UTC().Format("2006-01-02")
	err := db.QueryRow(
		"SELECT count FROM request_counts WHERE account_id = ? AND date = ?",
		"test-account", today,
	).Scan(&count)
	if err != nil {
		t.Fatalf("query request_counts: %v", err)
	}
	if count != 1 {
		t.Errorf("expected count=1, got %d", count)
	}
}
