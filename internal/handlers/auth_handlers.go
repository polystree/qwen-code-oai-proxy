package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/polystree/qwen-code-oai-proxy/internal/httputil"
)

// AuthInitiate handles POST /auth/initiate.
// It starts the OAuth 2.0 device-code flow and returns the user-facing URL and code.
func AuthInitiate(authClient AuthClient) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		flow, err := authClient.InitiateDeviceFlow(r.Context())
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "auth_error", err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, flow)
	}
}

// AuthPoll handles POST /auth/poll.
// It polls the token endpoint and, on success, persists the credentials.
func AuthPoll(authClient AuthClient, mgr StateManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10) // 64 KB
		var req struct {
			DeviceCode   string `json:"device_code"`
			CodeVerifier string `json:"code_verifier"`
			AccountID    string `json:"account_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				httputil.WriteError(w, http.StatusRequestEntityTooLarge, "request_too_large", "request body exceeds 64 KB limit")
				return
			}
			httputil.WriteError(w, http.StatusBadRequest, "invalid_request_body", err.Error())
			return
		}
		if req.DeviceCode == "" || req.CodeVerifier == "" {
			httputil.WriteError(w, http.StatusBadRequest, "missing_parameter", "device_code and code_verifier are required")
			return
		}
		if req.AccountID == "" {
			req.AccountID = "default"
		}

		creds, err := authClient.PollForToken(r.Context(), req.DeviceCode, req.CodeVerifier)
		if err != nil {
			httputil.WriteError(w, http.StatusUnauthorized, "auth_error", err.Error())
			return
		}
		creds.ID = req.AccountID
		mgr.SetAccount(creds)

		// Persist immediately so the server survives a restart.
		if err := mgr.Flush(r.Context()); err != nil {
			// Undo the in-memory activation since we failed to persist.
			mgr.RemoveAccount(creds.ID)
			httputil.WriteError(w, http.StatusInternalServerError, "persist_error", "authenticated but failed to save: "+err.Error())
			return
		}

		httputil.WriteJSON(w, http.StatusOK, map[string]string{
			"status":     "authenticated",
			"account_id": creds.ID,
		})
	}
}
