package handlers

import (
	"net/http"

	"github.com/polystree/qwen-code-oai-proxy/internal/httputil"
)

// Models handles GET /v1/models and returns the static Qwen model list.
func Models(client ModelLister) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		httputil.WriteJSON(w, http.StatusOK, client.ListModels())
	}
}
