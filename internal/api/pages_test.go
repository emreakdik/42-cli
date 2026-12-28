package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/cache"
)

// catalogServer serves total projects from /v2/cursus/21/projects, failing pages for which fail returns true.
func catalogServer(t *testing.T, total int, sendTotal bool, fail func(page int) bool) (*httptest.Server, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	var hits, inFlight, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		time.Sleep(5 * time.Millisecond)

		page, _ := strconv.Atoi(r.URL.Query().Get("page[number]"))
		size, _ := strconv.Atoi(r.URL.Query().Get("page[size]"))
		if fail != nil && fail(page) {
			http.Error(w, "boom", http.StatusBadGateway)
			return
		}
		batch := []Project{}
		for id := (page-1)*size + 1; id <= min(page*size, total); id++ {
			batch = append(batch, Project{ID: id})
		}
		if sendTotal {
			w.Header().Set("X-Total", strconv.Itoa(total))
		}
		_ = json.NewEncoder(w).Encode(batch)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits, &peak
}

func catalogClient(srv *httptest.Server, dir string) *Client {
	return NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(1000, 100),
		WithMaxRetries(0),
		WithCache(cache.NewFileCache(dir)),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)
}

func TestCursusProjectsFetchesEveryPageInOrder(t *testing.T) {
	for _, tc := range []struct {
		total     int
		sendTotal bool
	}{{353, true}, {353, false}, {60, true}, {60, false}, {0, true}, {7, false}} {
		srv, hits, peak := catalogServer(t, tc.total, tc.sendTotal, nil)
		got, err := catalogClient(srv, t.TempDir()).GetCursusProjects(context.Background(), 21)
		if err != nil || len(got) != tc.total {
			t.Fatalf("%+v: got %d projects, err=%v", tc, len(got), err)
		}
		for i, p := range got {
			if p.ID != i+1 {
				t.Fatalf("%+v: project %d has ID %d, order not preserved", tc, i, p.ID)
			}
		}
		if peak.Load() > 4 {
			t.Errorf("%+v: %d requests in flight, want at most 4", tc, peak.Load())
		}
		if tc.total == 353 && tc.sendTotal && hits.Load() != 12 {
			t.Errorf("expected exactly 12 page requests, got %d", hits.Load())
		}
	}
}

func TestCursusProjectsResumesAfterFailedPage(t *testing.T) {
	var broken atomic.Bool
	broken.Store(true)
	srv, hits, _ := catalogServer(t, 353, true, func(page int) bool { return page == 12 && broken.Load() })
	cl := catalogClient(srv, t.TempDir())

	if got, err := cl.GetCursusProjects(context.Background(), 21); err == nil {
		t.Fatalf("a missing page must fail instead of returning a partial catalog (got %d)", len(got))
	}
	broken.Store(false)
	before := hits.Load()
	got, err := cl.GetCursusProjects(context.Background(), 21)
	if err != nil || len(got) != 353 {
		t.Fatalf("retry got %d projects, err=%v", len(got), err)
	}
	// The failed page plus at most three speculative pages past the end; the 11 good ones are reused.
	if extra := hits.Load() - before; extra > 4 {
		t.Errorf("retry should reuse finished pages, made %d requests", extra)
	}
}

func TestCursusProjectsFallsBackToStaleCatalog(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	srv, _, _ := catalogServer(t, 353, true, func(int) bool { return true })
	cl := catalogClient(srv, dir)
	key := "CURSUS_ALL:" + srv.URL + "/v2/cursus/21/projects"
	if err := cl.cache.Set(key, []Project{{ID: 5}}, time.Second); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)

	got, err := cl.GetCursusProjects(context.Background(), 21)
	if err != nil || len(got) != 1 || got[0].ID != 5 {
		t.Fatalf("expected stale catalog, got %+v err=%v", got, err)
	}
	cl.noCache = true
	if _, err := cl.GetCursusProjects(context.Background(), 21); err == nil {
		t.Error("--no-cache must not hide the failure behind stale data")
	}
}

func TestProjectDataBatchesCoverAllSessions(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		var out []ProjectData
		for _, id := range strings.Split(r.URL.Query().Get("filter[project_session_id]"), ",") {
			n, _ := strconv.Atoi(id)
			out = append(out, ProjectData{ProjectSessionID: n})
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	ids := make([]int, 353)
	for i := range ids {
		ids[i] = i + 1
	}
	got, err := catalogClient(srv, t.TempDir()).GetProjectDataBySessions(context.Background(), ids)
	if err != nil || len(got) != 353 || got[352].ProjectSessionID != 353 {
		t.Fatalf("got %d rows, err=%v", len(got), err)
	}
	if hits.Load() != 4 {
		t.Errorf("expected 4 batches, got %d", hits.Load())
	}
}
