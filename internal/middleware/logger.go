package middleware

import (
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/pkg/logger"
)

// globalReqNum is an atomic counter for assigning a unique sequence number
// to every incoming HTTP request across the lifetime of the process.
var globalReqNum atomic.Uint64

// statusRecorder wraps http.ResponseWriter to capture the written status code.
// It also implements http.Flusher by delegating to the underlying writer when
// supported, which is required for SSE streaming endpoints.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

// Compile-time interface check.
var _ http.Flusher = (*statusRecorder)(nil)

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

// Flush implements http.Flusher. If the underlying ResponseWriter supports
// flushing, the call is delegated; otherwise it is a no-op.
func (sr *statusRecorder) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// RequestLogger returns a middleware that logs each request with colorized
// output including request number, method, path, status, latency, and any
// account/model information injected by downstream handlers via context.
func RequestLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reqNum := globalReqNum.Add(1)

			// Inject request number and a mutable metadata struct into context.
			// Downstream handlers (e.g., the Qwen client) write account/model
			// info into meta, and we read it back after ServeHTTP completes.
			meta := &logger.RequestMeta{}
			ctx := logger.WithRequestNum(r.Context(), reqNum)
			ctx = logger.WithRequestMeta(ctx, meta)
			r = r.WithContext(ctx)

			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			// Build log attrs — always include the core fields.
			attrs := []any{
				"req", reqNum,
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"latency", time.Since(start).Round(time.Millisecond).String(),
			}

			// Append account/model info if set by the client layer.
			if meta.AccountID != "" {
				attrs = append(attrs, "account", meta.AccountID)
			}
			if meta.DailyRequestCount > 0 {
				attrs = append(attrs, "daily_count", meta.DailyRequestCount)
			}
			if meta.Model != "" {
				attrs = append(attrs, "model", meta.Model)
			}
			if meta.Stream {
				attrs = append(attrs, "stream", true)
			}

			log.Info("request", attrs...)
		})
	}
}
