package cli

import (
	"context"
	"sync"
	"time"

	"github.com/emreakdik/42-cli/internal/api"
)

// coalitionWait caps how long a profile waits for its coalition, which only colors the card
// but regularly takes 42 several seconds.
const coalitionWait = time.Second

// firstCoalitionWait applies to the user's own profile until a copy is cached. Giving up after
// coalitionWait every time would mean never having one to show while 42 is slow.
const firstCoalitionWait = 3 * time.Second

// ownCoalitionWait picks the wait for the user's own profile.
func ownCoalitionWait(f profileExtrasFetcher, userID int) time.Duration {
	if len(f.CachedUserCoalitions(userID)) == 0 {
		return firstCoalitionWait
	}
	return coalitionWait
}

// inParallel runs independent requests at the same time and waits for all of them.
// The API client keeps them within 42's rate limit.
func inParallel(fns ...func()) {
	var wg sync.WaitGroup
	for _, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn()
		}()
	}
	wg.Wait()
}

// profileExtrasFetcher loads the optional parts of a profile card.
type profileExtrasFetcher interface {
	GetUserCoalitions(ctx context.Context, userID int) ([]api.Coalition, error)
	CachedUserCoalitions(userID int) []api.Coalition
	GetUserLocationStats(ctx context.Context, userID int) (map[string]string, error)
}

// fetchProfileExtras loads coalitions and location stats, plus any extra requests, in parallel.
// If maxWait is positive, coalitions slower than that are replaced by the last cached copy;
// skipped is true when there is none to show.
func fetchProfileExtras(ctx context.Context, f profileExtrasFetcher, userID int, maxWait time.Duration, extra ...func()) (coalitions []api.Coalition, stats map[string]string, skipped bool) {
	coalCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		coalitions []api.Coalition
		err        error
	}
	done := make(chan result, 1)
	begin := time.Now()
	go func() {
		c, err := f.GetUserCoalitions(coalCtx, userID)
		done <- result{c, err}
	}()

	inParallel(append(extra, func() { stats, _ = f.GetUserLocationStats(ctx, userID) })...)

	var timeout <-chan time.Time
	if maxWait > 0 {
		timer := time.NewTimer(max(maxWait-time.Since(begin), 0))
		defer timer.Stop()
		timeout = timer.C
	}
	select {
	case res := <-done:
		if res.err == nil {
			return res.coalitions, stats, false
		}
	case <-timeout:
		select {
		case res := <-done: // finished while the other requests were running
			if res.err == nil {
				return res.coalitions, stats, false
			}
		default:
		}
	}
	coalitions = f.CachedUserCoalitions(userID)
	return coalitions, stats, len(coalitions) == 0
}
