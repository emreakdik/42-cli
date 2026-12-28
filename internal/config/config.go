// Package config manages local configuration and OAuth token persistence
// outside the repository with strict 0700/0600 filesystem permissions.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	appDirName         = "42-cli"
	configFileName     = "config.json"
	tokenFileName      = "tokens.json"
	defaultRedirectURI = "http://localhost:8080/callback"
	defaultAPIBaseURL  = "https://api.intra.42.fr"

	// AuthModeBroker signs in through the hosted 42-cli OAuth broker (one-click login).
	AuthModeBroker = "broker"
	// AuthModeCustom signs in using the student's own 42 OAuth application credentials.
	AuthModeCustom = "custom"
)

// DefaultBrokerURL is the hosted Cloudflare Worker URL used for one-click login and shared edge caching.
// Override via INTRA_AUTH_BROKER_URL or -ldflags at build time.
var DefaultBrokerURL = "https://42-cli-broker.emreakdik.workers.dev"

// ErrNotFound indicates a config or token file does not yet exist.
var ErrNotFound = errors.New("not found")

// Config holds the user's 42 API application configuration.
type Config struct {
	AuthMode     string   `json:"auth_mode,omitempty"`
	BrokerURL    string   `json:"broker_url,omitempty"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret"`
	RedirectURI  string   `json:"redirect_uri"`
	Scopes       []string `json:"scopes"`
	APIBaseURL   string   `json:"api_base_url"`
	PDFDir       string   `json:"pdf_dir,omitempty"`
	Language     string   `json:"language,omitempty"`
	ChatJoined   bool     `json:"chat_joined,omitempty"`
}

// EffectiveBrokerURL resolves the active broker URL (env override > saved config > compiled default).
func (c Config) EffectiveBrokerURL() string {
	if env := strings.TrimRight(strings.TrimSpace(os.Getenv("INTRA_AUTH_BROKER_URL")), "/"); env != "" {
		return env
	}
	if cfgURL := strings.TrimRight(strings.TrimSpace(c.BrokerURL), "/"); cfgURL != "" {
		return cfgURL
	}
	return strings.TrimRight(strings.TrimSpace(DefaultBrokerURL), "/")
}

// IsBrokerMode reports whether this configuration authenticates through the OAuth broker.
func (c Config) IsBrokerMode() bool {
	return strings.EqualFold(strings.TrimSpace(c.AuthMode), AuthModeBroker)
}

// HasAuthConfig reports whether either broker mode or custom app credentials are configured.
func (c Config) HasAuthConfig() bool {
	if c.IsBrokerMode() {
		return c.EffectiveBrokerURL() != ""
	}
	return strings.TrimSpace(c.ClientID) != "" && strings.TrimSpace(c.ClientSecret) != ""
}

// Token holds OAuth2 credentials obtained for the authenticated user.
type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	TokenType    string    `json:"token_type"`
	ExpiresAt    time.Time `json:"expires_at"`
	Scopes       []string  `json:"scopes,omitempty"`
}

// DefaultConfig returns a Config populated with standard 42 API defaults.
func DefaultConfig() Config {
	return Config{
		RedirectURI: defaultRedirectURI,
		Scopes:      []string{"public", "projects", "profile"},
		APIBaseURL:  defaultAPIBaseURL,
	}
}

// Normalize fills empty optional fields with defaults and trims whitespace.
func (c *Config) Normalize() {
	c.AuthMode = strings.ToLower(strings.TrimSpace(c.AuthMode))
	c.BrokerURL = strings.TrimRight(strings.TrimSpace(c.BrokerURL), "/")
	c.ClientID = strings.TrimSpace(c.ClientID)
	c.ClientSecret = strings.TrimSpace(c.ClientSecret)
	c.RedirectURI = strings.TrimSpace(c.RedirectURI)
	if c.RedirectURI == "" {
		c.RedirectURI = defaultRedirectURI
	}
	c.APIBaseURL = strings.TrimRight(strings.TrimSpace(c.APIBaseURL), "/")
	if c.APIBaseURL == "" {
		c.APIBaseURL = defaultAPIBaseURL
	}
	if len(c.Scopes) == 0 {
		c.Scopes = []string{"public", "projects", "profile"}
	}
	c.Language = strings.ToLower(strings.TrimSpace(c.Language))
}

// RedactedSecret returns a masked representation safe for terminal display.
func (c Config) RedactedSecret() string {
	s := strings.TrimSpace(c.ClientSecret)
	if s == "" {
		return "(not set)"
	}
	if len(s) <= 10 {
		return "****"
	}
	return s[:6] + "..." + s[len(s)-4:]
}

