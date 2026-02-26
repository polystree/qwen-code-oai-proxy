package qwen

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/internal/config"
	"github.com/polystree/qwen-code-oai-proxy/internal/state"
	"github.com/polystree/qwen-code-oai-proxy/pkg/logger"
)

const (
	// DefaultAPIBaseURL is the Dashscope OpenAI-compatible endpoint.
	DefaultAPIBaseURL = "https://dashscope.aliyuncs.com/compatible-mode/v1"
	// webSearchURL is the Qwen Chat web-search endpoint.
	webSearchURL = "https://chat.qwen.ai/api/v1/indices/plugin/web_search"

	// Per-request timeouts applied via context.WithTimeout so that each call
	// type gets the shortest reasonable deadline independently of the global
	// http.Client (which intentionally has no Timeout set).
	chatCompletionTimeout = 2 * time.Minute  // non-streaming chat
	streamTimeout         = 5 * time.Minute  // streaming SSE (long-running)
	webSearchTimeout      = 30 * time.Second // web-search side-car
)

// QwenModels is the static list of supported model IDs returned by /v1/models.
var QwenModels = []string{
	"qwen3-coder-plus",
	"qwen3-coder-flash",
	"qwen3.5-coder-32b-instruct",
	"qwen3.5-plus",
	"qwen-plus",
	"qwen-turbo",
	"qwen-vl-plus",
}

// ModelAliases maps public-facing model names to the actual API model string.
var ModelAliases = map[string]string{
	"qwen3.5-plus":     "coder-model",
	"qwen3-coder-plus": "coder-model",
}

// ThinkingModels is the set of models that support extended reasoning.
var ThinkingModels = map[string]bool{
	"qwen3.5-plus":     true,
	"qwen3-coder-plus": true,
	"coder-model":      true,
}

// ─── Client ───────────────────────────────────────────────────────────────────

// Client is a Dashscope API client with multi-account rotation, per-request
// retry, and SSE streaming support.
type Client struct {
	cfg           *config.Config
	mgr           *state.Manager
	auth          *AuthClient
	log           *slog.Logger
	httpClient    *http.Client
	roundRobinIdx atomic.Int32
}

// NewClient creates a Client.
func NewClient(cfg *config.Config, mgr *state.Manager, log *slog.Logger) *Client {
	return &Client{
		cfg:        cfg,
		mgr:        mgr,
		auth:       NewAuthClient(cfg),
		log:        log,
		httpClient: &http.Client{}, // no global timeout; per-request via context
	}
}

// Auth returns the underlying AuthClient (used by the scheduler).
func (c *Client) Auth() *AuthClient { return c.auth }

// ─── Account selection ────────────────────────────────────────────────────────

func (c *Client) getNextAccount(ctx context.Context) (*state.AccountCredentials, error) {
	if c.cfg.RoundRobin {
		return c.getRoundRobinAccount(ctx)
	}
	return c.getBestAccount(ctx)
}

// getBestAccount returns the account with the freshest valid token.
func (c *Client) getBestAccount(ctx context.Context) (*state.AccountCredentials, error) {
	accounts := c.mgr.ListAccounts()
	if len(accounts) == 0 {
		return nil, fmt.Errorf("no accounts configured")
	}
	// Freshest first (highest expiry_date)
	sort.Slice(accounts, func(i, j int) bool {
		return accounts[i].ExpiryDate > accounts[j].ExpiryDate
	})
	for _, acc := range accounts {
		if c.mgr.IsAccountFailed(acc.ID) {
			continue
		}
		if !acc.IsTokenValid() {
			refreshed, err := c.refreshToken(ctx, acc)
			if err != nil {
				c.log.Warn("token refresh failed, skipping", "account", acc.ID, "err", err)
				continue
			}
			acc = refreshed
		}
		return acc, nil
	}
	return nil, fmt.Errorf("no healthy accounts available")
}

// getRoundRobinAccount cycles through accounts in a deterministic order.
// The atomic counter advances exactly once per call so that consecutive
// requests rotate predictably even when some accounts are unavailable.
func (c *Client) getRoundRobinAccount(ctx context.Context) (*state.AccountCredentials, error) {
	accounts := c.mgr.ListAccounts()
	if len(accounts) == 0 {
		return nil, fmt.Errorf("no accounts configured")
	}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })

	n := len(accounts)
	// Advance the counter exactly once per request — not per skip.
	startIdx := int(c.roundRobinIdx.Add(1)-1) % n
	for i := 0; i < n; i++ {
		idx := (startIdx + i) % n
		acc := accounts[idx]
		if c.mgr.IsAccountFailed(acc.ID) {
			continue
		}
		if !acc.IsTokenValid() {
			refreshed, err := c.refreshToken(ctx, acc)
			if err != nil {
				c.log.Warn("token refresh failed, trying next", "account", acc.ID, "err", err)
				continue
			}
			acc = refreshed
		}
		return acc, nil
	}
	return nil, fmt.Errorf("no healthy accounts available in round-robin")
}

