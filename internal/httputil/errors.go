// Package httputil provides shared HTTP helpers used by handlers and middleware.
package httputil

import (
	"encoding/json"
	"net/http"
)

// WriteJSON writes v as JSON with the given status code.
func WriteJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	//nolint:errcheck // best-effort: headers already sent, cannot recover
	json.NewEncoder(w).Encode(v)
}

// WriteError writes an OpenAI-compatible error JSON body.
func WriteError(w http.ResponseWriter, status int, errType, message string) {
	WriteJSON(w, status, map[string]interface{}{
		"error": map[string]string{
			"type":    errType,
			"message": message,
		},
	})
}
