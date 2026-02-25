// Package mcp implements the Model Context Protocol over SSE + JSON-RPC 2.0.
//
// Protocol flow:
//  1. Client connects via GET /mcp – receives an SSE stream.
//     The first event is `endpoint`, whose data is the POST URL including the
//     sessionId the client must use.
//  2. Client sends JSON-RPC 2.0 requests to POST /mcp?sessionId=<id>.
//     Responses are forwarded back through the SSE stream (or returned directly
//     if no session is found).
package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/polystree/qwen-code-oai-proxy/internal/config"
	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
)

// QwenClient defines the subset of qwen.Client used by the MCP handler.
type QwenClient interface {
	ChatCompletions(ctx context.Context, req *qwen.ChatCompletionRequest) (*qwen.ChatCompletionResponse, error)
	StreamChatCompletions(ctx context.Context, req *qwen.ChatCompletionRequest, w io.Writer) error
	WebSearch(ctx context.Context, query string, page, rows int) (json.RawMessage, error)
}

var _ QwenClient = (*qwen.Client)(nil)

// ── JSON-RPC 2.0 wire types ───────────────────────────────────────────────────

type jsonrpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	ID      json.RawMessage `json:"id"`
}

type jsonrpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonrpcError   `json:"error,omitempty"`
	ID      json.RawMessage `json:"id"`
}

type jsonrpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type webSearchArgs struct {
	Query string `json:"query"`
	Page  int    `json:"page"`
	Rows  int    `json:"rows"`
}

// ── SSE session ───────────────────────────────────────────────────────────────

type session struct {
	msgCh  chan []byte   // outbound messages to write to the SSE stream
	doneCh chan struct{} // closed when the SSE connection closes
}

// ── Handler ───────────────────────────────────────────────────────────────────

// Handler serves MCP over SSE (GET /mcp) and JSON-RPC 2.0 (POST /mcp).
type Handler struct {
	cfg      *config.Config
	client   QwenClient
	log      *slog.Logger
	sessions sync.Map // map[sessionID string]*session
}

// New creates a Handler.
func New(cfg *config.Config, client QwenClient, log *slog.Logger) *Handler {
	return &Handler{cfg: cfg, client: client, log: log}
}

