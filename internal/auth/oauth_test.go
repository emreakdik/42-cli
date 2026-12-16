package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/config"
)

func TestBuildAuthorizeURL(t *testing.T) {
	cfg := &config.Config{
		ClientID:    "cid-123",
		RedirectURI: "http://localhost:8080/callback",
		Scopes:      []string{"public", "projects", "profile"},
		APIBaseURL:  "https://api.intra.42.fr",
	}
	raw, err := BuildAuthorizeURL(cfg, "state-xyz")
	if err != nil {
		t.Fatalf("BuildAuthorizeURL failed: %v", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse result URL: %v", err)
	}
	q := u.Query()
	if q.Get("client_id") != "cid-123" || q.Get("state") != "state-xyz" || q.Get("response_type") != "code" {
		t.Errorf("unexpected query params: %v", q)
	}
	if q.Get("scope") != "public projects profile" {
		t.Errorf("unexpected scope param: %q", q.Get("scope"))
	}
}

func TestParseLoopbackRedirect(t *testing.T) {
	tests := []struct {
		name     string
		uri      string
		wantAddr string
		wantPath string
		wantErr  bool
	}{
		{name: "localhost 8080", uri: "http://localhost:8080/callback", wantAddr: "127.0.0.1:8080", wantPath: "/callback"},
		{name: "127.0.0.1 default path", uri: "http://127.0.0.1:9000", wantAddr: "127.0.0.1:9000", wantPath: "/"},
		{name: "reject https", uri: "https://localhost:8080/callback", wantErr: true},
		{name: "reject remote host", uri: "http://example.com:8080/callback", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			addr, path, err := parseLoopbackRedirect(tc.uri)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q", tc.uri)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if addr != tc.wantAddr || path != tc.wantPath {
				t.Errorf("got (%q, %q), want (%q, %q)", addr, path, tc.wantAddr, tc.wantPath)
			}
		})
	}
}

func TestLoginFlowAndRefreshAndTokenInfo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			grant := r.FormValue("grant_type")
			w.Header().Set("Content-Type", "application/json")
			switch grant {
			case "authorization_code":
				if r.FormValue("code") != "auth-code-42" {
					http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "tok-access-1",
					"refresh_token": "tok-refresh-1",
					"token_type":    "Bearer",
					"expires_in":    7200,
					"scope":         "public projects profile",
				})
			case "refresh_token":
				if r.FormValue("refresh_token") != "tok-refresh-1" {
					http.Error(w, `{"error":"invalid_grant"}`, http.StatusUnauthorized)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "tok-access-2",
					"refresh_token": "tok-refresh-2",
					"token_type":    "Bearer",
					"expires_in":    7200,
					"scope":         "public projects profile",
				})
			default:
				http.Error(w, `{"error":"unsupported_grant_type"}`, http.StatusBadRequest)
			}
		case "/oauth/token/info":
			if r.Header.Get("Authorization") != "Bearer tok-access-2" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resource_owner_id":  12345,
				"scopes":             []string{"public", "projects", "profile"},
				"expires_in_seconds": 7100,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	port := freePort(t)
	cfg := &config.Config{
		ClientID:     "test-id",
		ClientSecret: "test-secret",
		RedirectURI:  fmt.Sprintf("http://localhost:%d/callback", port),
		Scopes:       []string{"public", "projects", "profile"},
		APIBaseURL:   srv.URL,
	}

	client := NewClient(srv.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var out bytes.Buffer
	tok, err := client.Login(ctx, cfg, func(authURL string) error {
		parsed, err := url.Parse(authURL)
		if err != nil {
			return err
		}
		state := parsed.Query().Get("state")
		cbURL := fmt.Sprintf("http://127.0.0.1:%d/callback?code=auth-code-42&state=%s", port, url.QueryEscape(state))
		go func() {
			resp, err := http.Get(cbURL)
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
		return nil
	}, &out)
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if tok.AccessToken != "tok-access-1" || tok.RefreshToken != "tok-refresh-1" {
		t.Errorf("unexpected token: %+v", tok)
	}
	if !strings.Contains(out.String(), "/oauth/authorize") {
		t.Errorf("expected output to contain authorize URL, got %q", out.String())
	}

	refreshed, err := client.Refresh(ctx, cfg, tok.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}
	if refreshed.AccessToken != "tok-access-2" {
		t.Errorf("expected refreshed token tok-access-2, got %q", refreshed.AccessToken)
	}

	info, err := client.TokenInfo(ctx, cfg, refreshed.AccessToken)
	if err != nil {
		t.Fatalf("TokenInfo failed: %v", err)
	}
	if info.ResourceOwnerID != 12345 || len(info.Scopes) != 3 {
		t.Errorf("unexpected token info: %+v", info)
	}
}

func TestLoginRejectsStateMismatch(t *testing.T) {
	port := freePort(t)
	cfg := &config.Config{
		ClientID:     "test-id",
		ClientSecret: "test-secret",
		RedirectURI:  fmt.Sprintf("http://localhost:%d/callback", port),
		Scopes:       []string{"public"},
		APIBaseURL:   "https://api.intra.42.fr",
	}

	client := NewClient(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	_, err := client.Login(ctx, cfg, func(_ string) error {
		go func() {
			cbURL := fmt.Sprintf("http://127.0.0.1:%d/callback?code=abc&state=wrong-state", port)
			resp, err := http.Get(cbURL)
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
		return nil
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "state mismatch") {
		t.Fatalf("expected state mismatch error, got %v", err)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate free port: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestLoginAndRefreshViaBroker(t *testing.T) {
	brokerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/refresh":
			var body struct {
				RefreshToken string `json:"refresh_token"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.RefreshToken != "ref-1" {
				http.Error(w, "invalid refresh_token", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "tok-refreshed",
				"refresh_token": "ref-2",
				"token_type":    "bearer",
				"expires_in":    7200,
				"scope":         "public projects profile",
				"created_at":    time.Now().Unix(),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer brokerSrv.Close()

	client := NewClient(brokerSrv.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	tok, err := client.LoginViaBroker(ctx, brokerSrv.URL, func(openURL string) error {
		u, err := url.Parse(openURL)
		if err != nil {
			return err
		}
		state := u.Query().Get("state")
		port := u.Query().Get("port")
		go func() {
			form := url.Values{
				"state":         {state},
				"access_token":  {"tok-broker-1"},
				"refresh_token": {"ref-1"},
				"token_type":    {"bearer"},
				"expires_in":    {"7200"},
				"scope":         {"public projects profile"},
			}
			resp, err := http.PostForm("http://127.0.0.1:"+port+"/callback", form)
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
		return nil
	}, nil)
	if err != nil {
		t.Fatalf("LoginViaBroker failed: %v", err)
	}
	if tok.AccessToken != "tok-broker-1" || tok.RefreshToken != "ref-1" {
		t.Fatalf("unexpected broker token: %+v", tok)
	}

	refreshed, err := client.RefreshViaBroker(ctx, brokerSrv.URL, tok.RefreshToken)
	if err != nil {
		t.Fatalf("RefreshViaBroker failed: %v", err)
	}
	if refreshed.AccessToken != "tok-refreshed" || refreshed.RefreshToken != "ref-2" {
		t.Fatalf("unexpected refreshed broker token: %+v", refreshed)
	}
}
