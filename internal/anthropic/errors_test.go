package anthropic_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/polystree/qwen-code-oai-proxy/internal/anthropic"
	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
)

func TestMapHTTPStatusToErrorType(t *testing.T) {
	tests := []struct {
		name         string
		statusCode   int
		expectedType string
	}{
		{"400 Bad Request", 400, "invalid_request_error"},
		{"401 Unauthorized", 401, "authentication_error"},
		{"403 Forbidden", 403, "permission_error"},
		{"404 Not Found", 404, "not_found_error"},
		{"429 Too Many Requests", 429, "rate_limit_error"},
		{"500 Internal Server Error", 500, "api_error"},
		{"529 Overloaded", 529, "overloaded_error"},
		{"503 Service Unavailable (default)", 503, "api_error"},
		{"418 I'm a teapot (unknown)", 418, "api_error"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := anthropic.MapHTTPStatusToErrorType(tt.statusCode)
			if result != tt.expectedType {
				t.Errorf("MapHTTPStatusToErrorType(%d) = %q, want %q", tt.statusCode, result, tt.expectedType)
			}
		})
	}
}

func TestTranslateAPIError(t *testing.T) {
	tests := []struct {
		name           string
		err            error
		expectedStatus int
		expectedType   string
		expectedMsg    string
	}{
		{
			name:           "401 authentication error",
			err:            &qwen.APIError{StatusCode: 401, Message: "invalid api key"},
			expectedStatus: 401,
			expectedType:   "authentication_error",
			expectedMsg:    "invalid api key",
		},
		{
			name:           "429 rate limit error",
			err:            &qwen.APIError{StatusCode: 429, Message: "rate limited"},
			expectedStatus: 429,
			expectedType:   "rate_limit_error",
			expectedMsg:    "rate limited",
		},
		{
			name:           "500 API error with empty message",
			err:            &qwen.APIError{StatusCode: 500, Message: ""},
			expectedStatus: 500,
			expectedType:   "api_error",
			expectedMsg:    "API 500: ", // err.Error() fallback
		},
		{
			name:           "wrapped APIError",
			err:            fmt.Errorf("all attempts: %w", &qwen.APIError{StatusCode: 429, Message: "rate limited"}),
			expectedStatus: 429,
			expectedType:   "rate_limit_error",
			expectedMsg:    "rate limited",
		},
		{
			name:           "plain error returns 502",
			err:            errors.New("connection refused"),
			expectedStatus: 502,
			expectedType:   "api_error",
			expectedMsg:    "connection refused",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			statusCode, errorType, message := anthropic.TranslateAPIError(tt.err)
			if statusCode != tt.expectedStatus {
				t.Errorf("TranslateAPIError() statusCode = %d, want %d", statusCode, tt.expectedStatus)
			}
			if errorType != tt.expectedType {
				t.Errorf("TranslateAPIError() errorType = %q, want %q", errorType, tt.expectedType)
			}
			if message != tt.expectedMsg {
				t.Errorf("TranslateAPIError() message = %q, want %q", message, tt.expectedMsg)
			}
		})
	}
}

func TestWriteError(t *testing.T) {
	w := httptest.NewRecorder()
	anthropic.WriteError(w, 401, "authentication_error", "bad key")

	// Verify status code
	if w.Code != 401 {
		t.Errorf("WriteError() status code = %d, want 401", w.Code)
	}

	// Verify content-type
	contentType := w.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("WriteError() Content-Type = %q, want %q", contentType, "application/json")
	}

	// Verify body
	var resp anthropic.ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	if resp.Type != "error" {
		t.Errorf("WriteError() Type = %q, want %q", resp.Type, "error")
	}
	if resp.Error.Type != "authentication_error" {
		t.Errorf("WriteError() Error.Type = %q, want %q", resp.Error.Type, "authentication_error")
	}
	if resp.Error.Message != "bad key" {
		t.Errorf("WriteError() Error.Message = %q, want %q", resp.Error.Message, "bad key")
	}

	// Verify exact JSON output (json encoder adds trailing newline)
	expectedBody := `{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`
	body := w.Body.String()
	if body != expectedBody && body != expectedBody+"\n" {
		t.Errorf("WriteError() body = %q, want %q", body, expectedBody)
	}
}

func TestWriteStreamError(t *testing.T) {
	var buf bytes.Buffer
	err := anthropic.WriteStreamError(&buf, "api_error", "upstream failed")
	if err != nil {
		t.Fatalf("WriteStreamError() error = %v", err)
	}

	output := buf.String()

	// Verify output starts with correct SSE event format
	expectedPrefix := "event: error\ndata: "
	if len(output) < len(expectedPrefix) || output[:len(expectedPrefix)] != expectedPrefix {
		t.Errorf("WriteStreamError() output = %q, should start with %q", output, expectedPrefix)
	}

	// Verify the data portion is valid JSON
	dataPortion := output[len(expectedPrefix):]
	var resp anthropic.ErrorResponse
	if err := json.Unmarshal([]byte(dataPortion), &resp); err != nil {
		t.Fatalf("WriteStreamError() data is not valid JSON: %v", err)
	}

	// Verify error details
	if resp.Type != "error" {
		t.Errorf("WriteStreamError() Type = %q, want %q", resp.Type, "error")
	}
	if resp.Error.Type != "api_error" {
		t.Errorf("WriteStreamError() Error.Type = %q, want %q", resp.Error.Type, "api_error")
	}
	if resp.Error.Message != "upstream failed" {
		t.Errorf("WriteStreamError() Error.Message = %q, want %q", resp.Error.Message, "upstream failed")
	}

	// Verify it ends with double newline (SSE terminator)
	if output[len(output)-2:] != "\n\n" {
		t.Errorf("WriteStreamError() should end with \\n\\n, got %q", output[len(output)-2:])
	}
}
