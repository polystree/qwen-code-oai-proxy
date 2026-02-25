package qwen

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/internal/config"
	"github.com/polystree/qwen-code-oai-proxy/internal/state"

	_ "modernc.org/sqlite"
)

// newTestDB returns an in-memory SQLite database with schema applied via state.OpenDB.
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dir := t.TempDir()
	db, err := state.OpenDB(dir)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// newTestClient builds a Client with a single fake account whose ResourceURL
// points at the given test server.
func newTestClient(t *testing.T, serverURL string) *Client {
	t.Helper()
	db := newTestDB(t)
	log := slog.Default()
	mgr, err := state.New(db, "", log)
	if err != nil {
		t.Fatalf("state.New: %v", err)
	}

	// Seed one account with a fake but "valid" token (far-future expiry).
	mgr.SetAccount(&state.AccountCredentials{
		ID:          "test-acct",
		AccessToken: "tok-test",
		ResourceURL: serverURL, // httptest server base URL
		ExpiryDate:  9999999999999,
	})

	cfg := &config.Config{}
	return NewClient(cfg, mgr, log)
}

// ssePayload builds a minimal SSE stream with the given data lines.
func ssePayload(lines ...string) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l + "\n\n")
	}
	return b.String()
}

// TestStreamChatCompletions_RetryBeforeDataSent verifies that the client
// retries when the upstream fails before any SSE data is written.
func TestStreamChatCompletions_RetryBeforeDataSent(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			// First call: fail with 500 (before any data is sent).
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"error":{"code":"server_error","message":"transient"}}`) //nolint:errcheck // test helper
			return
		}
		// Second call: succeed with a valid SSE stream.
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, ssePayload( //nolint:errcheck // test helper
			`data: {"id":"1","choices":[{"delta":{"content":"hello"}}]}`,
			`data: [DONE]`,
		))
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	var buf bytes.Buffer
	req := &ChatCompletionRequest{Model: "qwen-turbo"}

	err := c.StreamChatCompletions(context.Background(), req, &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls.Load() != 2 {
		t.Errorf("expected 2 upstream calls (1 fail + 1 success), got %d", calls.Load())
	}
	if !strings.Contains(buf.String(), "hello") {
		t.Errorf("expected stream to contain 'hello', got: %q", buf.String())
	}
}

// TestStreamChatCompletions_NoRetryAfterDataSent verifies that once SSE data
// has been flushed to the client, retries are aborted to avoid corruption.
func TestStreamChatCompletions_NoRetryAfterDataSent(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		// Send some valid SSE data, then abruptly close the connection
		// (simulating a mid-stream failure). The scanner will return an
		// incomplete read which surfaces as a scanner error.
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		// Write one chunk then close — the client should NOT retry.
		fmt.Fprint(w, "data: {\"id\":\"1\",\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n") //nolint:errcheck // test helper
		// Connection closes here (handler returns).
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	var buf bytes.Buffer
	req := &ChatCompletionRequest{Model: "qwen-turbo"}

	err := c.StreamChatCompletions(context.Background(), req, &buf)
	// The stream should succeed because scanner.Err() will be nil when the
	// upstream closes cleanly after sending data. Let's verify only 1 call.
	if calls.Load() != 1 {
		t.Errorf("expected exactly 1 upstream call (no retry after data sent), got %d", calls.Load())
	}
	if !strings.Contains(buf.String(), "partial") {
		t.Errorf("expected stream to contain 'partial', got: %q", buf.String())
	}
	// err may be nil (clean close) — that's the expected path.
	_ = err
}

// TestStreamChatCompletions_NoRetryAfterDataSent_WithError verifies that when
// the upstream sends partial data and then errors, the client does NOT retry.
func TestStreamChatCompletions_NoRetryAfterDataSent_WithError(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		// Send partial data.
		fmt.Fprint(w, "data: {\"id\":\"1\",\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n") //nolint:errcheck // test helper
		// Write a very long line that exceeds the default scanner buffer to
		// force a scanner error. bufio.Scanner default max is 64KB.
		flusher, ok := w.(http.Flusher)
		if ok {
			flusher.Flush()
		}
		// Write garbage that the scanner will read, then the handler returns
		// closing the TCP connection mid-line (no \n), causing a scanner error
		// on large payloads. However, since the handler return closes cleanly
		// at the HTTP level, we simulate a mid-line truncation differently:
		// We write an incomplete line (no newline) to cause scanner to return
		// it on the next Scan which may or may not error.
		// For a reliable test, we'll just verify the call count.
		fmt.Fprint(w, "data: incomplete") //nolint:errcheck // test helper // no trailing newline
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	var buf bytes.Buffer
	req := &ChatCompletionRequest{Model: "qwen-turbo"}

	_ = c.StreamChatCompletions(context.Background(), req, &buf)

	if calls.Load() != 1 {
		t.Errorf("expected exactly 1 upstream call (no retry after data sent), got %d", calls.Load())
	}
	if !strings.Contains(buf.String(), "partial") {
		t.Errorf("expected stream to contain 'partial', got: %q", buf.String())
	}
}

// TestChatCompletions_ContextCancellation verifies that cancelling the caller's
// context promptly aborts the upstream HTTP request rather than waiting for the
// global client timeout.
func TestChatCompletions_ContextCancellation(t *testing.T) {
	reqReceived := make(chan struct{})
	testDone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(reqReceived)
		// Block until the test is done — simulates a slow upstream that never
		// responds.  We use testDone instead of time.Sleep so that
		// srv.Close() doesn't hang waiting for the handler to finish.
		<-testDone
	}))
	defer srv.Close()
	defer close(testDone) // unblocks handler so srv.Close() can drain

	c := newTestClient(t, srv.URL)
	req := &ChatCompletionRequest{Model: "qwen-turbo"}

	ctx, cancel := context.WithCancel(context.Background())

	errCh := make(chan error, 1)
	go func() {
		_, err := c.ChatCompletions(ctx, req)
		errCh <- err
	}()

	// Wait for the upstream request to arrive, then cancel the caller context.
	<-reqReceived
	cancel()

	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("expected error after context cancellation, got nil")
		}
		if !strings.Contains(err.Error(), "context canceled") {
			t.Errorf("expected context canceled error, got: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ChatCompletions did not return within 5s after context cancellation")
	}
}

// TestStreamChatCompletions_ContextCancellation verifies that cancelling the
// caller's context during a streaming request stops the SSE read loop.
func TestStreamChatCompletions_ContextCancellation(t *testing.T) {
	reqReceived := make(chan struct{})
	testDone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		close(reqReceived)
		// Block until the test is done.
		<-testDone
	}))
	defer srv.Close()
	defer close(testDone) // unblocks handler so srv.Close() can drain

	c := newTestClient(t, srv.URL)
	req := &ChatCompletionRequest{Model: "qwen-turbo"}

	ctx, cancel := context.WithCancel(context.Background())

	var buf bytes.Buffer
	errCh := make(chan error, 1)
	go func() {
		errCh <- c.StreamChatCompletions(ctx, req, &buf)
	}()

	<-reqReceived
	cancel()

	select {
	case err := <-errCh:
		// Error may be nil (scanner returns nil on EOF) or a context error.
		// Either way, the call must return promptly — which we verify via the timeout.
		_ = err
	case <-time.After(5 * time.Second):
		t.Fatal("StreamChatCompletions did not return within 5s after context cancellation")
	}
}

// TestChatCompletions_Success verifies that a successful chat completion returns
// the response and updates request count and token usage.
func TestChatCompletions_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		resp := ChatCompletionResponse{
			ID:      "chatcmpl-test",
			Object:  "chat.completion",
			Created: time.Now().Unix(),
			Model:   "qwen-turbo",
			Choices: []Choice{
				{
					Index: 0,
					Message: &Message{
						Role:    "assistant",
						Content: json.RawMessage(`"Hello, world!"`),
					},
					FinishReason: "stop",
				},
			},
			Usage: &Usage{
				PromptTokens:     10,
				CompletionTokens: 5,
				TotalTokens:      15,
			},
		}
		json.NewEncoder(w).Encode(resp) //nolint:errcheck // test helper
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	req := &ChatCompletionRequest{
		Model:    "qwen-turbo",
		Messages: []Message{{Role: "user", Content: json.RawMessage(`"hi"`)}},
	}

	resp, err := c.ChatCompletions(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify response fields
	if resp.ID != "chatcmpl-test" {
		t.Errorf("expected ID 'chatcmpl-test', got %q", resp.ID)
	}
	if len(resp.Choices) != 1 {
		t.Errorf("expected 1 choice, got %d", len(resp.Choices))
	}
	if resp.Usage == nil {
		t.Fatal("expected usage to be present")
	}
	if resp.Usage.PromptTokens != 10 || resp.Usage.CompletionTokens != 5 {
		t.Errorf("expected usage (10, 5), got (%d, %d)", resp.Usage.PromptTokens, resp.Usage.CompletionTokens)
	}

	// Verify stats were updated
	reqCount := c.mgr.GetRequestCount("test-acct")
	if reqCount != 1 {
		t.Errorf("expected request count 1, got %d", reqCount)
	}
	inTokens, outTokens := c.mgr.GetTokenUsage("test-acct")
	if inTokens != 10 || outTokens != 5 {
		t.Errorf("expected token usage (10, 5), got (%d, %d)", inTokens, outTokens)
	}
}

// TestChatCompletions_AccountRotationOnAuthError verifies that when the first
// account returns a 401 auth error, the client rotates to the second account.
func TestChatCompletions_AccountRotationOnAuthError(t *testing.T) {
	var callCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := callCount.Add(1)
		if n == 1 {
			// First call: 401 with invalid API key.
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"code":"invalid_api_key","message":"Invalid API key"}}`) //nolint:errcheck // test helper
			return
		}
		// Second call: success.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		resp := ChatCompletionResponse{
			ID:      "chatcmpl-test",
			Object:  "chat.completion",
			Created: time.Now().Unix(),
			Model:   "qwen-turbo",
			Choices: []Choice{
				{
					Index:        0,
					Message:      &Message{Role: "assistant", Content: json.RawMessage(`"ok"`)},
					FinishReason: "stop",
				},
			},
		}
		json.NewEncoder(w).Encode(resp) //nolint:errcheck // test helper
	}))
	defer srv.Close()

	// Create client with two accounts.
	db := newTestDB(t)
	log := slog.Default()
	mgr, err := state.New(db, "", log)
	if err != nil {
		t.Fatalf("state.New: %v", err)
	}
	mgr.SetAccount(&state.AccountCredentials{
		ID:          "acct-1",
		AccessToken: "tok-1",
		ResourceURL: srv.URL,
		ExpiryDate:  9999999999999,
	})
	mgr.SetAccount(&state.AccountCredentials{
		ID:          "acct-2",
		AccessToken: "tok-2",
		ResourceURL: srv.URL,
		ExpiryDate:  9999999999998,
	})

	cfg := &config.Config{}
	c := NewClient(cfg, mgr, log)

	req := &ChatCompletionRequest{Model: "qwen-turbo"}
	resp, err := c.ChatCompletions(context.Background(), req)
	if err != nil {
		t.Fatalf("expected success after rotation, got error: %v", err)
	}

	// Verify we made 2 calls.
	if callCount.Load() != 2 {
		t.Errorf("expected 2 calls, got %d", callCount.Load())
	}
	// Verify response is OK.
	if len(resp.Choices) != 1 {
		t.Errorf("expected 1 choice, got %d", len(resp.Choices))
	}
	// Verify first account was marked as failed.
	if !mgr.IsAccountFailed("acct-1") {
		t.Error("expected acct-1 to be marked as failed")
	}
}

