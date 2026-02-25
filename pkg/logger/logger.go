// Package logger provides a thin slog wrapper with level control.
package logger

import (
	"log/slog"
	"os"
)

// New returns a structured logger writing to stderr with colorized output.
// Debug-level messages are emitted only when debug is true.
func New(debug bool) *slog.Logger {
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}
	h := NewColorHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	return slog.New(h)
}
