package api

import (
	"context"
	"sync"
	"time"
)

// windowLimiter allows at most limit request starts in any sliding window. 42 counts requests
// per second this way, so a token bucket, which can fit burst+1 requests into one second,
// triggers 429 responses.
type windowLimiter struct {
	mu          sync.Mutex
	limit       int
	window      time.Duration
	starts      []*requestStart // most recent starts, oldest first, at most limit entries
	pausedUntil time.Time
}

// requestStart is one admitted request. Its time moves forward to the moment the request is
// written, because a new connection can delay the first request past its admission.
type requestStart struct {
	at time.Time
}

func newWindowLimiter(limit int, window time.Duration) *windowLimiter {
	return &windowLimiter{limit: limit, window: window}
}

// Wait blocks until another request may start.
func (l *windowLimiter) Wait(ctx context.Context) (*requestStart, error) {
	for {
		l.mu.Lock()
		now := time.Now()
		ready := l.pausedUntil
		if len(l.starts) >= l.limit {
			if t := l.starts[0].at.Add(l.window); t.After(ready) {
				ready = t
			}
		}
		if !ready.After(now) {
			start := &requestStart{at: now}
			l.starts = append(l.starts, start)
			if len(l.starts) > l.limit {
				l.starts = l.starts[1:]
			}
			l.mu.Unlock()
			return start, nil
		}
		l.mu.Unlock()

		timer := time.NewTimer(ready.Sub(now))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
			// Check again: a start may have moved or another waiter may have taken the slot.
		}
	}
}

// Sent records that the request was written to the connection just now.
func (l *windowLimiter) Sent(start *requestStart) {
	l.mu.Lock()
	start.at = time.Now()
	l.mu.Unlock()
}

// Pause holds every request back for d, used after 42 answers 429.
func (l *windowLimiter) Pause(d time.Duration) {
	l.mu.Lock()
	if until := time.Now().Add(d); until.After(l.pausedUntil) {
		l.pausedUntil = until
	}
	l.mu.Unlock()
}