// TestChatCompletions_AccountRotationOnQuotaError verifies account rotation
// on 429 quota errors.
func TestChatCompletions_AccountRotationOnQuotaError(t *testing.T) {
	var callCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := callCount.Add(1)
		if n == 1 {
			// First call: 429 quota exceeded.
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"error":{"code":"quota_exceeded","message":"Insufficient quota"}}`) //nolint:errcheck // test helper
			return
		}
		// Second call: success.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		resp := ChatCompletionResponse{
			ID:      "chatcmpl-test",
			Object:  "chat.completion",
			Created: time.Now().Unix(),
			Model:   "qwen-turbo",
			Choices: []Choice{
				{
					Index:        0,
					Message:      &Message{Role: "assistant", Content: json.RawMessage(`"ok"`)},
					FinishReason: "stop",
				},
			},
		}
		json.NewEncoder(w).Encode(resp) //nolint:errcheck // test helper
	}))
	defer srv.Close()

	db := newTestDB(t)
	log := slog.Default()
	mgr, err := state.New(db, "", log)
	if err != nil {
		t.Fatalf("state.New: %v", err)
	}
	mgr.SetAccount(&state.AccountCredentials{
		ID:          "acct-1",
		AccessToken: "tok-1",
		ResourceURL: srv.URL,
		ExpiryDate:  9999999999999,
	})
	mgr.SetAccount(&state.AccountCredentials{
		ID:          "acct-2",
		AccessToken: "tok-2",
		ResourceURL: srv.URL,
		ExpiryDate:  9999999999998,
	})

	cfg := &config.Config{}
	c := NewClient(cfg, mgr, log)

	req := &ChatCompletionRequest{Model: "qwen-turbo"}
	resp, err := c.ChatCompletions(context.Background(), req)
	if err != nil {
		t.Fatalf("expected success after rotation, got error: %v", err)
	}

	if callCount.Load() != 2 {
		t.Errorf("expected 2 calls, got %d", callCount.Load())
	}
	if len(resp.Choices) != 1 {
		t.Errorf("expected 1 choice, got %d", len(resp.Choices))
	}
	if !mgr.IsAccountFailed("acct-1") {
		t.Error("expected acct-1 to be marked as failed")
	}
}

// TestChatCompletions_AllAccountsFail verifies that when all accounts fail,
// the error wraps "all N attempts failed".
func TestChatCompletions_AllAccountsFail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// All calls fail with 500.
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"error":{"code":"server_error","message":"failed"}}`) //nolint:errcheck // test helper
	}))
	defer srv.Close()

	db := newTestDB(t)
	log := slog.Default()
	mgr, err := state.New(db, "", log)
	if err != nil {
		t.Fatalf("state.New: %v", err)
	}
	mgr.SetAccount(&state.AccountCredentials{
		ID:          "acct-1",
		AccessToken: "tok-1",
		ResourceURL: srv.URL,
		ExpiryDate:  9999999999999,
	})
	mgr.SetAccount(&state.AccountCredentials{
		ID:          "acct-2",
		AccessToken: "tok-2",
		ResourceURL: srv.URL,
		ExpiryDate:  9999999999998,
	})

	cfg := &config.Config{}
	c := NewClient(cfg, mgr, log)

	req := &ChatCompletionRequest{Model: "qwen-turbo"}
	_, err = c.ChatCompletions(context.Background(), req)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "all 2 attempts failed") {
		t.Errorf("expected error to contain 'all 2 attempts failed', got: %v", err)
	}
}

