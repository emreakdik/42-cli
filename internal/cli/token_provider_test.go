package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/auth"
	"github.com/emreakdik/42-cli/internal/config"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestForceRefreshIsSharedByParallelRequests(t *testing.T) {
	store := config.NewStore(t.TempDir())
	if err := store.SaveToken(&config.Token{AccessToken: "old", RefreshToken: "once"}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	hc := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		body, _ := json.Marshal(map[string]any{"access_token": "new", "refresh_token": "next", "token_type": "bearer", "expires_in": 7200})
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
	p := &storedTokenProvider{store: store, cfg: &config.Config{ClientID: "id", ClientSecret: "test"}, authClient: auth.NewClient(hc)}

	// 42 refresh tokens work once, so parallel 401s must not each spend one.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if tok, err := p.ForceRefresh(context.Background()); err != nil || tok != "new" {
				t.Errorf("got %q, %v", tok, err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Errorf("expected one refresh, got %d", calls.Load())
	}

	p.renewedAt = time.Now().Add(-time.Minute)
	if _, err := p.ForceRefresh(context.Background()); err != nil || calls.Load() != 2 {
		t.Errorf("a later 401 must refresh again: calls=%d err=%v", calls.Load(), err)
	}
}
