package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/polystree/qwen-code-oai-proxy/internal/httputil"
)

// WebSearch handles POST /v1/web/search.
func WebSearch(client WebSearcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MB
		var req struct {
			Query string `json:"query"`
			Page  int    `json:"page"`
			Rows  int    `json:"rows"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				httputil.WriteError(w, http.StatusRequestEntityTooLarge, "request_too_large", "request body exceeds 1 MB limit")
				return
			}
			httputil.WriteError(w, http.StatusBadRequest, "invalid_request_body", err.Error())
			return
		}
		if req.Query == "" {
			httputil.WriteError(w, http.StatusBadRequest, "missing_parameter", "query is required")
			return
		}
		if req.Rows == 0 {
			req.Rows = 10
		}

		result, err := client.WebSearch(r.Context(), req.Query, req.Page, req.Rows)
		if err != nil {
			httputil.WriteError(w, http.StatusBadGateway, "upstream_error", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		//nolint:errcheck // best-effort: headers already sent
		w.Write(result)
	}
}