// refreshToken refreshes creds under the per-account lock so concurrent
// goroutines don't trigger multiple simultaneous refreshes for the same account.
func (c *Client) refreshToken(ctx context.Context, acc *state.AccountCredentials) (*state.AccountCredentials, error) {
	c.mgr.AcquireAccountLock(acc.ID)
	defer c.mgr.ReleaseAccountLock(acc.ID)

	// Re-check after acquiring lock – another goroutine may have refreshed already.
	if current := c.mgr.GetAccount(acc.ID); current != nil && current.IsTokenValid() {
		return current, nil
	}
	refreshed, err := c.auth.RefreshAccessToken(ctx, acc)
	if err != nil {
		return nil, err
	}
	refreshed.ID = acc.ID
	c.mgr.SetAccount(refreshed)
	if err := c.mgr.Flush(ctx); err != nil {
		c.log.Warn("flush after per-request token refresh failed", "account", acc.ID, "err", err)
	}
	return refreshed, nil
}

// ─── Model helpers ────────────────────────────────────────────────────────────

func normalizeModel(model string) string {
	if alias, ok := ModelAliases[model]; ok {
		return alias
	}
	return model
}

func apiBase(acc *state.AccountCredentials) string {
	resURL := acc.ResourceURL
	if resURL == "" {
		return DefaultAPIBaseURL
	}
	if !strings.HasPrefix(resURL, "http://") && !strings.HasPrefix(resURL, "https://") {
		resURL = "https://" + resURL
	}
	return strings.TrimSuffix(resURL, "/") + "/v1"
}

// ─── Chat completions ─────────────────────────────────────────────────────────

// ChatCompletions sends a non-streaming request with automatic retry/rotation.
func (c *Client) ChatCompletions(ctx context.Context, req *ChatCompletionRequest) (*ChatCompletionResponse, error) {
	req.Model = normalizeModel(req.Model)
	maxRetries := max(2, len(c.mgr.ListAccounts()))

	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		acc, err := c.getNextAccount(ctx)
		if err != nil {
			return nil, err
		}

		// Enrich request context with account/model info for the logger middleware.
		if meta := logger.GetRequestMeta(ctx); meta != nil {
			meta.AccountID = acc.ID
			meta.Model = req.Model
		}

		resp, err := c.doChatCompletions(ctx, req, acc)
		if err != nil {
			lastErr = err
			c.handleAccountError(acc, err)
			continue
		}
		c.mgr.IncrementRequestCount(acc.ID)
		if meta := logger.GetRequestMeta(ctx); meta != nil {
			meta.DailyRequestCount = c.mgr.GetRequestCount(acc.ID)
		}
		if resp.Usage != nil {
			c.mgr.AddTokenUsage(acc.ID, int64(resp.Usage.PromptTokens), int64(resp.Usage.CompletionTokens))
		}
		return resp, nil
	}
	return nil, fmt.Errorf("all %d attempts failed: %w", maxRetries, lastErr)
}

func (c *Client) doChatCompletions(ctx context.Context, req *ChatCompletionRequest, acc *state.AccountCredentials) (*ChatCompletionResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, chatCompletionTimeout)
	defer cancel()

	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		apiBase(acc)+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	c.setAuthHeaders(httpReq, acc)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("http: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // best-effort cleanup

	if resp.StatusCode != http.StatusOK {
		return nil, readAPIError(resp)
	}
	var result ChatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &result, nil
}

// ─── Streaming ────────────────────────────────────────────────────────────────

// StreamChatCompletions streams SSE chunks to w.  The caller is responsible for
// setting SSE-appropriate response headers before calling this method.
//
// Retries are only attempted if no data has been written to w yet; once the
// first SSE byte is flushed to the client, retrying would corrupt the stream.
func (c *Client) StreamChatCompletions(ctx context.Context, req *ChatCompletionRequest, w io.Writer) error {
	req.Model = normalizeModel(req.Model)
	streamTrue := true
	req.Stream = &streamTrue
	req.StreamOptions = &StreamOptions{IncludeUsage: true}

	flusher, _ := w.(http.Flusher)
	maxRetries := max(2, len(c.mgr.ListAccounts()))

	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		acc, err := c.getNextAccount(ctx)
		if err != nil {
			return err
		}

		// Enrich request context with account/model/stream info for the logger middleware.
		if meta := logger.GetRequestMeta(ctx); meta != nil {
			meta.AccountID = acc.ID
			meta.Model = req.Model
			meta.Stream = true
		}

		dataSent, err := c.doStreamChatCompletions(ctx, req, acc, w, flusher)
		if err == nil {
			return nil
		}
		lastErr = err
		c.handleAccountError(acc, err)
		// If any data was already written to the client, retrying would
		// produce a corrupted/concatenated SSE stream – bail out.
		if dataSent {
			c.log.Warn("aborting stream retry: data already sent to client",
				"account", acc.ID, "attempt", attempt+1, "err", err)
			return fmt.Errorf("stream failed after partial write: %w", err)
		}
	}
	return fmt.Errorf("all %d stream attempts failed: %w", maxRetries, lastErr)
}

