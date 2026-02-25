package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// flushRecorder is an httptest.ResponseRecorder that also implements http.Flusher,
// tracking whether Flush was called.
type flushRecorder struct {
	*httptest.ResponseRecorder
	flushed bool
}

func (fr *flushRecorder) Flush() { fr.flushed = true }

func TestStatusRecorder_Flush_Delegates(t *testing.T) {
	fr := &flushRecorder{ResponseRecorder: httptest.NewRecorder()}
	sr := &statusRecorder{ResponseWriter: fr, status: http.StatusOK}

	sr.Flush()

	if !fr.flushed {
		t.Error("Flush was not delegated to the underlying ResponseWriter")
	}
}

func TestStatusRecorder_Flush_NoopWhenNotSupported(t *testing.T) {
	// httptest.ResponseRecorder does NOT implement http.Flusher (without wrapper),
	// so Flush should be a safe no-op.
	rec := httptest.NewRecorder()
	sr := &statusRecorder{ResponseWriter: rec, status: http.StatusOK}

	// Should not panic.
	sr.Flush()
}

func TestStatusRecorder_WriteHeader(t *testing.T) {
	rec := httptest.NewRecorder()
	sr := &statusRecorder{ResponseWriter: rec, status: http.StatusOK}

	sr.WriteHeader(http.StatusNotFound)

	if sr.status != http.StatusNotFound {
		t.Errorf("status = %d, want %d", sr.status, http.StatusNotFound)
	}
	if rec.Code != http.StatusNotFound {
		t.Errorf("underlying Code = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// Compile-time check: statusRecorder must satisfy http.Flusher.
var _ http.Flusher = (*statusRecorder)(nil)
