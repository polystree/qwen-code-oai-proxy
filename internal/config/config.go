// Package config parses and validates application configuration from environment variables.
package config

import (
	"crypto/subtle"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all application configuration.
type Config struct {
	// Server
	Port string
	Host string

	// Inbound API authentication (comma-separated in API_KEY env var)
	APIKeys []string

	// Default streaming behaviour
	Stream bool

	// Qwen / Dashscope OAuth
	QwenClientID           string
	QwenClientSecret       string
	QwenBaseURL            string
	QwenDeviceCodeEndpoint string
	QwenTokenEndpoint      string
	QwenScope              string

	// Model defaults
	DefaultModel             string
	DefaultTemperature       float64
	DefaultMaxTokens         int
	DefaultTopP              float64
	DefaultTopK              int
	DefaultRepetitionPenalty float64

	// Token refresh
	TokenRefreshBuffer time.Duration

	// State flush interval (default 60 s)
	FlushInterval time.Duration

	// Account management
	DefaultAccount  string
	RoundRobin      bool
	QwenCodeAuthUse bool

	// Debug logging
	DebugLog     bool
	LogFileLimit int

	// Data directory for SQLite state (default: "data")
	DataDir string
}

// Load reads all env vars, applies defaults, and validates required fields.
func Load() (*Config, error) {
	cfg := &Config{
		Port:                     getEnv("PORT", "8080"),
		Host:                     getEnv("HOST", "localhost"),
		Stream:                   getBool("STREAM", false),
		QwenClientID:             getEnv("QWEN_CLIENT_ID", "f0304373b74a44d2b584a3fb70ca9e56"),
		QwenClientSecret:         os.Getenv("QWEN_CLIENT_SECRET"),
		QwenBaseURL:              getEnv("QWEN_BASE_URL", "https://chat.qwen.ai"),
		QwenDeviceCodeEndpoint:   getEnv("QWEN_DEVICE_CODE_ENDPOINT", "https://chat.qwen.ai/api/v1/oauth2/device/code"),
		QwenTokenEndpoint:        getEnv("QWEN_TOKEN_ENDPOINT", "https://chat.qwen.ai/api/v1/oauth2/token"),
		QwenScope:                getEnv("QWEN_SCOPE", "openid profile email model.completion"),
		DefaultModel:             getEnv("DEFAULT_MODEL", "qwen3-coder-plus"),
		DefaultTemperature:       getFloat("DEFAULT_TEMPERATURE", 0.7),
		DefaultMaxTokens:         getInt("DEFAULT_MAX_TOKENS", 65536),
		DefaultTopP:              getFloat("DEFAULT_TOP_P", 0.8),
		DefaultTopK:              getInt("DEFAULT_TOP_K", 20),
		DefaultRepetitionPenalty: getFloat("DEFAULT_REPETITION_PENALTY", 1.05),
		TokenRefreshBuffer:       getMillis("TOKEN_REFRESH_BUFFER", 30*time.Second),
		FlushInterval:            getMillis("FLUSH_INTERVAL", 60*time.Second),
		DefaultAccount:           os.Getenv("DEFAULT_ACCOUNT"),
		RoundRobin:               getBool("ROUND_ROBIN", false),
		QwenCodeAuthUse:          getBool("QWEN_CODE_AUTH_USE", true),
		DebugLog:                 getBool("DEBUG_LOG", false),
		LogFileLimit:             getInt("LOG_FILE_LIMIT", 20),
		DataDir:                  getEnv("DATA_DIR", "data"),
	}

	// Parse comma-separated API keys.
	if raw := os.Getenv("API_KEY"); raw != "" {
		for _, k := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(k); trimmed != "" {
				cfg.APIKeys = append(cfg.APIKeys, trimmed)
			}
		}
	}

	if cfg.QwenClientID == "" {
		return nil, fmt.Errorf("QWEN_CLIENT_ID is required")
	}

	return cfg, nil
}

// Addr returns the TCP listen address as host:port.
func (c *Config) Addr() string { return c.Host + ":" + c.Port }

// HasAPIKey reports whether inbound key authentication is configured.
func (c *Config) HasAPIKey() bool { return len(c.APIKeys) > 0 }

// IsValidAPIKey returns true if key matches any configured API key.
// It uses constant-time comparison and always checks every key to
// prevent timing side-channels from leaking key information.
func (c *Config) IsValidAPIKey(key string) bool {
	match := 0
	for _, k := range c.APIKeys {
		if subtle.ConstantTimeCompare([]byte(k), []byte(key)) == 1 {
			match = 1
		}
	}
	return match == 1
}

// --- env helpers ---

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getBool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		slog.Warn("invalid bool env var, using default", "key", key, "value", v, "default", def)
		return def
	}
	return b
}

func getInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		slog.Warn("invalid int env var, using default", "key", key, "value", v, "default", def)
		return def
	}
	return n
}

func getFloat(key string, def float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		slog.Warn("invalid float env var, using default", "key", key, "value", v, "default", def)
		return def
	}
	return f
}

// getMillis parses a duration expressed as integer milliseconds (matching Node.js convention).
func getMillis(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	ms, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		slog.Warn("invalid millis env var, using default", "key", key, "value", v, "default", def)
		return def
	}
	return time.Duration(ms) * time.Millisecond
}
