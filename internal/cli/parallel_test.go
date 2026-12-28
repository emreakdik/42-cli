package cli

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/api"
)

type fakeExtras struct {
	delay  time.Duration
	err    error
	cached []api.Coalition
}

func (f fakeExtras) GetUserCoalitions(ctx context.Context, _ int) ([]api.Coalition, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(f.delay):
		return []api.Coalition{{Name: "live"}}, f.err
	}
}
func (f fakeExtras) CachedUserCoalitions(int) []api.Coalition { return f.cached }
func (f fakeExtras) GetUserLocationStats(context.Context, int) (map[string]string, error) {
	return map[string]string{"2026-12-16": "01:00:00"}, nil
}

func TestFetchProfileExtras(t *testing.T) {
	old := []api.Coalition{{Name: "old"}}
	for _, tc := range []struct {
		name    string
		fetcher fakeExtras
		maxWait time.Duration
		want    string
		skipped bool
	}{
		{"fast", fakeExtras{}, 50 * time.Millisecond, "live", false},
		{"slow with cached copy", fakeExtras{delay: time.Minute, cached: old}, 30 * time.Millisecond, "old", false},
		{"slow without cached copy", fakeExtras{delay: time.Minute}, 30 * time.Millisecond, "", true},
		{"failed", fakeExtras{err: errors.New("boom"), cached: old}, 50 * time.Millisecond, "old", false},
		{"unlimited wait", fakeExtras{delay: 80 * time.Millisecond}, 0, "live", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ran := false
			begin := time.Now()
			coals, stats, skipped := fetchProfileExtras(context.Background(), tc.fetcher, 1, tc.maxWait, func() { ran = true })
			got := ""
			if len(coals) > 0 {
				got = coals[0].Name
			}
			if got != tc.want || skipped != tc.skipped || len(stats) != 1 || !ran {
				t.Errorf("coalition=%q skipped=%v stats=%d ran=%v", got, skipped, len(stats), ran)
			}
			if time.Since(begin) > 5*time.Second {
				t.Errorf("waited %v for an optional request", time.Since(begin))
			}
		})
	}
}

func TestOwnCoalitionWait(t *testing.T) {
	if got := ownCoalitionWait(fakeExtras{}, 1); got != firstCoalitionWait {
		t.Errorf("without a cached copy: %v", got)
	}
	if got := ownCoalitionWait(fakeExtras{cached: []api.Coalition{{Name: "old"}}}, 1); got != coalitionWait {
		t.Errorf("with a cached copy: %v", got)
	}
}
