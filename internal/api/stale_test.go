package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/cache"
)

// ageCache makes every cached answer look as if it had been stored age ago.
func ageCache(t *testing.T, dir string, age time.Duration) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var env map[string]json.RawMessage
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatal(err)
		}
		env["stored_at"], _ = json.Marshal(time.Now().Add(-age))
		raw, _ = json.Marshal(env)
		if err := os.WriteFile(file, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func staleClient(t *testing.T, handler http.HandlerFunc) (*Client, string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	return NewClient(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithRateLimit(1000, 100),
		WithCache(cache.NewFileCache(dir)), WithTokenProvider(&fakeTokenProvider{token: "t"})), dir, &hits
}

func TestAllowStaleAnswersWithoutARequest(t *testing.T) {
	cl, dir, hits := staleClient(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"id":42,"login":"eakdik"}`)
	})
	ctx := context.Background()
	if _, err := cl.GetMe(ctx); err != nil {
		t.Fatal(err)
	}

	stale, s := AllowStale(ctx)
	if _, err := cl.GetMe(stale); err != nil || s.Oldest() != 0 {
		t.Fatalf("a current entry is not stale: age=%v err=%v", s.Oldest(), err)
	}

	ageCache(t, dir, time.Hour)
	me, err := cl.GetMe(stale)
	if err != nil || me.Login != "eakdik" || hits.Load() != 1 {
		t.Fatalf("expected the old answer without a request: %+v hits=%d err=%v", me, hits.Load(), err)
	}
	if s.Oldest() < time.Hour {
		t.Errorf("age not reported: %v", s.Oldest())
	}

	if _, err := cl.GetMe(RequireFresh(stale)); err != nil || hits.Load() != 2 {
		t.Errorf("RequireFresh must ask 42: hits=%d err=%v", hits.Load(), err)
	}
	ageCache(t, dir, 48*time.Hour)
	if _, err := cl.GetMe(stale); err != nil || hits.Load() != 3 {
		t.Errorf("very old data must not be shown: hits=%d err=%v", hits.Load(), err)
	}
}

func TestLiveDataGoesStaleWithinMinutes(t *testing.T) {
	cl, dir, hits := staleClient(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[]`) })
	stale, _ := AllowStale(context.Background())
	load := func() {
		_, _ = cl.GetCampusActiveLocations(stale, 50)
		_, _ = cl.GetMyUpcomingEvaluations(stale)
	}
	load()
	ageCache(t, dir, 4*time.Minute)
	load()
	if hits.Load() != 2 {
		t.Errorf("4 minutes old: expected no new request, hits=%d", hits.Load())
	}
	ageCache(t, dir, 10*time.Minute)
	load()
	if hits.Load() != 3 {
		t.Errorf("10 minutes old: only the seats must be loaded again, hits=%d", hits.Load())
	}
}

func TestStaleCatalogPagesAreNotStoredAsNew(t *testing.T) {
	cl, dir, hits := staleClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Total", "1")
		fmt.Fprint(w, `[{"id":1}]`)
	})
	if _, err := cl.GetCursusProjects(context.Background(), 21); err != nil {
		t.Fatal(err)
	}
	first := hits.Load()
	_ = cl.cache.Delete(fmt.Sprintf("CURSUS_ALL:%s/v2/cursus/21/projects", cl.baseURL))
	ageCache(t, dir, 2*time.Hour)
	stale, _ := AllowStale(context.Background())
	if _, err := cl.GetCursusProjects(stale, 21); err != nil || hits.Load() == first {
		t.Errorf("old pages must be loaded again: hits=%d err=%v", hits.Load(), err)
	}
}

func TestForgetUserDropsPastEvaluations(t *testing.T) {
	cl, _, hits := staleClient(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[]`) })
	ctx := context.Background()
	_, _ = cl.GetMyPastEvaluations(ctx, 20)
	cl.ForgetUser()
	stale, _ := AllowStale(ctx)
	if _, err := cl.GetMyPastEvaluations(stale, 20); err != nil || hits.Load() != 2 {
		t.Errorf("the next user must not see them: hits=%d err=%v", hits.Load(), err)
	}
}