// TestStreamChatCompletions_Success verifies streaming SSE response is
// correctly parsed and usage is tracked.
func TestStreamChatCompletions_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, ssePayload( //nolint:errcheck // test helper
			`data: {"id":"1","choices":[{"delta":{"content":"hello"}}]}`,
			`data: {"id":"1","choices":[{"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":20}}`,
			`data: [DONE]`,
		))
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	var buf bytes.Buffer
	req := &ChatCompletionRequest{Model: "qwen-turbo"}

	err := c.StreamChatCompletions(context.Background(), req, &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify content was written.
	if !strings.Contains(buf.String(), "hello") {
		t.Errorf("expected stream to contain 'hello', got: %q", buf.String())
	}
	if !strings.Contains(buf.String(), "[DONE]") {
		t.Errorf("expected stream to contain '[DONE]', got: %q", buf.String())
	}

	// Verify usage was tracked.
	inTokens, outTokens := c.mgr.GetTokenUsage("test-acct")
	if inTokens != 10 || outTokens != 20 {
		t.Errorf("expected token usage (10, 20), got (%d, %d)", inTokens, outTokens)
	}

	// Verify request count was incremented.
	reqCount := c.mgr.GetRequestCount("test-acct")
	if reqCount != 1 {
		t.Errorf("expected request count 1, got %d", reqCount)
	}
}

