package api

import (
	"context"
	"sync"
	"time"
)

// pageOptions controls how fetchPages walks a paginated 42 API list.
type pageOptions struct {
	size    int           // page[size]; a shorter page marks the end of the list
	max     int           // safety cap on the number of pages
	workers int           // maximum pages in flight at once
	ttl     time.Duration // per-page cache TTL (0 disables page caching)
	timeout time.Duration // per-attempt timeout override (0 keeps the client default)
	heavy   bool          // 42 needs seconds to build each page, so retry timeouts only once
}

// fetchPages downloads a paginated list with at most opts.workers requests in flight and returns
// the items in page order. The last page is found from the X-Total header when available, or from
// the first short page otherwise. If a page inside the list fails, the items before it are
// returned together with the error.
func fetchPages[T any](ctx context.Context, c *Client, opts pageOptions, pathFor func(page int) string) ([]T, error) {
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		next  = 1
		last  = opts.max
		pages = make(map[int][]T)
		errs  = make(map[int]error)
	)
	stopAt := func(page int) {
		if page < last {
			last = page
		}
	}

	worker := func() {
		defer wg.Done()
		for {
			mu.Lock()
			if next > last {
				mu.Unlock()
				return
			}
			page := next
			next++
			mu.Unlock()

			var batch []T
			total, err := c.getJSONWith(ctx, pathFor(page), opts.ttl, &batch, requestOptions{timeout: opts.timeout, heavy: opts.heavy})

			mu.Lock()
			if err != nil {
				errs[page] = err
				stopAt(page)
			} else {
				pages[page] = batch
				if len(batch) < opts.size {
					stopAt(page)
				}
				if total > 0 {
					stopAt((total + opts.size - 1) / opts.size)
				}
			}
			mu.Unlock()
		}
	}
	for i := 0; i < max(opts.workers, 1); i++ {
		wg.Add(1)
		go worker()
	}
	wg.Wait()

	var all []T
	for page := 1; page <= last; page++ {
		if err := errs[page]; err != nil {
			return all, err
		}
		all = append(all, pages[page]...)
	}
	return all, nil
}
