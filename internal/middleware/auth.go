// Package middleware provides net/http middleware for the Qwen proxy.
package middleware

import (
	"net/http"
	"strings"

	"github.com/polystree/qwen-code-oai-proxy/internal/config"
	"github.com/polystree/qwen-code-oai-proxy/internal/httputil"
)

// RequireAuth returns a middleware that validates inbound Bearer tokens or
// x-api-key headers against the configured API keys.  If no API keys are
// configured the middleware is a no-op (open access).
func RequireAuth(cfg *config.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !cfg.HasAPIKey() {
				next.ServeHTTP(w, r)
				return
			}

			key := extractKey(r)
			if key == "" || !cfg.IsValidAPIKey(key) {
				httputil.WriteError(w, http.StatusUnauthorized, "invalid_api_key", "Invalid or missing API key")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// extractKey reads the API key from the Authorization (Bearer) header or
// the x-api-key header.
func extractKey(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); auth != "" {
		if strings.HasPrefix(auth, "Bearer ") {
			return strings.TrimPrefix(auth, "Bearer ")
		}
	}
	return r.Header.Get("x-api-key")
}
