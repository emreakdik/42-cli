package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/emreakdik/42-cli/internal/cache"
)

func TestIdentityIsReusedUntilForgotten(t *testing.T) {
	hits := 0
	user := User{ID: 1, Login: "first", Wallet: 9, Campus: []Campus{{ID: 50}}, CursusUsers: []CursusUser{{CursusID: 21}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_ = json.NewEncoder(w).Encode(user)
	}))
	defer srv.Close()
	dir := t.TempDir()
	open := func(scope string) *Client {
		return NewClient(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithRateLimit(1000, 100),
			WithCache(cache.NewFileCache(dir)), WithIdentityScope(scope), WithTokenProvider(&fakeTokenProvider{token: "tok"}))
	}
	ctx := context.Background()
	get := func(c *Client) *User {
		t.Helper()
		u, err := c.GetIdentity(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}

	a := open("a")
	get(a)
	a.InvalidateCache("/v2/me") // the full profile expires long before the identity
	if u := get(open("a")); hits != 1 || u.Login != "first" || u.Campus[0].ID != 50 || u.CursusUsers[0].CursusID != 21 {
		t.Fatalf("expected the cached identity: hits=%d user=%+v", hits, u)
	}

	// Another config directory must not see it.
	user.Login = "other"
	if u := get(open("b")); u.Login != "other" {
		t.Errorf("identity leaked between configs: %q", u.Login)
	}

	// Signing in as someone else must not see it either.
	user.Login = "second"
	a.ForgetUser()
	if u := get(a); u.Login != "second" {
		t.Errorf("old identity survived a new login: %q", u.Login)
	}
}

func TestForbiddenAttachmentsAreRemembered(t *testing.T) {
	hits, status := 0, http.StatusForbidden
	cl := hostsClient(t, func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(status)
	})
	for i := 0; i < 3; i++ {
		if _, err := cl.GetProjectAttachments(context.Background(), 7); err == nil {
			t.Fatal("expected an error")
		}
	}
	if hits != 1 {
		t.Errorf("a 403 should be asked once, got %d requests", hits)
	}
	status = http.StatusNotFound
	hits = 0
	for i := 0; i < 2; i++ {
		_, _ = cl.GetProjectAttachments(context.Background(), 8)
	}
	if hits != 2 {
		t.Errorf("other errors must not be remembered, got %d requests", hits)
	}
}
