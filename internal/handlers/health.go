package handlers

import (
	"net/http"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/internal/httputil"
	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

// Health handles GET /health and returns account status and server metrics.
func Health(mgr StateManager, startTime time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accounts := mgr.ListAccounts()
		accountInfo := make([]map[string]interface{}, 0, len(accounts))

		for _, acc := range accounts {
			status := accountStatus(mgr, acc)
			in, out := mgr.GetTokenUsage(acc.ID)
			accountInfo = append(accountInfo, map[string]interface{}{
				"id":             acc.ID,
				"status":         status,
				"requests_today": mgr.GetRequestCount(acc.ID),
				"tokens_today": map[string]int64{
					"input":  in,
					"output": out,
				},
			})
		}

		httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"status":         "ok",
			"accounts":       accountInfo,
			"uptime_seconds": int(time.Since(startTime).Seconds()),
		})
	}
}

func accountStatus(mgr StateManager, acc *state.AccountCredentials) string {
	if mgr.IsAccountFailed(acc.ID) {
		return "failed"
	}
	if !acc.IsTokenValid() {
		return "expired"
	}
	if acc.ExpiryDate > 0 {
		remaining := time.Until(time.UnixMilli(acc.ExpiryDate))
		if remaining < 10*time.Minute {
			return "expiring_soon"
		}
	}
	return "healthy"
}
