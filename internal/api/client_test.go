package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/cache"
)

type fakeTokenProvider struct {
	token        string
	refreshToken string
	refreshCalls atomic.Int32
}

func (f *fakeTokenProvider) AccessToken(_ context.Context) (string, error) {
	return f.token, nil
}

func (f *fakeTokenProvider) ForceRefresh(_ context.Context) (string, error) {
	f.refreshCalls.Add(1)
	f.token = f.refreshToken
	return f.token, nil
}

func TestClientGetMeCachesResponse(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/v2/me" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok-valid" {
			http.Error(w, `{"message":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(User{
			ID:          42,
			Login:       "eakdik",
			DisplayName: "Emre Akdik",
			Wallet:      150,
		})
	}))
	defer srv.Close()

	fc := cache.NewFileCache(filepath.Join(t.TempDir(), "cache"))
	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithCache(fc),
		WithTokenProvider(&fakeTokenProvider{token: "tok-valid"}),
	)

	ctx := context.Background()
	u1, err := cl.GetMe(ctx)
	if err != nil {
		t.Fatalf("first GetMe failed: %v", err)
	}
	u2, err := cl.GetMe(ctx)
	if err != nil {
		t.Fatalf("second GetMe failed: %v", err)
	}
	if u1.Login != "eakdik" || u2.Login != "eakdik" {
		t.Errorf("unexpected user: %+v / %+v", u1, u2)
	}
	if hits.Load() != 1 {
		t.Errorf("expected 1 HTTP hit thanks to cache, got %d", hits.Load())
	}
}

func TestClientRefreshesOn401AndRetries429(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		switch {
		case n == 1:
			// First call gets 401 -> triggers ForceRefresh.
			http.Error(w, `{"error":"invalid_token"}`, http.StatusUnauthorized)
		case n == 2:
			// Second call gets 429 with Retry-After: 1 -> triggers retry.
			w.Header().Set("Retry-After", "1")
			http.Error(w, `{"error":"rate_limit"}`, http.StatusTooManyRequests)
		default:
			if r.Header.Get("Authorization") != "Bearer tok-new" {
				http.Error(w, "wrong token", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(User{ID: 99, Login: "norminet"})
		}
	}))
	defer srv.Close()

	tp := &fakeTokenProvider{token: "tok-old", refreshToken: "tok-new"}
	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithTokenProvider(tp),
	)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	u, err := cl.GetUser(ctx, "norminet")
	if err != nil {
		t.Fatalf("GetUser failed: %v", err)
	}
	if u.Login != "norminet" {
		t.Errorf("unexpected user: %+v", u)
	}
	if tp.refreshCalls.Load() != 1 {
		t.Errorf("expected 1 ForceRefresh call, got %d", tp.refreshCalls.Load())
	}
	if calls.Load() != 3 {
		t.Errorf("expected 3 HTTP calls (401 -> 429 -> 200), got %d", calls.Load())
	}
}

func TestClientParses403MissingScopes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="42 API", error="insufficient scope", error_description="The action need the following scopes: [projects profile]"`)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"Forbidden","message":"Insufficient scope"}`))
	}))
	defer srv.Close()

	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)

	_, err := cl.GetMe(context.Background())
	if err == nil {
		t.Fatal("expected error on 403")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403, got %d", apiErr.StatusCode)
	}
	if len(apiErr.MissingScopes) != 2 || apiErr.MissingScopes[0] != "projects" || apiErr.MissingScopes[1] != "profile" {
		t.Errorf("unexpected missing scopes: %v", apiErr.MissingScopes)
	}
}

func TestClientCoalitionsAndLocationStats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/users/42/coalitions":
			_ = json.NewEncoder(w).Encode([]Coalition{{ID: 1, Name: "Federation", Color: "#4180DB", Score: 9000}})
		case "/v2/users/42/locations_stats":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"2026-12-13": "03:30:00.000000",
				"2026-12-14": "04:15:00.000000",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)

	coals, err := cl.GetUserCoalitions(context.Background(), 42)
	if err != nil {
		t.Fatalf("GetUserCoalitions failed: %v", err)
	}
	if len(coals) != 1 || coals[0].Name != "Federation" {
		t.Errorf("unexpected coalitions: %+v", coals)
	}

	stats, err := cl.GetUserLocationStats(context.Background(), 42)
	if err != nil {
		t.Fatalf("GetUserLocationStats failed: %v", err)
	}
	if len(stats) != 2 {
		t.Errorf("unexpected stats: %+v", stats)
	}
}