// doStreamChatCompletions performs a single streaming request. It returns
// (dataSent, err) where dataSent is true if any bytes were written to w.
func (c *Client) doStreamChatCompletions(ctx context.Context, req *ChatCompletionRequest, acc *state.AccountCredentials, w io.Writer, flusher http.Flusher) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, streamTimeout)
	defer cancel()

	body, err := json.Marshal(req)
	if err != nil {
		return false, fmt.Errorf("marshal stream request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		apiBase(acc)+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return false, fmt.Errorf("create stream request: %w", err)
	}
	c.setAuthHeaders(httpReq, acc)
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return false, fmt.Errorf("http stream: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // best-effort cleanup

	if resp.StatusCode != http.StatusOK {
		return false, readAPIError(resp)
	}

	c.mgr.IncrementRequestCount(acc.ID)
	if meta := logger.GetRequestMeta(ctx); meta != nil {
		meta.DailyRequestCount = c.mgr.GetRequestCount(acc.ID)
	}

	var dataSent bool
	var totalIn, totalOut int64
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		fmt.Fprintf(w, "%s\n\n", line) //nolint:errcheck // best-effort SSE write
		dataSent = true
		if flusher != nil {
			flusher.Flush()
		}
		// Capture usage from final data chunk
		if strings.HasPrefix(line, "data: ") {
			data := strings.TrimPrefix(line, "data: ")
			if data != "[DONE]" {
				var chunk ChatCompletionResponse
				if json.Unmarshal([]byte(data), &chunk) == nil && chunk.Usage != nil {
					totalIn = int64(chunk.Usage.PromptTokens)
					totalOut = int64(chunk.Usage.CompletionTokens)
				}
			}
		}
	}
	if totalIn > 0 || totalOut > 0 {
		c.mgr.AddTokenUsage(acc.ID, totalIn, totalOut)
	}
	return dataSent, scanner.Err()
}

// ─── Models & Web search ──────────────────────────────────────────────────────

// ListModels returns the static list of supported Qwen models.
func (c *Client) ListModels() *ModelListResponse {
	created := time.Now().Unix()
	models := make([]ModelInfo, len(QwenModels))
	for i, id := range QwenModels {
		models[i] = ModelInfo{ID: id, Object: "model", Created: created, OwnedBy: "qwen"}
	}
	return &ModelListResponse{Object: "list", Data: models}
}

// WebSearch performs a web search via Qwen Chat and returns raw JSON.
func (c *Client) WebSearch(ctx context.Context, query string, page, rows int) (json.RawMessage, error) {
	maxRetries := max(2, len(c.mgr.ListAccounts()))

	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		acc, err := c.getNextAccount(ctx)
		if err != nil {
			return nil, err
		}

		resp, err := c.doWebSearch(ctx, query, page, rows, acc)
		if err != nil {
			lastErr = err
			c.handleAccountError(acc, err)
			continue
		}
		c.mgr.IncrementRequestCount(acc.ID)
		return resp, nil
	}
	return nil, fmt.Errorf("all %d attempts failed: %w", maxRetries, lastErr)
}

func (c *Client) doWebSearch(ctx context.Context, query string, page, rows int, acc *state.AccountCredentials) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, webSearchTimeout)
	defer cancel()

	reqBody, err := json.Marshal(WebSearchRequest{Query: query, Page: page, Rows: rows})
	if err != nil {
		return nil, fmt.Errorf("marshal web search request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, webSearchURL, bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("create web search request: %w", err)
	}
	c.setAuthHeaders(httpReq, acc)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("web search http: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // best-effort cleanup

	if resp.StatusCode != http.StatusOK {
		return nil, readAPIError(resp)
	}
	var raw json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode web search response: %w", err)
	}
	return raw, nil
}

// ─── Helpers ─────────────────────────────────────────────────────────────────

func (c *Client) setAuthHeaders(req *http.Request, acc *state.AccountCredentials) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+acc.AccessToken)
}

func (c *Client) handleAccountError(acc *state.AccountCredentials, err error) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if isQuotaError(apiErr) || isAuthFatalError(apiErr) {
			c.log.Warn("marking account failed", "account", acc.ID, "status", apiErr.StatusCode)
			c.mgr.MarkAccountFailed(acc.ID)
		}
	}
}

// ─── Error types ──────────────────────────────────────────────────────────────

// APIError wraps an upstream HTTP error response.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("API %d %s: %s", e.StatusCode, e.Code, e.Message)
	}
	return fmt.Sprintf("API %d: %s", e.StatusCode, e.Message)
}

func readAPIError(resp *http.Response) *APIError {
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return &APIError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("upstream error (body not JSON: %v)", err),
		}
	}
	return &APIError{
		StatusCode: resp.StatusCode,
		Code:       body.Error.Code,
		Message:    body.Error.Message,
	}
}

func isQuotaError(e *APIError) bool {
	return e.StatusCode == http.StatusTooManyRequests ||
		strings.Contains(e.Code, "quota") ||
		strings.Contains(e.Message, "insufficient_quota")
}

func isAuthFatalError(e *APIError) bool {
	return e.StatusCode == http.StatusUnauthorized &&
		strings.Contains(strings.ToLower(e.Message), "invalid")
}
