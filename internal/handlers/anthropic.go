package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/polystree/qwen-code-oai-proxy/internal/anthropic"
	"github.com/polystree/qwen-code-oai-proxy/internal/config"
)

// AnthropicMessages handles POST /v1/messages.
// It accepts Anthropic Messages API requests, translates them to the
// OpenAI-compatible format understood by the Qwen backend, and
// returns responses in Anthropic format (both streaming and non-streaming).
func AnthropicMessages(cfg *config.Config, client ChatCompleter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MB

		var req anthropic.MessagesRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				anthropic.WriteError(w, http.StatusRequestEntityTooLarge, "invalid_request_error", "request body exceeds 1 MB limit")
				return
			}
			anthropic.WriteError(w, http.StatusBadRequest, "invalid_request_error", "failed to parse request: "+err.Error())
			return
		}

		// Validate required fields.
		if req.MaxTokens <= 0 {
			anthropic.WriteError(w, http.StatusBadRequest, "invalid_request_error", "max_tokens is required and must be > 0")
			return
		}

		// Translate Anthropic request → OpenAI format.
		openaiReq, err := anthropic.TranslateRequest(&req)
		if err != nil {
			anthropic.WriteError(w, http.StatusBadRequest, "invalid_request_error", "failed to translate request: "+err.Error())
			return
		}

		// Apply config defaults for omitted fields.
		applyDefaults(openaiReq, cfg)

		// Determine streaming.
		if openaiReq.Stream == nil {
			openaiReq.Stream = &cfg.Stream
		}

		if *openaiReq.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Accel-Buffering", "no")

			// Wrap writer in a StreamTranslator to convert OpenAI SSE → Anthropic SSE.
			msgID := "msg_" + openaiReq.Model // placeholder; real ID comes from upstream
			translator := anthropic.NewStreamTranslator(w, openaiReq.Model, msgID)

			if err := client.StreamChatCompletions(r.Context(), openaiReq, translator); err != nil {
				// Headers already sent; inject an error event.
				_, errorType, message := anthropic.TranslateAPIError(err)
				if werr := anthropic.WriteStreamError(w, errorType, message); werr != nil {
					// best-effort; original error is the real concern
					_ = werr
				}
				return
			}
			return
		}

		// Non-streaming: call upstream, translate response.
		resp, err := client.ChatCompletions(r.Context(), openaiReq)
		if err != nil {
			statusCode, errorType, message := anthropic.TranslateAPIError(err)
			anthropic.WriteError(w, statusCode, errorType, message)
			return
		}

		anthropicResp := anthropic.TranslateResponse(resp)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(anthropicResp) //nolint:errcheck // best-effort
	}
}
