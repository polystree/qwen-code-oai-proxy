package logger

import "context"

// Context keys for passing request-scoped metadata between layers.
type ctxKey int

const (
	ctxKeyRequestNum ctxKey = iota
	ctxKeyRequestMeta
)

// RequestMeta holds mutable request metadata that downstream handlers
// (e.g., the Qwen client) can populate. The middleware reads it back
// after the handler completes to enrich the log line.
//
// This approach works because the struct is a pointer stored in context —
// writes by the client are visible to the middleware even though context
// values are themselves immutable.
type RequestMeta struct {
	AccountID         string
	Model             string
	Stream            bool
	DailyRequestCount int64 // per-account daily request count (set after increment)
}

// WithRequestNum returns a context carrying the global request number.
func WithRequestNum(ctx context.Context, n uint64) context.Context {
	return context.WithValue(ctx, ctxKeyRequestNum, n)
}

// RequestNum extracts the global request number from the context, or 0.
func RequestNum(ctx context.Context) uint64 {
	if v, ok := ctx.Value(ctxKeyRequestNum).(uint64); ok {
		return v
	}
	return 0
}

// WithRequestMeta stores a mutable RequestMeta pointer in the context.
func WithRequestMeta(ctx context.Context, meta *RequestMeta) context.Context {
	return context.WithValue(ctx, ctxKeyRequestMeta, meta)
}

// GetRequestMeta retrieves the RequestMeta pointer from the context, or nil.
func GetRequestMeta(ctx context.Context) *RequestMeta {
	if v, ok := ctx.Value(ctxKeyRequestMeta).(*RequestMeta); ok {
		return v
	}
	return nil
}
