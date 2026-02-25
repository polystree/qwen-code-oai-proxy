package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/polystree/qwen-code-oai-proxy/internal/config"
	"github.com/polystree/qwen-code-oai-proxy/internal/httputil"
	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
)

// applyDefaults fills in request fields from config defaults.
func applyDefaults(req *qwen.ChatCompletionRequest, cfg *config.Config) {
	if req.Model == "" {
		req.Model = cfg.DefaultModel
	}
	if req.Temperature == nil {
		t := cfg.DefaultTemperature
		req.Temperature = &t
	}
	if req.MaxTokens == nil {
		m := cfg.DefaultMaxTokens
		req.MaxTokens = &m
	}
	if req.TopP == nil {
		p := cfg.DefaultTopP
		req.TopP = &p
	}
	if req.TopK == nil {
		k := cfg.DefaultTopK
		req.TopK = &k
	}
	if req.RepetitionPenalty == nil {
		rp := cfg.DefaultRepetitionPenalty
		req.RepetitionPenalty = &rp
	}
}

// ChatCompletions handles POST /v1/chat/completions.
// It supports both streaming (SSE) and non-streaming JSON responses.
func ChatCompletions(cfg *config.Config, client ChatCompleter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MB
		var req qwen.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				httputil.WriteError(w, http.StatusRequestEntityTooLarge, "request_too_large", "request body exceeds 1 MB limit")
				return
			}
			httputil.WriteError(w, http.StatusBadRequest, "invalid_request_body", "failed to parse request: "+err.Error())
			return
		}

		// Apply config defaults for omitted fields.
		applyDefaults(&req, cfg)

		// Apply stream default: if client omitted stream, use config default.
		if req.Stream == nil {
			req.Stream = &cfg.Stream
		}

		if *req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Accel-Buffering", "no")

			if err := client.StreamChatCompletions(r.Context(), &req, w); err != nil {
				// Headers already sent; inject an error event.
				//nolint:errcheck // best-effort SSE error event
				fmt.Fprintf(w, "data: {\"error\":{\"type\":\"stream_error\",\"message\":%q}}\n\ndata: [DONE]\n\n", err.Error())
			}
			return
		}

		resp, err := client.ChatCompletions(r.Context(), &req)
		if err != nil {
			httputil.WriteError(w, http.StatusBadGateway, "upstream_error", err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, resp)
	}
}
