package middleware

import (
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/polystree/qwen-code-oai-proxy/internal/httputil"
)

// Recoverer returns a middleware that catches panics, logs the stack trace,
// and returns a 500 Internal Server Error response to the client.
func Recoverer(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Error("panic recovered",
						"panic", rec,
						"stack", string(debug.Stack()),
						"method", r.Method,
						"path", r.URL.Path,
					)
					httputil.WriteError(w, http.StatusInternalServerError, "internal_error", "An unexpected error occurred")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
