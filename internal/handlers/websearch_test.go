package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ---------- Custom mock for capturing WebSearch parameters ----------

type capturingWebSearcher struct {
	resp          json.RawMessage
	err           error
	capturedQuery string
	capturedPage  int
	capturedRows  int
}

func (m *capturingWebSearcher) WebSearch(ctx context.Context, query string, page, rows int) (json.RawMessage, error) {
	m.capturedQuery = query
	m.capturedPage = page
	m.capturedRows = rows
	return m.resp, m.err
}

// limitedReader wraps a reader and returns http.MaxBytesError when limit is exceeded.
type limitedReader struct { //nolint:unused // kept for reference
	r     *strings.Reader
	limit int64
	read  int64
}

func (l *limitedReader) Read(p []byte) (n int, err error) { //nolint:unused // kept for reference
	if l.read >= l.limit {
		return 0, &http.MaxBytesError{Limit: l.limit}
	}
	n, err = l.r.Read(p)
	l.read += int64(n)
	return n, err
}

// ---------- Tests ----------

func TestWebSearch_Success(t *testing.T) {
	mock := &mockWebSearcher{
		resp: json.RawMessage(`{"results": [{"title": "Test", "url": "http://example.com"}]}`),
		err:  nil,
	}

	handler := WebSearch(mock)

	body := `{"query": "test query", "page": 1, "rows": 10}`
	req := httptest.NewRequest(http.MethodPost, "/v1/web/search", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	expectedContentType := "application/json"
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, expectedContentType) {
		t.Errorf("expected Content-Type %s, got %s", expectedContentType, ct)
	}

	expectedBody := string(mock.resp)
	if strings.TrimSpace(w.Body.String()) != expectedBody {
		t.Errorf("expected body %s, got %s", expectedBody, w.Body.String())
	}
}

func TestWebSearch_DefaultRows(t *testing.T) {
	mock := &capturingWebSearcher{
		resp: json.RawMessage(`{"results": []}`),
		err:  nil,
	}

	handler := WebSearch(mock)

	// Send rows=0, should be defaulted to 10
	body := `{"query": "test", "page": 0, "rows": 0}`
	req := httptest.NewRequest(http.MethodPost, "/v1/web/search", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	if mock.capturedRows != 10 {
		t.Errorf("expected rows=10 (default), got rows=%d", mock.capturedRows)
	}
}

func TestWebSearch_UpstreamError(t *testing.T) {
	mock := &mockWebSearcher{
		resp: nil,
		err:  errors.New("upstream service unavailable"),
	}

	handler := WebSearch(mock)

	body := `{"query": "test", "page": 1, "rows": 10}`
	req := httptest.NewRequest(http.MethodPost, "/v1/web/search", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler(w, req)

	if w.Code != http.StatusBadGateway {
		t.Errorf("expected status 502, got %d", w.Code)
	}

	var respBody map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &respBody); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	errObj, ok := respBody["error"].(map[string]interface{})
	if !ok {
		t.Fatal("expected error object in response")
	}

	if errObj["type"] != "upstream_error" {
		t.Errorf("expected error type 'upstream_error', got '%v'", errObj["type"])
	}
}

func TestWebSearch_EmptyQuery(t *testing.T) {
	mock := &mockWebSearcher{}

	handler := WebSearch(mock)

	body := `{"query": "", "page": 1, "rows": 10}`
	req := httptest.NewRequest(http.MethodPost, "/v1/web/search", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}

	var respBody map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &respBody); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	errObj, ok := respBody["error"].(map[string]interface{})
	if !ok {
		t.Fatal("expected error object in response")
	}

	if errObj["type"] != "missing_parameter" {
		t.Errorf("expected error type 'missing_parameter', got '%v'", errObj["type"])
	}
}

func TestWebSearch_InvalidJSON(t *testing.T) {
	mock := &mockWebSearcher{}

	handler := WebSearch(mock)

	body := `{"query": "test", invalid json}`
	req := httptest.NewRequest(http.MethodPost, "/v1/web/search", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}

	var respBody map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &respBody); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	errObj, ok := respBody["error"].(map[string]interface{})
	if !ok {
		t.Fatal("expected error object in response")
	}

	if errObj["type"] != "invalid_request_body" {
		t.Errorf("expected error type 'invalid_request_body', got '%v'", errObj["type"])
	}
}

func TestWebSearch_RequestTooLarge(t *testing.T) {
	mock := &mockWebSearcher{}

	handler := WebSearch(mock)

	// Create a body that's clearly over 1MB
	// The JSON decoder will try to read it, and MaxBytesReader will block at 1MB
	largeBody := `{"query": "` + strings.Repeat("x", 1<<20+500) + `", "page": 1, "rows": 10}`

	req := httptest.NewRequest(http.MethodPost, "/v1/web/search", strings.NewReader(largeBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Length", "1500000")

	w := httptest.NewRecorder()
	handler(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected status 413, got %d, body: %s", w.Code, w.Body.String())
	}

	var respBody map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &respBody); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	errObj, ok := respBody["error"].(map[string]interface{})
	if !ok {
		t.Fatal("expected error object in response")
	}

	if errObj["type"] != "request_too_large" {
		t.Errorf("expected error type 'request_too_large', got '%v'", errObj["type"])
	}
}
