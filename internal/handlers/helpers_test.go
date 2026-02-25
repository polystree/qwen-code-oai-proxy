package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ErrorResponse represents the JSON error response structure.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody represents the error details in the response.
type ErrorBody struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func TestNotFound_ReturnsCorrectStatusAndBody(t *testing.T) {
	// Arrange
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/unknown", http.NoBody)
	handler := NotFound()

	// Act
	handler(w, r)

	// Assert
	if w.Code != http.StatusNotFound {
		t.Errorf("expected status %d, got %d", http.StatusNotFound, w.Code)
	}

	if w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("expected Content-Type application/json, got %s", w.Header().Get("Content-Type"))
	}

	var resp ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	if resp.Error.Type != "not_found" {
		t.Errorf("expected error type 'not_found', got '%s'", resp.Error.Type)
	}

	if !strings.Contains(resp.Error.Message, "/unknown") {
		t.Errorf("expected message to contain '/unknown', got '%s'", resp.Error.Message)
	}
}

func TestNotFound_DifferentPaths(t *testing.T) {
	// Table-driven test cases
	tests := []struct {
		name           string
		path           string
		expectedStatus int
		expectedType   string

		messageCheck func(t *testing.T, message, path string)
	}{
		{
			name:           "root path",
			path:           "/",
			expectedStatus: http.StatusNotFound,
			expectedType:   "not_found",
			messageCheck: func(t *testing.T, message, path string) {
				if !strings.Contains(message, path) {
					t.Errorf("expected message to contain '%s', got '%s'", path, message)
				}
			},
		},
		{
			name:           "nested path",
			path:           "/foo/bar",
			expectedStatus: http.StatusNotFound,
			expectedType:   "not_found",
			messageCheck: func(t *testing.T, message, path string) {
				if !strings.Contains(message, path) {
					t.Errorf("expected message to contain '%s', got '%s'", path, message)
				}
			},
		},
		{
			name:           "api path",
			path:           "/v1/nope",
			expectedStatus: http.StatusNotFound,
			expectedType:   "not_found",
			messageCheck: func(t *testing.T, message, path string) {
				if !strings.Contains(message, path) {
					t.Errorf("expected message to contain '%s', got '%s'", path, message)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, tc.path, http.NoBody)
			handler := NotFound()

			// Act
			handler(w, r)

			// Assert
			if w.Code != tc.expectedStatus {
				t.Errorf("expected status %d, got %d", tc.expectedStatus, w.Code)
			}

			if w.Header().Get("Content-Type") != "application/json" {
				t.Errorf("expected Content-Type application/json, got %s", w.Header().Get("Content-Type"))
			}

			var resp ErrorResponse
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("failed to unmarshal response: %v", err)
			}

			if resp.Error.Type != tc.expectedType {
				t.Errorf("expected error type '%s', got '%s'", tc.expectedType, resp.Error.Type)
			}

			tc.messageCheck(t, resp.Error.Message, tc.path)
		})
	}
}
