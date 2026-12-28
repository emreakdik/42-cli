package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/cache"
)

func hostsClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewClient(
		WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithRateLimit(1000, 100), WithMaxRetries(0),
		WithCache(cache.NewFileCache(t.TempDir())), WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)
}

func sessionsOn(prefix string, n int) []Location {
	out := make([]Location, n)
	for i := range out {
		out[i] = Location{Host: fmt.Sprintf("%s%d", prefix, i+1)}
	}
	return out
}

func TestKnownHostsWidensWindowOnQuietCampus(t *testing.T) {
	var mu sync.Mutex
	windows := map[int]bool{}
	cl := hostsClient(t, func(w http.ResponseWriter, r *http.Request) {
		from, _, ok := strings.Cut(r.URL.Query().Get("range[begin_at]"), ",")
		start, err := time.Parse(time.RFC3339, from)
		if !ok || err != nil {
			t.Errorf("request must be limited by date, got %q", r.URL.RawQuery)
		}
		days := int(time.Since(start).Hours() / 24)
		mu.Lock()
		windows[days] = true
		mu.Unlock()
		n := 0
		if r.URL.Query().Get("page[number]") == "1" {
			n = map[bool]int{true: 3, false: 100}[days < 20]
		}
		_ = json.NewEncoder(w).Encode(sessionsOn("k1r1s", n))
	})
	hosts, err := cl.GetCampusKnownHosts(context.Background(), 50)
	if err != nil || len(hosts) != 100 {
		t.Fatalf("got %d hosts, err=%v", len(hosts), err)
	}
	if !windows[7] || !windows[30] || windows[180] {
		t.Errorf("expected the 7 and 30 day windows only, got %v", windows)
	}
}

func TestKnownHostsKeepsPartialAndStaleResults(t *testing.T) {
	failFrom := 2
	cl := hostsClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page[number]") >= fmt.Sprint(failFrom) {
			http.Error(w, "slow", http.StatusGatewayTimeout)
			return
		}
		_ = json.NewEncoder(w).Encode(sessionsOn("k1r1s", 100))
	})
	hosts, err := cl.GetCampusKnownHosts(context.Background(), 50)
	if err != nil || len(hosts) != 100 {
		t.Fatalf("partial result: got %d hosts, err=%v", len(hosts), err)
	}
	if _, fresh := cl.CachedCampusKnownHosts(50); !fresh {
		t.Error("a partial list should be reused briefly instead of being refetched every time")
	}

	// Once expired and with 42 fully failing, the old list is still used.
	failFrom = 1
	key := cl.campusKnownHostsCacheKey(50)
	if err := cl.cache.Set(key, []string{"k9r1s1"}, time.Second); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	if cached, fresh := cl.CachedCampusKnownHosts(50); fresh || len(cached) != 1 {
		t.Fatalf("expected stale hosts, got %v fresh=%v", cached, fresh)
	}
	hosts, err = cl.GetCampusKnownHosts(context.Background(), 50)
	if err != nil || len(hosts) != 1 || hosts[0] != "k9r1s1" {
		t.Fatalf("expected stale fallback, got %v err=%v", hosts, err)
	}
}

func TestKnownHostsSurviveFailingWiderWindow(t *testing.T) {
	cl := hostsClient(t, func(w http.ResponseWriter, r *http.Request) {
		from, _, _ := strings.Cut(r.URL.Query().Get("range[begin_at]"), ",")
		if start, err := time.Parse(time.RFC3339, from); err != nil || time.Since(start) > 20*24*time.Hour {
			http.Error(w, "slow", http.StatusGatewayTimeout)
			return
		}
		_ = json.NewEncoder(w).Encode(sessionsOn("k1r1s", 3))
	})
	hosts, err := cl.GetCampusKnownHosts(context.Background(), 50)
	if err != nil || len(hosts) != 3 {
		t.Fatalf("got %d hosts, err=%v", len(hosts), err)
	}
}