// IsExpired reports whether the access token is empty or within skew of expiring.
func (t Token) IsExpired(skew time.Duration) bool {
	if strings.TrimSpace(t.AccessToken) == "" {
		return true
	}
	if t.ExpiresAt.IsZero() {
		return false
	}
	return time.Now().Add(skew).After(t.ExpiresAt)
}

// DefaultConfigDir resolves the XDG-compliant configuration directory path.
func DefaultConfigDir() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, appDirName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".config", appDirName), nil
}

// DefaultCacheDir resolves the XDG-compliant cache directory path.
func DefaultCacheDir() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); xdg != "" {
		return filepath.Join(xdg, appDirName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".cache", appDirName), nil
}

// Store persists Config and Token files in a single configuration directory.
type Store struct {
	dir string
}

// NewStore creates a Store backed by configDir.
func NewStore(configDir string) *Store {
	return &Store{dir: configDir}
}

// NewDefaultStore creates a Store using DefaultConfigDir.
func NewDefaultStore() (*Store, error) {
	dir, err := DefaultConfigDir()
	if err != nil {
		return nil, err
	}
	return NewStore(dir), nil
}

// Dir returns the store's configuration directory path.
func (s *Store) Dir() string {
	return s.dir
}

// ConfigPath returns the full path to config.json.
func (s *Store) ConfigPath() string {
	return filepath.Join(s.dir, configFileName)
}

// TokenPath returns the full path to tokens.json.
func (s *Store) TokenPath() string {
	return filepath.Join(s.dir, tokenFileName)
}

// LoadConfig reads config.json, applies defaults and FT_* environment overrides.
// If config.json does not exist but FT_CLIENT_ID and FT_CLIENT_SECRET are set,
// it returns an env-populated Config without returning ErrNotFound.
func (s *Store) LoadConfig() (*Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(s.ConfigPath())
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read config: %w", err)
		}
		applyEnvOverrides(&cfg)
		cfg.Normalize()
		if cfg.ClientID != "" || cfg.ClientSecret != "" {
			return &cfg, nil
		}
		return nil, fmt.Errorf("config %s: %w", s.ConfigPath(), ErrNotFound)
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", s.ConfigPath(), err)
	}
	applyEnvOverrides(&cfg)
	cfg.Normalize()
	return &cfg, nil
}

// SaveConfig writes cfg atomically with 0600 permissions inside a 0700 directory.
func (s *Store) SaveConfig(cfg *Config) error {
	if cfg == nil {
		return errors.New("config must not be nil")
	}
	copyCfg := *cfg
	copyCfg.Normalize()
	return writeAtomicJSON(s.dir, s.ConfigPath(), copyCfg)
}

// LoadToken reads tokens.json from the store directory.
func (s *Store) LoadToken() (*Token, error) {
	data, err := os.ReadFile(s.TokenPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("token %s: %w", s.TokenPath(), ErrNotFound)
		}
		return nil, fmt.Errorf("read token: %w", err)
	}
	var tok Token
	if err := json.Unmarshal(data, &tok); err != nil {
		return nil, fmt.Errorf("parse token %s: %w", s.TokenPath(), err)
	}
	return &tok, nil
}

// SaveToken writes tok atomically with 0600 permissions inside a 0700 directory.
func (s *Store) SaveToken(tok *Token) error {
	if tok == nil {
		return errors.New("token must not be nil")
	}
	return writeAtomicJSON(s.dir, s.TokenPath(), tok)
}

// DeleteToken removes tokens.json; it succeeds if the file is already absent.
func (s *Store) DeleteToken() error {
	if err := os.Remove(s.TokenPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove token: %w", err)
	}
	return nil
}

// DeleteConfig removes config.json; it succeeds if the file is already absent.
func (s *Store) DeleteConfig() error {
	if err := os.Remove(s.ConfigPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove config: %w", err)
	}
	return nil
}

func applyEnvOverrides(cfg *Config) {
	if v := strings.TrimSpace(os.Getenv("FT_CLIENT_ID")); v != "" {
		cfg.ClientID = v
	}
	if v := strings.TrimSpace(os.Getenv("FT_CLIENT_SECRET")); v != "" {
		cfg.ClientSecret = v
	}
	if v := strings.TrimSpace(os.Getenv("FT_REDIRECT_URI")); v != "" {
		cfg.RedirectURI = v
	}
	if v := strings.TrimSpace(os.Getenv("FT_API_BASE_URL")); v != "" {
		cfg.APIBaseURL = v
	}
}

func writeAtomicJSON(dir, targetPath string, payload any) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create directory %s: %w", dir, err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("chmod directory %s: %w", dir, err)
	}

	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	encoded = append(encoded, '\n')

	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("rename %s to %s: %w", tmpPath, targetPath, err)
	}
	cleanup = false
	return nil
}
