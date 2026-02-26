package qwen

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/internal/config"
	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

// AuthClient handles the Qwen OAuth 2.0 device-code flow and token refresh.
type AuthClient struct {
	cfg    *config.Config
	client *http.Client
}

const (
	// authTimeout is the per-request timeout for all auth-related HTTP calls.
	authTimeout = 30 * time.Second
)

// DeviceFlowResult is returned by InitiateDeviceFlow.
type DeviceFlowResult struct {
	DeviceCode              string
	VerificationURI         string
	VerificationURIComplete string // Full URL with user_code & client params
	UserCode                string
	ExpiresIn               int
	Interval                int
	CodeVerifier            string // PKCE verifier – keep secret, pass to PollForToken
}

// NewAuthClient constructs an AuthClient from cfg.
func NewAuthClient(cfg *config.Config) *AuthClient {
	return &AuthClient{
		cfg:    cfg,
		client: &http.Client{}, // no global timeout; per-request via context
	}
}

// InitiateDeviceFlow starts an OAuth 2.0 device authorization with PKCE and
// returns the user-facing verification URI and code.
func (a *AuthClient) InitiateDeviceFlow(ctx context.Context) (*DeviceFlowResult, error) {
	ctx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()

	verifier, err := generateCodeVerifier()
	if err != nil {
		return nil, fmt.Errorf("generate code verifier: %w", err)
	}
	challenge := codeChallenge(verifier)

	form := url.Values{}
	form.Set("client_id", a.cfg.QwenClientID)
	form.Set("scope", a.cfg.QwenScope)
	form.Set("code_challenge", challenge)
	form.Set("code_challenge_method", "S256")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		a.cfg.QwenDeviceCodeEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("build device code request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("device code request: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // best-effort cleanup

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("device code request returned HTTP %d", resp.StatusCode)
	}

	var body struct {
		DeviceCode              string `json:"device_code"`
		VerificationURI         string `json:"verification_uri"`
		VerificationURIComplete string `json:"verification_uri_complete"`
		UserCode                string `json:"user_code"`
		ExpiresIn               int    `json:"expires_in"`
		Interval                int    `json:"interval"`
		Error                   string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("decode device code response: %w", err)
	}
	if body.Error != "" {
		return nil, fmt.Errorf("device code error: %s", body.Error)
	}

	interval := body.Interval
	if interval == 0 {
		interval = 5
	}
	return &DeviceFlowResult{
		DeviceCode:              body.DeviceCode,
		VerificationURI:         body.VerificationURI,
		VerificationURIComplete: body.VerificationURIComplete,
		UserCode:                body.UserCode,
		ExpiresIn:               body.ExpiresIn,
		Interval:                interval,
		CodeVerifier:            verifier,
	}, nil
}

// PollForToken polls the token endpoint until the user authorizes the device or
// the context is cancelled. It returns credentials on success (ID is unset –
// the caller must assign one before persisting).
func (a *AuthClient) PollForToken(ctx context.Context, deviceCode, codeVerifier string) (*state.AccountCredentials, error) {
	interval := 5 * time.Second
	const maxAttempts = 60 // ~5 minutes at 5 s intervals

	for i := 0; i < maxAttempts; i++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}

		creds, retry, slowDown, err := a.tryToken(ctx, deviceCode, codeVerifier)
		if err != nil {
			return nil, err // terminal error
		}
		if slowDown {
			interval += 5 * time.Second
		}
		if !retry {
			return creds, nil
		}
		// authorization_pending or slow_down → keep waiting
	}
	return nil, fmt.Errorf("polling timed out after %d attempts", maxAttempts)
}

func (a *AuthClient) tryToken(ctx context.Context, deviceCode, codeVerifier string) (*state.AccountCredentials, bool, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()

	form := url.Values{}
	form.Set("client_id", a.cfg.QwenClientID)
	form.Set("device_code", deviceCode)
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
	form.Set("code_verifier", codeVerifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		a.cfg.QwenTokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, false, false, fmt.Errorf("build token poll request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, false, false, fmt.Errorf("token poll request: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // best-effort cleanup

	if resp.StatusCode >= 500 {
		return nil, false, false, fmt.Errorf("token poll request returned HTTP %d", resp.StatusCode)
	}

	var body struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"`
		ResourceURL  string `json:"resource_url"`
		Error        string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, false, false, fmt.Errorf("decode token poll response: %w", err)
	}

	switch body.Error {
	case "":
		expiry := time.Now().Add(time.Duration(body.ExpiresIn) * time.Second).UnixMilli()
		return &state.AccountCredentials{
			AccessToken:  body.AccessToken,
			RefreshToken: body.RefreshToken,
			TokenType:    body.TokenType,
			ResourceURL:  body.ResourceURL,
			ExpiryDate:   expiry,
		}, false, false, nil
	case "authorization_pending":
		return nil, true, false, nil
	case "slow_down":
		return nil, true, true, nil
	case "expired_token":
		return nil, false, false, fmt.Errorf("device code has expired; restart the flow")
	case "access_denied":
		return nil, false, false, fmt.Errorf("access denied by user")
	default:
		return nil, false, false, fmt.Errorf("token error: %s", body.Error)
	}
}

// RefreshAccessToken exchanges a refresh token for a fresh access token.
func (a *AuthClient) RefreshAccessToken(ctx context.Context, creds *state.AccountCredentials) (*state.AccountCredentials, error) {
	ctx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()

	form := url.Values{}
	form.Set("client_id", a.cfg.QwenClientID)
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", creds.RefreshToken)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		a.cfg.QwenTokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("build refresh request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("refresh request: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // best-effort cleanup

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("refresh request returned HTTP %d: %s", resp.StatusCode, string(errBody))
	}

	var body struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		ResourceURL  string `json:"resource_url"`
		Error        string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("decode refresh response: %w", err)
	}
	if body.Error != "" {
		return nil, fmt.Errorf("refresh error: %s", body.Error)
	}

	updated := *creds // copy
	updated.AccessToken = body.AccessToken
	updated.ExpiryDate = time.Now().Add(time.Duration(body.ExpiresIn) * time.Second).UnixMilli()
	if body.RefreshToken != "" {
		updated.RefreshToken = body.RefreshToken
	}
	if body.ResourceURL != "" {
		updated.ResourceURL = body.ResourceURL
	}
	return &updated, nil
}

// ─── PKCE helpers ─────────────────────────────────────────────────────────────

// generateCodeVerifier creates a 32-byte random base64url-encoded PKCE verifier.
func generateCodeVerifier() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// codeChallenge computes the S256 PKCE code-challenge for the given verifier.
func codeChallenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}
