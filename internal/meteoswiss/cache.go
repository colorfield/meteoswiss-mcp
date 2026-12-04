package meteoswiss

import (
	"context"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// loadTimeout bounds one load, independently of the callers waiting for it.
const loadTimeout = 3 * time.Minute

// snapshot is a cached value with when it was loaded and from which forecast
// run. Stale is set when a refresh failed and an older value is served
// instead; Err then says why the refresh failed.
type snapshot[T any] struct {
	Value     T
	Run       time.Time
	FetchedAt time.Time
	Stale     bool
	Err       error
}

// loader loads a fresh value and the forecast run it comes from.
type loader[T any] func(ctx context.Context) (value T, run time.Time, err error)

// cache keeps one value in memory and reloads it when it gets too old.
// Concurrent callers share a single load. The zero value is ready to use; a
// cache must not be copied after first use.
type cache[T any] struct {
	mu      sync.Mutex // guards the fields below
	has     bool       // a value was loaded at least once
	invalid bool       // invalidate was called since the last load
	snap    snapshot[T]

	group singleflight.Group
}

// get returns the cached value if it is younger than maxAge, otherwise it
// reloads it as reload does.
func (c *cache[T]) get(ctx context.Context, now time.Time, maxAge time.Duration, load loader[T]) (snapshot[T], error) {
	c.mu.Lock()
	fresh := c.has && !c.invalid && now.Sub(c.snap.FetchedAt) < maxAge
	snap := c.snap
	c.mu.Unlock()

	if fresh {
		return snap, nil
	}
	return c.reload(ctx, now, load)
}

// reload loads a new value, whatever the age of the cached one. When the load
// fails and an older value exists, it returns that value marked stale; without
// an older value, it returns the error.
//
// The load runs on its own context: a caller that gives up (ctx cancelled)
// gets ctx.Err() at once, but the load goes on for the other callers.
func (c *cache[T]) reload(ctx context.Context, now time.Time, load loader[T]) (snapshot[T], error) {
	ch := c.group.DoChan("load", func() (any, error) {
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), loadTimeout)
		defer cancel()
		value, run, err := load(loadCtx)

		c.mu.Lock()
		defer c.mu.Unlock()
		if err != nil {
			if !c.has {
				return nil, err
			}
			stale := c.snap
			stale.Stale, stale.Err = true, err
			return stale, nil
		}
		c.snap = snapshot[T]{Value: value, Run: run, FetchedAt: now}
		c.has, c.invalid = true, false
		return c.snap, nil
	})

	select {
	case <-ctx.Done():
		return snapshot[T]{}, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return snapshot[T]{}, res.Err
		}
		return res.Val.(snapshot[T]), nil
	}
}

// invalidate makes the next get reload. The current value stays available as
// a stale fallback if that reload fails.
func (c *cache[T]) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.invalid = true
}

// fetchedAt returns when the current value was loaded, and whether there is
// one.
func (c *cache[T]) fetchedAt() (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap.FetchedAt, c.has
}
