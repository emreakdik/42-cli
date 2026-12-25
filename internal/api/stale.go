package api

import (
	"context"
	"sync"
	"time"
)

// Staleness records whether requests made with an AllowStale context were answered with expired
// cache entries.
type Staleness struct {
	mu     sync.Mutex
	oldest time.Duration
}

// Oldest returns the age of the oldest expired answer, or 0 if every answer was current.
func (s *Staleness) Oldest() time.Duration {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.oldest
}

func (s *Staleness) record(age time.Duration) {
	s.mu.Lock()
	s.oldest = max(s.oldest, age)
	s.mu.Unlock()
}

type stalenessKey struct{}

// AllowStale lets reads made with the returned context answer at once from recently expired cache
// entries instead of waiting for 42. The caller must check the Staleness and load the data again
// without AllowStale. Never use it to decide on a change (register, delete, ...).
func AllowStale(ctx context.Context) (context.Context, *Staleness) {
	s := &Staleness{}
	return context.WithValue(ctx, stalenessKey{}, s), s
}

// RequireFresh undoes AllowStale for the returned context.
func RequireFresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, stalenessKey{}, (*Staleness)(nil))
}

func stalenessFrom(ctx context.Context) *Staleness {
	s, _ := ctx.Value(stalenessKey{}).(*Staleness)
	return s
}

// maxStaleFor is how long after its expiry an answer may still be shown while a new one loads.
// Data that changes by the minute gets minutes; the project catalog hardly ever changes.
func maxStaleFor(ttl time.Duration) time.Duration {
	switch {
	case ttl < time.Minute:
		return 5 * time.Minute
	case ttl == time.Minute:
		return 15 * time.Minute
	case ttl < ttlCatalog:
		return 24 * time.Hour
	default:
		return maxStaleCatalog
	}
}

// fromCache loads key into dst if the entry is current, or recently expired and ctx allows that.
func (c *Client) fromCache(ctx context.Context, key string, ttl time.Duration, dst any) bool {
	if c.cache == nil || c.noCache {
		return false
	}
	staleness := stalenessFrom(ctx)
	var maxStale time.Duration
	if staleness != nil {
		maxStale = maxStaleFor(ttl)
	}
	age, hit, err := c.cache.GetStale(key, dst, maxStale)
	if err != nil || !hit {
		return false
	}
	if age > 0 {
		staleness.record(age)
	}
	return true
}