// randHex returns n random bytes hex-encoded (2n characters).
func randHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("crypto/rand: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// ── SSE endpoint ──────────────────────────────────────────────────────────────

// ServeSSE handles GET /mcp. It opens an SSE session, delivers the `endpoint`
// event so the client knows the POST URL, then streams JSON-RPC responses until
// the client disconnects.
func (h *Handler) ServeSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	sessionID := r.URL.Query().Get("sessionId")
	if sessionID == "" {
		var err error
		sessionID, err = randHex(8) // 16 hex chars
		if err != nil {
			h.log.Error("failed to generate session ID", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	// Deliver the endpoint event.
	fmt.Fprintf(w, "event: endpoint\ndata: /mcp?sessionId=%s\n\n", sessionID) //nolint:errcheck // best-effort SSE write
	flusher.Flush()

	sess := &session{
		msgCh:  make(chan []byte, 4),
		doneCh: make(chan struct{}),
	}
	h.sessions.Store(sessionID, sess)
	defer func() {
		close(sess.doneCh)
		h.sessions.Delete(sessionID)
		h.log.Debug("mcp session closed", "sessionId", sessionID)
	}()

	h.log.Debug("mcp session opened", "sessionId", sessionID)

	for {
		select {
		case msg := <-sess.msgCh:
			fmt.Fprintf(w, "data: %s\n\n", msg) //nolint:errcheck // best-effort SSE write
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// ── JSON-RPC endpoint ─────────────────────────────────────────────────────────

// ServeJSONRPC handles POST /mcp. It authenticates, parses the JSON-RPC request,
// dispatches it, then delivers the response through the caller's SSE session (if
// one exists) or directly as a JSON body.
func (h *Handler) ServeJSONRPC(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close() //nolint:errcheck // best-effort cleanup

	// Auth – the MCP handler checks credentials itself (middleware is bypassed).
	if h.cfg.HasAPIKey() {
		key := ""
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			key = strings.TrimPrefix(auth, "Bearer ")
		} else {
			key = r.Header.Get("x-api-key")
		}
		if !h.cfg.IsValidAPIKey(key) {
			h.respondOrSSE(w, r, http.StatusUnauthorized, jsonrpcResponse{
				JSONRPC: "2.0",
				Error:   &jsonrpcError{Code: -32001, Message: "Unauthorized"},
				ID:      json.RawMessage("null"),
			})
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MB
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			h.writeJSON(w, http.StatusRequestEntityTooLarge, jsonrpcResponse{
				JSONRPC: "2.0",
				Error:   &jsonrpcError{Code: -32700, Message: "Request entity too large"},
				ID:      json.RawMessage("null"),
			})
			return
		}
		h.writeJSON(w, http.StatusBadRequest, jsonrpcResponse{
			JSONRPC: "2.0",
			Error:   &jsonrpcError{Code: -32700, Message: "Parse error"},
			ID:      json.RawMessage("null"),
		})
		return
	}

	var req jsonrpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		h.writeJSON(w, http.StatusBadRequest, jsonrpcResponse{
			JSONRPC: "2.0",
			Error:   &jsonrpcError{Code: -32700, Message: "Parse error: " + err.Error()},
			ID:      json.RawMessage("null"),
		})
		return
	}

	if req.JSONRPC != "2.0" {
		h.respondOrSSE(w, r, http.StatusBadRequest, jsonrpcResponse{
			JSONRPC: "2.0",
			Error:   &jsonrpcError{Code: -32600, Message: `Invalid Request: jsonrpc must be "2.0"`},
			ID:      req.ID,
		})
		return
	}

	resp := h.dispatch(r, req)
	h.respondOrSSE(w, r, httpStatus(resp), resp)
}

// dispatch routes a validated JSON-RPC 2.0 request.
func (h *Handler) dispatch(r *http.Request, req jsonrpcRequest) jsonrpcResponse {
	ok := func(result any) jsonrpcResponse {
		return jsonrpcResponse{JSONRPC: "2.0", Result: result, ID: req.ID}
	}
	fail := func(code int, msg string) jsonrpcResponse {
		return jsonrpcResponse{JSONRPC: "2.0", Error: &jsonrpcError{Code: code, Message: msg}, ID: req.ID}
	}

	switch req.Method {

	case "initialize":
		return ok(map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "qwen-proxy-mcp-server",
				"version": "1.0.0",
			},
		})

	case "tools/list":
		return ok(map[string]any{
			"tools": []map[string]any{
				{
					"name":        "web_search",
					"description": "Search the web and return structured results.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"query": map[string]any{
								"type":        "string",
								"description": "Search query",
							},
							"page": map[string]any{
								"type":        "number",
								"description": "Page number (1-based)",
								"minimum":     1,
							},
							"rows": map[string]any{
								"type":        "number",
								"description": "Number of results per page",
								"minimum":     1,
								"maximum":     100,
							},
						},
						"required": []string{"query"},
					},
				},
			},
		})

	case "tools/call":
		var p toolCallParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(-32602, "Invalid params: "+err.Error())
		}
		if p.Name != "web_search" {
			return fail(-32601, "Tool not found: "+p.Name)
		}

		var args webSearchArgs
		if len(p.Arguments) > 0 {
			if err := json.Unmarshal(p.Arguments, &args); err != nil {
				return fail(-32602, "Invalid arguments: "+err.Error())
			}
		}
		if strings.TrimSpace(args.Query) == "" {
			return fail(-32602, "Invalid params: query is required")
		}
		if args.Page < 1 {
			args.Page = 1
		}
		if args.Rows < 1 {
			args.Rows = 10
		}

		raw, err := h.client.WebSearch(r.Context(), args.Query, args.Page, args.Rows)
		if err != nil {
			h.log.Error("mcp web_search error", "err", err)
			return fail(-32603, "Internal error: "+err.Error())
		}

		var pretty bytes.Buffer
		if indentErr := json.Indent(&pretty, raw, "", "  "); indentErr != nil {
			pretty.Write(raw) // fallback: raw JSON
		}
		return ok(map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": pretty.String()},
			},
		})

	default:
		return fail(-32601, "Method not found: "+req.Method)
	}
}

// respondOrSSE sends resp through the SSE session when one exists for the
// request's sessionId; otherwise writes a direct JSON HTTP response.
func (h *Handler) respondOrSSE(w http.ResponseWriter, r *http.Request, statusCode int, resp jsonrpcResponse) {
	data, err := json.Marshal(resp)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	sessionID := r.URL.Query().Get("sessionId")
	if sessionID != "" {
		if v, ok := h.sessions.Load(sessionID); ok {
			sess := v.(*session)
			select {
			case sess.msgCh <- data:
				// Delivered via SSE; acknowledge the POST with 200 + no body.
				w.WriteHeader(http.StatusOK)
				return
			default:
				// Channel full — fall through to direct response.
			}
		}
	}

	h.writeJSON(w, statusCode, resp)
}

// writeJSON writes v as JSON with the given HTTP status.
func (h *Handler) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	//nolint:errcheck // best-effort: headers already sent, cannot recover
	json.NewEncoder(w).Encode(v)
}

// httpStatus maps a JSON-RPC response to an appropriate HTTP status code.
func httpStatus(resp jsonrpcResponse) int {
	if resp.Error == nil {
		return http.StatusOK
	}
	switch resp.Error.Code {
	case -32001:
		return http.StatusUnauthorized
	case -32600, -32700:
		return http.StatusBadRequest
	case -32601, -32602:
		return http.StatusBadRequest
	case -32603:
		return http.StatusInternalServerError
	default:
		return http.StatusInternalServerError
	}
}
