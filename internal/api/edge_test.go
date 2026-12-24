package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func edgeClient(t *testing.T, edge http.HandlerFunc, direct http.HandlerFunc, opts ...Option) *Client {
	t.Helper()
	e, d := httptest.NewServer(edge), httptest.NewServer(direct)
	t.Cleanup(e.Close)
	t.Cleanup(d.Close)
	return NewClient(append([]Option{WithBaseURL(d.URL), WithCacheProxyURL(e.URL), WithRateLimit(1000, 100), WithBaseBackoff(time.Millisecond),
		WithTokenProvider(&fakeTokenProvider{token: "tok"})}, opts...)...)
}

func TestUnreachableEdgeIsSkipped(t *testing.T) {
	var edgeHits, directHits atomic.Int32
	cl := edgeClient(t, func(w http.ResponseWriter, _ *http.Request) {
		edgeHits.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}, func(w http.ResponseWriter, _ *http.Request) {
		directHits.Add(1)
		_ = json.NewEncoder(w).Encode(Project{ID: 1})
	})
	for i := 0; i < 3; i++ {
		if _, err := cl.GetProject(context.Background(), "libft"); err != nil {
			t.Fatal(err)
		}
	}
	first := edgeHits.Load() // the transport itself may retry a dropped connection
	if directHits.Load() != 3 || first > 2 {
		t.Errorf("edge=%d direct=%d: a dead worker should be tried once, then skipped", first, directHits.Load())
	}
	cl.edge.downUntil = time.Now().Add(-time.Second)
	if _, err := cl.GetProject(context.Background(), "libft"); err != nil || edgeHits.Load() == first {
		t.Errorf("the worker should be tried again after the cooldown: edge=%d err=%v", edgeHits.Load(), err)
	}
}

func TestEdgeMissesCountTowardTheRateLimit(t *testing.T) {
	run := func(xCache string) time.Duration {
		cl := edgeClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Cache", xCache)
			_ = json.NewEncoder(w).Encode(Project{ID: 1})
		}, func(http.ResponseWriter, *http.Request) { t.Error("unexpected direct request") }, WithRateLimit(10, 1))
		begin := time.Now()
		for i := 0; i < 6; i++ {
			if _, err := cl.GetProject(context.Background(), "libft"); err != nil {
				t.Fatal(err)
			}
		}
		return time.Since(begin)
	}
	if d := run("MISS"); d < 480*time.Millisecond {
		t.Errorf("misses reach 42 and must be paced, 6 took %v", d)
	}
	if d := run("HIT"); d > 400*time.Millisecond {
		t.Errorf("hits cost 42 nothing and must not be paced, 6 took %v", d)
	}
}

func TestHeavyPagesRetryTimeoutsOnce(t *testing.T) {
	var mu sync.Mutex
	hits := map[bool]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path == "/heavy"]++
		mu.Unlock()
		<-r.Context().Done()
	}))
	defer srv.Close()
	cl := NewClient(WithBaseURL(srv.URL), WithRateLimit(1000, 100), WithBaseBackoff(time.Millisecond), WithTokenProvider(&fakeTokenProvider{token: "tok"}))
	var dst any
	for _, heavy := range []bool{true, false} {
		path := map[bool]string{true: "/heavy", false: "/light"}[heavy]
		if _, err := cl.getJSONWith(context.Background(), path, 0, &dst, requestOptions{timeout: 40 * time.Millisecond, heavy: heavy}); err == nil {
			t.Fatal("expected a timeout")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if hits[true] != 2 || hits[false] != 3 {
		t.Errorf("attempts: heavy=%d light=%d, want 2 and 3", hits[true], hits[false])
	}
}
