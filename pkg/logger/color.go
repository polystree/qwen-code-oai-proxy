// Package logger provides a colorized slog handler for terminal output.
package logger

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/mattn/go-isatty"
)

// ANSI color codes.
const (
	reset   = "\033[0m"
	dim     = "\033[2m"
	bold    = "\033[1m"
	red     = "\033[31m"
	green   = "\033[32m"
	yellow  = "\033[33m"
	blue    = "\033[34m"
	magenta = "\033[35m"
	cyan    = "\033[36m"
	white   = "\033[97m"

	boldRed    = "\033[1;31m"
	boldGreen  = "\033[1;32m"
	boldYellow = "\033[1;33m"
	boldBlue   = "\033[1;34m"
	boldCyan   = "\033[1;36m"
)

// ColorHandler is a slog.Handler that writes colorized, human-friendly output.
type ColorHandler struct {
	w     io.Writer
	mu    sync.Mutex
	level slog.Level
	color bool
	attrs []slog.Attr
}

// NewColorHandler creates a handler that writes colored structured logs.
// Color is auto-detected based on terminal capability.
func NewColorHandler(w *os.File, opts *slog.HandlerOptions) *ColorHandler {
	level := slog.LevelInfo
	if opts != nil && opts.Level != nil {
		level = opts.Level.Level()
	}
	return &ColorHandler{
		w:     w,
		level: level,
		color: isatty.IsTerminal(w.Fd()) || isatty.IsCygwinTerminal(w.Fd()),
	}
}

// Enabled reports whether the handler is configured to log at the given level.
func (h *ColorHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level
}

// WithAttrs returns a new handler with the given attributes pre-applied.
func (h *ColorHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &ColorHandler{
		w:     h.w,
		level: h.level,
		color: h.color,
		attrs: append(h.attrs, attrs...),
	}
}

// WithGroup returns a new handler with the given group name.
func (h *ColorHandler) WithGroup(name string) slog.Handler {
	// Groups are not used in this project; return self for simplicity.
	_ = name
	return h
}

// Handle writes a colorized log line.
func (h *ColorHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	// ── Time ──────────────────────────────────────────────────────────────
	ts := r.Time.Format(time.TimeOnly) // "15:04:05"

	// ── Level badge ───────────────────────────────────────────────────────
	lvl := h.levelBadge(r.Level)

	// ── Message ───────────────────────────────────────────────────────────
	msg := r.Message
	if h.color {
		msg = bold + msg + reset
	}

	// ── Attrs ─────────────────────────────────────────────────────────────
	var attrStr string
	// Pre-applied attrs first
	for _, a := range h.attrs {
		attrStr += h.formatAttr(a)
	}
	r.Attrs(func(a slog.Attr) bool {
		attrStr += h.formatAttr(a)
		return true
	})

	if h.color {
		_, _ = fmt.Fprintf(h.w, "%s%s%s %s %s%s\n", dim, ts, reset, lvl, msg, attrStr)
	} else {
		_, _ = fmt.Fprintf(h.w, "%s %s %s%s\n", ts, r.Level.String(), r.Message, attrStr)
	}
	return nil
}

// levelBadge returns a colored level indicator.
func (h *ColorHandler) levelBadge(level slog.Level) string {
	if !h.color {
		return level.String()
	}
	switch {
	case level >= slog.LevelError:
		return boldRed + "ERR" + reset
	case level >= slog.LevelWarn:
		return boldYellow + "WRN" + reset
	case level >= slog.LevelInfo:
		return boldGreen + "INF" + reset
	default:
		return dim + "DBG" + reset
	}
}

// formatAttr renders a key=value pair with color.
func (h *ColorHandler) formatAttr(a slog.Attr) string {
	if a.Equal(slog.Attr{}) {
		return ""
	}
	key := a.Key
	val := a.Value.Resolve().String()

	if !h.color {
		return fmt.Sprintf(" %s=%s", key, val)
	}

	// Special coloring for well-known keys.
	switch key {
	case "status":
		val = h.colorStatus(val)
	case "account":
		val = cyan + val + reset
	case "method":
		val = boldCyan + val + reset
	case "path":
		val = blue + val + reset
	case "latency":
		val = yellow + val + reset
	case "req":
		val = magenta + val + reset
	case "err":
		val = red + val + reset
	case "model":
		val = magenta + val + reset
	}

	return fmt.Sprintf(" %s%s%s=%s", dim, key, reset, val)
}

// colorStatus applies green/yellow/red coloring to HTTP status codes.
func (h *ColorHandler) colorStatus(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '2':
		return boldGreen + s + reset
	case '3':
		return boldBlue + s + reset
	case '4':
		return boldYellow + s + reset
	case '5':
		return boldRed + s + reset
	default:
		return s
	}
}
