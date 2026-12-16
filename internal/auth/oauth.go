// Package auth implements OAuth2 authentication flows for the 42 Intra API.
package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/version"
)

const defaultHTTPTimeout = 15 * time.Second

// TokenInfo describes metadata returned by GET /oauth/token/info.
type TokenInfo struct {
	ResourceOwnerID  int      `json:"resource_owner_id"`
	Scopes           []string `json:"scopes"`
	ExpiresInSeconds int      `json:"expires_in_seconds"`
	CreatedAt        int64    `json:"created_at"`
	Application      struct {
		UID string `json:"uid"`
	} `json:"application"`
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
	CreatedAt    int64  `json:"created_at"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
}

// Client handles OAuth2 token exchange, refresh, and local callback login.
type Client struct {
	httpClient *http.Client
}

// NewClient creates an auth Client with an optional custom *http.Client.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	return &Client{httpClient: httpClient}
}

// GenerateState returns a cryptographically random 32-byte hex OAuth2 state token.
func GenerateState() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random state: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// BuildAuthorizeURL constructs the 42 OAuth2 authorization URL for cfg and state.
func BuildAuthorizeURL(cfg *config.Config, state string) (string, error) {
	if cfg == nil {
		return "", errors.New("config must not be nil")
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return "", errors.New("client_id is required")
	}
	if strings.TrimSpace(cfg.RedirectURI) == "" {
		return "", errors.New("redirect_uri is required")
	}
	base := strings.TrimRight(cfg.APIBaseURL, "/")
	if base == "" {
		return "", errors.New("api_base_url is required")
	}

	u, err := url.Parse(base + "/oauth/authorize")
	if err != nil {
		return "", fmt.Errorf("parse authorize URL: %w", err)
	}
	q := u.Query()
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", cfg.RedirectURI)
	q.Set("response_type", "code")
	q.Set("state", state)
	if len(cfg.Scopes) > 0 {
		q.Set("scope", strings.Join(cfg.Scopes, " "))
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Login executes the OAuth2 Authorization Code Flow via a local loopback callback server.
func (c *Client) Login(ctx context.Context, cfg *config.Config, openBrowser func(string) error, out io.Writer) (*config.Token, error) {
	if cfg == nil {
		return nil, errors.New("config must not be nil")
	}
	if strings.TrimSpace(cfg.ClientID) == "" || strings.TrimSpace(cfg.ClientSecret) == "" {
		return nil, errors.New("client_id and client_secret are required")
	}

	callbackAddr, callbackPath, err := parseLoopbackRedirect(cfg.RedirectURI)
	if err != nil {
		return nil, err
	}

	state, err := GenerateState()
	if err != nil {
		return nil, err
	}
	authURL, err := BuildAuthorizeURL(cfg, state)
	if err != nil {
		return nil, err
	}

	ln, err := net.Listen("tcp", callbackAddr)
	if err != nil {
		return nil, fmt.Errorf("listen on loopback callback %s: %w", callbackAddr, err)
	}
	defer ln.Close()

	type result struct {
		tok *config.Token
		err error
	}
	resCh := make(chan result, 1)
	var once sync.Once
	deliver := func(tok *config.Token, err error) {
		once.Do(func() {
			resCh <- result{tok: tok, err: err}
		})
	}

	mux := http.NewServeMux()
	mux.HandleFunc(callbackPath, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errCode := q.Get("error"); errCode != "" {
			desc := q.Get("error_description")
			msg := fmt.Sprintf("Authorization denied: %s", errCode)
			if desc != "" {
				msg += " — " + desc
			}
			writeCallbackHTML(w, http.StatusBadRequest, "42-cli Authentication Failed", msg)
			deliver(nil, fmt.Errorf("oauth callback error %s: %s", errCode, desc))
			return
		}

		gotState := q.Get("state")
		if len(gotState) != len(state) || subtle.ConstantTimeCompare([]byte(gotState), []byte(state)) != 1 {
			writeCallbackHTML(w, http.StatusBadRequest, "42-cli Authentication Failed", "Invalid OAuth state parameter. Please retry login.")
			deliver(nil, errors.New("oauth state mismatch"))
			return
		}

		code := strings.TrimSpace(q.Get("code"))
		if code == "" {
			writeCallbackHTML(w, http.StatusBadRequest, "42-cli Authentication Failed", "Missing authorization code.")
			deliver(nil, errors.New("missing authorization code in callback"))
			return
		}

		tok, err := c.ExchangeCode(r.Context(), cfg, code, state)
		if err != nil {
			writeCallbackHTML(w, http.StatusBadGateway, "42-cli Token Exchange Failed", err.Error())
			deliver(nil, err)
			return
		}

		writeCallbackHTML(w, http.StatusOK, "42-cli Authenticated", "You are logged in to 42 Intra. You can close this browser tab and return to your terminal.")
		deliver(tok, nil)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	if out != nil {
		fmt.Fprintf(out, "Open this URL in your browser to authorize 42-cli:\n%s\n\nWaiting for callback on http://%s%s ...\n", authURL, callbackAddr, callbackPath)
	}
	if openBrowser != nil {
		if err := openBrowser(authURL); err != nil && out != nil {
			fmt.Fprintf(out, "Could not open browser automatically (%v). Please open the URL above manually.\n", err)
		}
	}

	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("authentication canceled: %w", ctx.Err())
	case err := <-serveErr:
		return nil, fmt.Errorf("callback server error: %w", err)
	case res := <-resCh:
		return res.tok, res.err
	}
}

// LoginViaBroker executes one-click OAuth2 login through the hosted 42-cli auth broker
// using an ephemeral loopback callback port (127.0.0.1:0) and POST form token delivery.
func (c *Client) LoginViaBroker(ctx context.Context, brokerURL string, openBrowser func(string) error, out io.Writer) (*config.Token, error) {
	base := strings.TrimRight(strings.TrimSpace(brokerURL), "/")
	if base == "" {
		return nil, errors.New("broker URL is required")
	}

	state, err := GenerateState()
	if err != nil {
		return nil, err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen on local callback port: %w", err)
	}
	defer ln.Close()

	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || tcpAddr.Port <= 0 {
		return nil, errors.New("could not determine local callback port")
	}

	loginURL := fmt.Sprintf("%s/auth/login?state=%s&port=%d", base, url.QueryEscape(state), tcpAddr.Port)

	type result struct {
		tok *config.Token
		err error
	}
	resCh := make(chan result, 1)
	var once sync.Once
	deliver := func(tok *config.Token, err error) {
		once.Do(func() {
			resCh <- result{tok: tok, err: err}
		})
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeCallbackHTML(w, http.StatusMethodNotAllowed, "42-cli Authentication Failed", "Expected POST callback from auth broker.")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := r.ParseForm(); err != nil {
			writeCallbackHTML(w, http.StatusBadRequest, "42-cli Authentication Failed", "Invalid callback payload.")
			deliver(nil, fmt.Errorf("parse broker callback form: %w", err))
			return
		}

		gotState := strings.TrimSpace(r.PostFormValue("state"))
		if len(gotState) != len(state) || subtle.ConstantTimeCompare([]byte(gotState), []byte(state)) != 1 {
			writeCallbackHTML(w, http.StatusBadRequest, "42-cli Authentication Failed", "Invalid OAuth state parameter. Please retry login.")
			deliver(nil, errors.New("oauth state mismatch"))
			return
		}

		accessToken := strings.TrimSpace(r.PostFormValue("access_token"))
		if accessToken == "" {
			writeCallbackHTML(w, http.StatusBadRequest, "42-cli Authentication Failed", "Missing access token.")
			deliver(nil, errors.New("missing access_token in broker callback"))
			return
		}

		expiresIn, _ := strconv.Atoi(strings.TrimSpace(r.PostFormValue("expires_in")))
		if expiresIn <= 0 {
			expiresIn = 7200
		}
		createdAtSec, _ := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("created_at")), 10, 64)
		baseTime := time.Now()
		if createdAtSec > 0 {
			baseTime = time.Unix(createdAtSec, 0)
		}
		tokType := strings.TrimSpace(r.PostFormValue("token_type"))
		if tokType == "" {
			tokType = "bearer"
		}

		tok := &config.Token{
			AccessToken:  accessToken,
			RefreshToken: strings.TrimSpace(r.PostFormValue("refresh_token")),
			TokenType:    tokType,
			ExpiresAt:    baseTime.Add(time.Duration(expiresIn) * time.Second),
			Scopes:       strings.Fields(r.PostFormValue("scope")),
		}

		writeCallbackHTML(w, http.StatusOK, "42-cli Authenticated", "You are logged in to 42 Intra. You can close this browser tab and return to your terminal.")
		deliver(tok, nil)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	if out != nil {
		fmt.Fprintf(out, "Open this URL in your browser to sign in to 42-cli:\n%s\n\nWaiting for browser authorization...\n", loginURL)
	}
	if openBrowser != nil {
		if err := openBrowser(loginURL); err != nil && out != nil {
			fmt.Fprintf(out, "Could not open browser automatically (%v). Please open the URL above manually.\n", err)
		}
	}

	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("authentication canceled: %w", ctx.Err())
	case err := <-serveErr:
		return nil, fmt.Errorf("callback server error: %w", err)
	case res := <-resCh:
		return res.tok, res.err
	}
}

// RefreshViaBroker refreshes an expired access token via the hosted 42-cli auth broker.
func (c *Client) RefreshViaBroker(ctx context.Context, brokerURL, refreshToken string) (*config.Token, error) {
	base := strings.TrimRight(strings.TrimSpace(brokerURL), "/")
	if base == "" {
		return nil, errors.New("broker URL is required")
	}
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return nil, errors.New("refresh token is empty")
	}

	payload, err := json.Marshal(map[string]string{"refresh_token": refreshToken})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/auth/refresh", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build broker refresh request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "42-cli/"+version.Version)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("broker refresh request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read broker refresh response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("broker refresh failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var tr tokenResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		return nil, fmt.Errorf("decode broker refresh response: %w", err)
	}
	if tr.AccessToken == "" {
		return nil, errors.New("broker refresh response missing access_token")
	}
	baseTime := time.Now()
	if tr.CreatedAt > 0 {
		baseTime = time.Unix(tr.CreatedAt, 0)
	}
	expiresIn := tr.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 7200
	}
	return &config.Token{
		AccessToken:  tr.AccessToken,
		RefreshToken: tr.RefreshToken,
		TokenType:    tr.TokenType,
		ExpiresAt:    baseTime.Add(time.Duration(expiresIn) * time.Second),
		Scopes:       strings.Fields(tr.Scope),
	}, nil
}

// ExchangeCode exchanges an authorization code for an access/refresh token pair.
func (c *Client) ExchangeCode(ctx context.Context, cfg *config.Config, code, state string) (*config.Token, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
		"code":          {code},
		"redirect_uri":  {cfg.RedirectURI},
	}
	if state != "" {
		form.Set("state", state)
	}
	return c.postTokenForm(ctx, cfg.APIBaseURL, form)
}

// Refresh requests a fresh access token using an existing refresh token.
func (c *Client) Refresh(ctx context.Context, cfg *config.Config, refreshToken string) (*config.Token, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return nil, errors.New("refresh_token is empty; run 'intra auth login'")
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
		"refresh_token": {refreshToken},
	}
	return c.postTokenForm(ctx, cfg.APIBaseURL, form)
}

// ClientCredentials requests an application-level access token without a user session.
func (c *Client) ClientCredentials(ctx context.Context, cfg *config.Config) (*config.Token, error) {
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
	}
	return c.postTokenForm(ctx, cfg.APIBaseURL, form)
}

// TokenInfo inspects an access token via GET /oauth/token/info.
func (c *Client) TokenInfo(ctx context.Context, cfg *config.Config, accessToken string) (*TokenInfo, error) {
	if strings.TrimSpace(accessToken) == "" {
		return nil, errors.New("access token is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(cfg.APIBaseURL, "/")+"/oauth/token/info", nil)
	if err != nil {
		return nil, fmt.Errorf("create token info request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("User-Agent", "42-cli/"+version.Version)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request token info: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read token info response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("token info failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var info TokenInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return nil, fmt.Errorf("decode token info: %w", err)
	}
	return &info, nil
}

// OpenBrowser opens an https URL in the system default browser without invoking a shell.
func OpenBrowser(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("parse browser URL: %w", err)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return fmt.Errorf("refusing to open unsupported URL scheme %q", parsed.Scheme)
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", rawURL)
	case "darwin":
		cmd = exec.Command("open", rawURL)
	default:
		return fmt.Errorf("automatic browser launch unsupported on %s", runtime.GOOS)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch browser: %w", err)
	}
	return nil
}

func (c *Client) postTokenForm(ctx context.Context, apiBaseURL string, form url.Values) (*config.Token, error) {
	endpoint := strings.TrimRight(apiBaseURL, "/") + "/oauth/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "42-cli/"+version.Version)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request oauth token: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read oauth token response: %w", err)
	}

	var tr tokenResponse
	_ = json.Unmarshal(body, &tr)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if tr.Error != "" {
			return nil, fmt.Errorf("oauth token error (HTTP %d): %s (%s)", resp.StatusCode, tr.Error, tr.ErrorDesc)
		}
		return nil, fmt.Errorf("oauth token request failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	if strings.TrimSpace(tr.AccessToken) == "" {
		return nil, errors.New("oauth token response missing access_token")
	}

	var expiresAt time.Time
	if tr.ExpiresIn > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(tr.ExpiresIn) * time.Second)
	}

	var scopes []string
	if strings.TrimSpace(tr.Scope) != "" {
		scopes = strings.Fields(tr.Scope)
	}

	tokenType := tr.TokenType
	if tokenType == "" {
		tokenType = "Bearer"
	}

	return &config.Token{
		AccessToken:  tr.AccessToken,
		RefreshToken: tr.RefreshToken,
		TokenType:    tokenType,
		ExpiresAt:    expiresAt,
		Scopes:       scopes,
	}, nil
}

func parseLoopbackRedirect(rawURI string) (addr string, path string, err error) {
	u, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil {
		return "", "", fmt.Errorf("parse redirect_uri %q: %w", rawURI, err)
	}
	if u.Scheme != "http" {
		return "", "", fmt.Errorf("redirect_uri must use http for local callback, got %q", u.Scheme)
	}
	host := u.Hostname()
	if host != "localhost" && host != "127.0.0.1" {
		return "", "", fmt.Errorf("redirect_uri host must be localhost or 127.0.0.1, got %q", host)
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	path = u.Path
	if path == "" {
		path = "/"
	}
	return net.JoinHostPort("127.0.0.1", port), path, nil
}

func writeCallbackHTML(w http.ResponseWriter, status int, title, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>%s</title></head>
<body style="font-family:system-ui,sans-serif;max-width:520px;margin:64px auto;padding:0 16px;">
<h2>%s</h2>
<p>%s</p>
</body>
</html>`, html.EscapeString(title), html.EscapeString(title), html.EscapeString(message))
}
