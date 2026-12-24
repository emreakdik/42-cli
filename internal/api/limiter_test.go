package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync"
	"testing"
	"time"
)

func TestWindowLimiterNeverExceedsLimit(t *testing.T) {
	const window = 60 * time.Millisecond
	l := newWindowLimiter(2, window)
	var mu sync.Mutex
	var sent []time.Time
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start, err := l.Wait(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			if i%3 == 0 {
				time.Sleep(15 * time.Millisecond) // slow connection setup
			}
			l.Sent(start)
			mu.Lock()
			sent = append(sent, start.at)
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.Slice(sent, func(i, j int) bool { return sent[i].Before(sent[j]) })
	for i := 2; i < len(sent); i++ {
		// A slow neighbour admitted earlier may be written late, so allow that delay.
		if gap := sent[i].Sub(sent[i-2]); gap < window-16*time.Millisecond {
			t.Errorf("requests %d and %d are only %v apart", i-2, i, gap)
		}
	}
	if total := sent[len(sent)-1].Sub(sent[0]); total > 8*window {
		t.Errorf("12 requests took %v, limiter is too slow", total)
	}
}

func TestWindowLimiterHonoursContext(t *testing.T) {
	l := newWindowLimiter(1, time.Hour)
	if _, err := l.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := l.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline error, got %v", err)
	}
}

func TestClientStaysUnder42RateLimit(t *testing.T) {
	// The server enforces 42's rule: 2 requests per sliding second.
	var mu sync.Mutex
	var seen []time.Time
	rejected := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if n := len(seen); n >= 2 && now.Sub(seen[n-2]) < time.Second {
			rejected++
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		seen = append(seen, now)
		_ = json.NewEncoder(w).Encode(User{ID: 1})
	}))
	defer srv.Close()
	cl := NewClient(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithTokenProvider(&fakeTokenProvider{token: "tok"}))

	begin := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := cl.GetMe(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if rejected != 0 {
		t.Errorf("%d requests were rejected with 429", rejected)
	}
	if took := time.Since(begin); took > 3*time.Second {
		t.Errorf("6 requests took %v", took)
	}
}

func TestRateLimitResponsePausesOtherRequests(t *testing.T) {
	var mu sync.Mutex
	var times []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		times = append(times, time.Now())
		first := len(times) == 1
		mu.Unlock()
		if first {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode(User{ID: 1})
	}))
	defer srv.Close()
	cl := NewClient(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithRateLimit(100, 10), WithTokenProvider(&fakeTokenProvider{token: "tok"}))
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = cl.GetMe(context.Background())
		}()
		time.Sleep(100 * time.Millisecond) // the second request starts after the 429
	}
	wg.Wait()
	for _, at := range times[1:] {
		if at.Sub(times[0]) < 990*time.Millisecond {
			t.Errorf("a request went out %v after the 429", at.Sub(times[0]))
		}
	}
}