// TestStreamChatCompletions_SSEParsing verifies that multi-line SSE payloads
// are correctly forwarded with double newlines.
func TestStreamChatCompletions_SSEParsing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		// Write multiple data lines.
		fmt.Fprint(w, "data: line1\n\n")  //nolint:errcheck // test helper
		fmt.Fprint(w, "data: line2\n\n")  //nolint:errcheck // test helper
		fmt.Fprint(w, "data: line3\n\n")  //nolint:errcheck // test helper
		fmt.Fprint(w, "data: [DONE]\n\n") //nolint:errcheck // test helper
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	var buf bytes.Buffer
	req := &ChatCompletionRequest{Model: "qwen-turbo"}

	err := c.StreamChatCompletions(context.Background(), req, &buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify all lines are present with double newline formatting.
	if !strings.Contains(buf.String(), "data: line1\n\n") {
		t.Error("expected 'data: line1\\n\\n' in output")
	}
	if !strings.Contains(buf.String(), "data: line2\n\n") {
		t.Error("expected 'data: line2\\n\\n' in output")
	}
	if !strings.Contains(buf.String(), "data: line3\n\n") {
		t.Error("expected 'data: line3\\n\\n' in output")
	}
}

// TestReadAPIError_ValidJSON verifies that valid JSON error responses are
// correctly parsed into APIError.
func TestReadAPIError_ValidJSON(t *testing.T) {
	body := `{"error":{"code":"quota_exceeded","message":"Over quota"}}`
	req, _ := http.NewRequest("GET", "http://test", strings.NewReader(body))
	resp := &http.Response{
		StatusCode: 429,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}

	err := readAPIError(resp)
	if err.StatusCode != 429 {
		t.Errorf("expected status 429, got %d", err.StatusCode)
	}
	if err.Code != "quota_exceeded" {
		t.Errorf("expected code 'quota_exceeded', got %q", err.Code)
	}
	if !strings.Contains(err.Message, "Over quota") {
		t.Errorf("expected message to contain 'Over quota', got %q", err.Message)
	}
}

