// Package handlers contains net/http handler constructors for all proxy endpoints.
package handlers

import (
	"net/http"

	"github.com/polystree/qwen-code-oai-proxy/internal/httputil"
)

// notFound is a simple 404 handler for the catch-all route.
func NotFound() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		httputil.WriteError(w, http.StatusNotFound, "not_found", "route not found: "+r.URL.Path)
	}
}
