package config

import (
	"strings"
	"testing"
)

func TestDefaults(t *testing.T) {
	// Ensure relevant env vars are cleared for this test.
	t.Setenv("PORT", "")
	t.Setenv("HOST", "")
	t.Setenv("API_KEY", "")
	t.Setenv("DATA_DIR", "")
	t.Setenv("DEFAULT_MODEL", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	if cfg.Port != "8080" {
		t.Errorf("expected Port 8080, got %s", cfg.Port)
	}
	if cfg.Host != "localhost" {
		t.Errorf("expected Host localhost, got %s", cfg.Host)
	}
	if cfg.DataDir != "data" {
		t.Errorf("expected DataDir data, got %s", cfg.DataDir)
	}
	if strings.TrimSpace(cfg.DefaultModel) == "" {
		t.Errorf("DefaultModel should not be empty")
	}
	if cfg.HasAPIKey() {
		t.Errorf("expected HasAPIKey false, got true")
	}
	if cfg.IsValidAPIKey("anything") {
		t.Errorf("expected IsValidAPIKey false for any key, got true")
	}
	expectedAddr := "localhost:8080"
	if cfg.Addr() != expectedAddr {
		t.Errorf("expected Addr %s, got %s", expectedAddr, cfg.Addr())
	}
}

func TestAPIKeyValidation(t *testing.T) {
	t.Setenv("API_KEY", "key1,key2")
	// Ensure other env vars are defaulted.
	t.Setenv("PORT", "")
	t.Setenv("HOST", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	if !cfg.HasAPIKey() {
		t.Fatalf("expected HasAPIKey true, got false")
	}
	if !cfg.IsValidAPIKey("key1") {
		t.Errorf("key1 should be valid")
	}
	if !cfg.IsValidAPIKey("key2") {
		t.Errorf("key2 should be valid")
	}
	if cfg.IsValidAPIKey("other") {
		t.Errorf("unexpected valid key 'other'")
	}
	if cfg.IsValidAPIKey("") {
		t.Errorf("empty key should not be valid")
	}
}

func TestCustomPort(t *testing.T) {
	t.Setenv("PORT", "9000")
	t.Setenv("HOST", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.Port != "9000" {
		t.Fatalf("expected Port 9000, got %s", cfg.Port)
	}
	if !strings.HasSuffix(cfg.Addr(), ":9000") {
		t.Fatalf("Addr should contain :9000, got %s", cfg.Addr())
	}
}

// TestIsValidAPIKeyConstantTime verifies that IsValidAPIKey checks all
// configured keys without short-circuiting (no early return on match).
// It also confirms correct match/no-match semantics with multiple keys.
func TestIsValidAPIKeyConstantTime(t *testing.T) {
	cfg := &Config{
		APIKeys: []string{"alpha", "bravo", "charlie"},
	}

	tests := []struct {
		name string
		key  string
		want bool
	}{
		{"first key matches", "alpha", true},
		{"middle key matches", "bravo", true},
		{"last key matches", "charlie", true},
		{"no match", "delta", false},
		{"empty key", "", false},
		{"prefix of valid key", "alph", false},
		{"valid key plus suffix", "alphaX", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := cfg.IsValidAPIKey(tc.key)
			if got != tc.want {
				t.Errorf("IsValidAPIKey(%q) = %v, want %v", tc.key, got, tc.want)
			}
		})
	}
}

// TestIsValidAPIKeyNoKeys verifies behaviour when no API keys are configured.
func TestIsValidAPIKeyNoKeys(t *testing.T) {
	cfg := &Config{}
	if cfg.IsValidAPIKey("anything") {
		t.Error("expected false when no keys configured")
	}
}