// TestReadAPIError_InvalidJSON verifies that non-JSON error bodies result
// in an APIError with "body not JSON" message.
func TestReadAPIError_InvalidJSON(t *testing.T) {
	body := "not json at all"
	req, _ := http.NewRequest("GET", "http://test", strings.NewReader(body))
	resp := &http.Response{
		StatusCode: 500,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}

	err := readAPIError(resp)
	if err.StatusCode != 500 {
		t.Errorf("expected status 500, got %d", err.StatusCode)
	}
	if !strings.Contains(err.Message, "body not JSON") {
		t.Errorf("expected message to contain 'body not JSON', got %q", err.Message)
	}
}

// roundTripFunc is a helper for custom http.RoundTripper implementation.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// TestWebSearch_Success verifies that WebSearch correctly calls the endpoint
// and parses the response.
func TestWebSearch_Success(t *testing.T) {
	// WebSearch uses a hardcoded URL, so we use a custom transport.
	var capturedReqBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read body before it's consumed.
		var buf bytes.Buffer
		if _, err := buf.ReadFrom(r.Body); err != nil {
			t.Logf("failed to read body: %v", err)
			return
		}
		capturedReqBody = buf.Bytes()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"results":["result1","result2"]}`) //nolint:errcheck // test helper
	}))
	defer srv.Close()

	// Create a client that will use our custom transport to intercept the request.
	db := newTestDB(t)
	log := slog.Default()
	mgr, err := state.New(db, "", log)
	if err != nil {
		t.Fatalf("state.New: %v", err)
	}
	mgr.SetAccount(&state.AccountCredentials{
		ID:          "test-acct",
		AccessToken: "tok-test",
		ResourceURL: "", // won't be used - we intercept
		ExpiryDate:  9999999999999,
	})

	cfg := &config.Config{}
	c := NewClient(cfg, mgr, log)

	// Override the httpClient transport to intercept and redirect to our test server.
	c.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		// Rewrite the URL to point to our test server.
		r.URL.Scheme = "http"
		r.URL.Host = strings.TrimPrefix(srv.URL, "http://")
		return http.DefaultTransport.RoundTrip(r)
	})

	result, err := c.WebSearch(context.Background(), "test query", 1, 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify request body.
	var reqBody WebSearchRequest
	if err := json.Unmarshal(capturedReqBody, &reqBody); err != nil {
		t.Fatalf("failed to decode request body: %v", err)
	}
	if reqBody.Query != "test query" {
		t.Errorf("expected query 'test query', got %q", reqBody.Query)
	}
	if reqBody.Page != 1 || reqBody.Rows != 10 {
		t.Errorf("expected page=1 rows=10, got page=%d rows=%d", reqBody.Page, reqBody.Rows)
	}

	// Verify response.
	var results json.RawMessage
	if err := json.Unmarshal(result, &results); err != nil {
		t.Fatalf("failed to unmarshal result: %v", err)
	}
}

// TestNormalizeModel verifies model alias mapping.
func TestNormalizeModel(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"qwen3.5-plus", "coder-model"},
		{"qwen3-coder-plus", "coder-model"},
		{"qwen-turbo", "qwen-turbo"},       // unknown, unchanged
		{"qwen-plus", "qwen-plus"},         // unknown, unchanged
		{"unknown-model", "unknown-model"}, // unknown, unchanged
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			result := normalizeModel(tc.input)
			if result != tc.expected {
				t.Errorf("normalizeModel(%q) = %q, want %q", tc.input, result, tc.expected)
			}
		})
	}
}

// TestApiBase verifies the apiBase helper function.
func TestApiBase(t *testing.T) {
	tests := []struct {
		acc      *state.AccountCredentials
		expected string
	}{
		{
			&state.AccountCredentials{ResourceURL: ""},
			DefaultAPIBaseURL,
		},
		{
			&state.AccountCredentials{ResourceURL: "example.com"},
			"https://example.com/v1",
		},
		{
			&state.AccountCredentials{ResourceURL: "https://example.com/"},
			"https://example.com/v1",
		},
		{
			&state.AccountCredentials{ResourceURL: "http://localhost:8080"},
			"http://localhost:8080/v1",
		},
		{
			&state.AccountCredentials{ResourceURL: "https://api.example.com/custom"},
			"https://api.example.com/custom/v1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.acc.ResourceURL, func(t *testing.T) {
			result := apiBase(tc.acc)
			if result != tc.expected {
				t.Errorf("apiBase(%q) = %q, want %q", tc.acc.ResourceURL, result, tc.expected)
			}
		})
	}
}
