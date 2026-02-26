package anthropic

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
)

const errTypeAPI = "api_error"

// ErrorResponse is the Anthropic error format.
type ErrorResponse struct {
	Type  string      `json:"type"` // always "error"
	Error ErrorDetail `json:"error"`
}

type ErrorDetail struct {
	Type    string `json:"type"` // "invalid_request_error", "authentication_error", "permission_error", "not_found_error", "rate_limit_error", "api_error", "overloaded_error"
	Message string `json:"message"`
}

// WriteError writes an Anthropic-formatted error response.
func WriteError(w http.ResponseWriter, status int, errType, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	//nolint:errcheck // encoding/json: Encode writes directly to w; error is always nil or context-related
	json.NewEncoder(w).Encode(ErrorResponse{
		Type: "error",
		Error: ErrorDetail{
			Type:    errType,
			Message: message,
		},
	})
}

// MapHTTPStatusToErrorType maps HTTP status codes to Anthropic error types.
func MapHTTPStatusToErrorType(status int) string {
	switch status {
	case 400:
		return "invalid_request_error"
	case 401:
		return "authentication_error"
	case 403:
		return "permission_error"
	case 404:
		return "not_found_error"
	case 429:
		return "rate_limit_error"
	case 500:
		return errTypeAPI
	case 529:
		return "overloaded_error"
	default:
		return errTypeAPI
	}
}

// TranslateAPIError extracts error details from a qwen.APIError (if present)
// and maps them to appropriate Anthropic error status code, type, and message.
// For non-APIError errors, it returns a generic 502 api_error.
func TranslateAPIError(err error) (statusCode int, errorType, message string) {
	var apiErr *qwen.APIError
	if errors.As(err, &apiErr) {
		statusCode = apiErr.StatusCode
		errorType = MapHTTPStatusToErrorType(statusCode)
		message = apiErr.Message
		if message == "" {
			message = err.Error()
		}
		return statusCode, errorType, message
	}
	return http.StatusBadGateway, errTypeAPI, err.Error()
}

// WriteStreamError writes an error event to an SSE stream in Anthropic format.
func WriteStreamError(w io.Writer, errorType, message string) error {
	errResp := ErrorResponse{
		Type: "error",
		Error: ErrorDetail{
			Type:    errorType,
			Message: message,
		},
	}
	data, err := json.Marshal(errResp)
	if err != nil {
		return fmt.Errorf("marshal stream error: %w", err)
	}
	_, err = fmt.Fprintf(w, "event: error\ndata: %s\n\n", data)
	return err
}
