package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreConfigLifecycle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "42-cli")
	store := NewStore(dir)

	if _, err := store.LoadConfig(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on empty store, got %v", err)
	}

	in := &Config{
		ClientID:     "sample-client-id",
		ClientSecret: "sample-client-secret-value",
	}
	if err := store.SaveConfig(in); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat config dir: %v", err)
	}
	if mode := dirInfo.Mode().Perm(); mode != 0o700 {
		t.Errorf("expected config dir mode 0700, got %o", mode)
	}

	fileInfo, err := os.Stat(store.ConfigPath())
	if err != nil {
		t.Fatalf("stat config file: %v", err)
	}
	if mode := fileInfo.Mode().Perm(); mode != 0o600 {
		t.Errorf("expected config file mode 0600, got %o", mode)
	}

	loaded, err := store.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if loaded.ClientID != in.ClientID || loaded.ClientSecret != in.ClientSecret {
		t.Errorf("loaded credentials mismatch: %+v", loaded)
	}
	if loaded.RedirectURI != defaultRedirectURI {
		t.Errorf("expected default redirect URI %q, got %q", defaultRedirectURI, loaded.RedirectURI)
	}
	if loaded.APIBaseURL != defaultAPIBaseURL {
		t.Errorf("expected default base URL %q, got %q", defaultAPIBaseURL, loaded.APIBaseURL)
	}
	if len(loaded.Scopes) != 3 {
		t.Errorf("expected 3 default scopes, got %v", loaded.Scopes)
	}
}

func TestConfigEnvOverrides(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "42-cli")
	store := NewStore(dir)

	t.Setenv("FT_CLIENT_ID", "env-id")
	t.Setenv("FT_CLIENT_SECRET", "env-secret")
	t.Setenv("FT_REDIRECT_URI", "http://localhost:9999/cb")
	t.Setenv("FT_API_BASE_URL", "https://mock.intra.local/")

	cfg, err := store.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig with env overrides failed: %v", err)
	}
	if cfg.ClientID != "env-id" || cfg.ClientSecret != "env-secret" {
		t.Errorf("unexpected env credentials: %+v", cfg)
	}
	if cfg.RedirectURI != "http://localhost:9999/cb" {
		t.Errorf("unexpected redirect URI: %q", cfg.RedirectURI)
	}
	if cfg.APIBaseURL != "https://mock.intra.local" {
		t.Errorf("expected trailing slash trimmed, got %q", cfg.APIBaseURL)
	}
}

func TestStoreTokenLifecycle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "42-cli")
	store := NewStore(dir)

	if _, err := store.LoadToken(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	tok := &Token{
		AccessToken:  "access-xyz",
		RefreshToken: "refresh-abc",
		TokenType:    "Bearer",
		ExpiresAt:    time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second),
		Scopes:       []string{"public", "projects"},
	}
	if err := store.SaveToken(tok); err != nil {
		t.Fatalf("SaveToken failed: %v", err)
	}

	info, err := os.Stat(store.TokenPath())
	if err != nil {
		t.Fatalf("stat token file: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("expected token file mode 0600, got %o", mode)
	}

	loaded, err := store.LoadToken()
	if err != nil {
		t.Fatalf("LoadToken failed: %v", err)
	}
	if loaded.AccessToken != tok.AccessToken || loaded.RefreshToken != tok.RefreshToken {
		t.Errorf("token mismatch: got %+v, want %+v", loaded, tok)
	}

	if err := store.DeleteToken(); err != nil {
		t.Fatalf("DeleteToken failed: %v", err)
	}
	if err := store.DeleteToken(); err != nil {
		t.Fatalf("idempotent DeleteToken failed: %v", err)
	}
}

func TestConfigRedactedSecret(t *testing.T) {
	tests := []struct {
		name   string
		secret string
		want   string
	}{
		{name: "empty", secret: "", want: "(not set)"},
		{name: "short", secret: "short123", want: "****"},
		{name: "standard", secret: "prefix-middle-secret-1234", want: "prefix...1234"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{ClientSecret: tc.secret}
			if got := cfg.RedactedSecret(); got != tc.want {
				t.Errorf("RedactedSecret() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTokenIsExpired(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name string
		tok  Token
		skew time.Duration
		want bool
	}{
		{name: "empty token", tok: Token{}, skew: time.Minute, want: true},
		{name: "past expiry", tok: Token{AccessToken: "a", ExpiresAt: now.Add(-time.Minute)}, skew: 0, want: true},
		{name: "within skew", tok: Token{AccessToken: "a", ExpiresAt: now.Add(20 * time.Second)}, skew: time.Minute, want: true},
		{name: "valid", tok: Token{AccessToken: "a", ExpiresAt: now.Add(time.Hour)}, skew: time.Minute, want: false},
		{name: "zero expiry", tok: Token{AccessToken: "a"}, skew: time.Minute, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.tok.IsExpired(tc.skew); got != tc.want {
				t.Errorf("IsExpired() = %v, want %v", got, tc.want)
			}
		})
	}
}
