package meteoswiss

import (
	"context"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	// loadTimeout bounds one load, independently of the callers waiting for it.
	loadTimeout = 3 * time.Minute
	// retryAfter is how long a failed load is not retried: callers get the
	// older value (or the error) at once instead of waiting on a source that
	// is down, and MeteoSwiss is not hammered.
	retryAfter = 5 * time.Minute
)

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

	failedAt time.Time // when the last load failed, if failErr is set
	failErr  error     // error of the last load, nil after a success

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
// an older value, it returns the error. After a failure, it does not try again
// for retryAfter and answers from the older value (or the error) at once.
//
// The load runs on its own context: a caller that gives up (ctx cancelled)
// gets the older value marked stale, or ctx.Err() without one, while the load
// goes on for the other callers.
func (c *cache[T]) reload(ctx context.Context, now time.Time, load loader[T]) (snapshot[T], error) {
	c.mu.Lock()
	backingOff := c.failErr != nil && now.Sub(c.failedAt) < retryAfter
	failErr := c.failErr
	c.mu.Unlock()
	if backingOff {
		return c.fallback(failErr)
	}

	ch := c.group.DoChan("load", func() (any, error) {
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), loadTimeout)
		defer cancel()
		value, run, err := load(loadCtx)

		c.mu.Lock()
		if err != nil {
			c.failedAt, c.failErr = now, err
			c.mu.Unlock()
			return c.fallback(err)
		}
		defer c.mu.Unlock()
		c.snap = snapshot[T]{Value: value, Run: run, FetchedAt: now}
		c.has, c.invalid = true, false
		c.failErr = nil
		return c.snap, nil
	})

	select {
	case <-ctx.Done():
		return c.fallback(fmt.Errorf("refresh did not finish in time: %w", ctx.Err()))
	case res := <-ch:
		if res.Err != nil {
			return snapshot[T]{}, res.Err
		}
		return res.Val.(snapshot[T]), nil
	}
}

// fallback answers when no fresh value can be had: the older value marked
// stale with err as the reason, or err when there is no older value.
func (c *cache[T]) fallback(err error) (snapshot[T], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.has {
		return snapshot[T]{}, err
	}
	stale := c.snap
	stale.Stale, stale.Err = true, err
	return stale, nil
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
