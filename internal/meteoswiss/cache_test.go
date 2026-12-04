package meteoswiss

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	t0     = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	run0   = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	maxAge = 24 * time.Hour
)

// countingLoader returns a loader that counts its calls and returns the
// call number as the value.
func countingLoader(calls *atomic.Int32) loader[int] {
	return func(context.Context) (int, time.Time, error) {
		return int(calls.Add(1)), run0, nil
	}
}

// mustGet calls c.get and fails the test on error.
func mustGet(t *testing.T, c *cache[int], now time.Time, load loader[int]) snapshot[int] {
	t.Helper()
	snap, err := c.get(context.Background(), now, maxAge, load)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	return snap
}

func TestCacheReusesFreshValue(t *testing.T) {
	var c cache[int]
	var calls atomic.Int32
	ctx := context.Background()

	mustGet(t, &c, t0, countingLoader(&calls))
	snap, err := c.get(ctx, t0.Add(23*time.Hour), maxAge, countingLoader(&calls))

	if err != nil || snap.Value != 1 || calls.Load() != 1 {
		t.Errorf("got value %d, err %v, %d loads; want value 1, no error, 1 load", snap.Value, err, calls.Load())
	}
	if !snap.FetchedAt.Equal(t0) || !snap.Run.Equal(run0) {
		t.Errorf("FetchedAt/Run = %v/%v, want %v/%v", snap.FetchedAt, snap.Run, t0, run0)
	}
}

func TestCacheReloadsAfterMaxAge(t *testing.T) {
	var c cache[int]
	var calls atomic.Int32

	mustGet(t, &c, t0, countingLoader(&calls))
	snap := mustGet(t, &c, t0.Add(maxAge+time.Second), countingLoader(&calls))

	if calls.Load() != 2 || snap.Value != 2 {
		t.Errorf("got %d loads, value %d; want 2 loads, value 2", calls.Load(), snap.Value)
	}
}

func TestCacheInvalidateForcesReload(t *testing.T) {
	var c cache[int]
	var calls atomic.Int32

	mustGet(t, &c, t0, countingLoader(&calls))
	c.invalidate()
	mustGet(t, &c, t0.Add(time.Minute), countingLoader(&calls))

	if calls.Load() != 2 {
		t.Errorf("got %d loads, want 2", calls.Load())
	}
}

func TestCacheConcurrentLoadsShareOne(t *testing.T) {
	var c cache[int]
	var calls atomic.Int32
	release := make(chan struct{})
	load := func(context.Context) (int, time.Time, error) {
		calls.Add(1)
		<-release // hold the load until every caller is waiting
		return 42, run0, nil
	}

	const callers = 10
	results := make([]int, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			snap, err := c.get(context.Background(), t0, maxAge, load)
			if err != nil {
				t.Errorf("caller %d: %v", i, err)
			}
			results[i] = snap.Value
		})
	}
	time.Sleep(50 * time.Millisecond) // let the callers reach the cache
	close(release)
	wg.Wait()

	if calls.Load() != 1 {
		t.Errorf("got %d loads, want 1", calls.Load())
	}
	for i, v := range results {
		if v != 42 {
			t.Errorf("caller %d got %d, want 42", i, v)
		}
	}
}

func TestCacheCallerCancelDoesNotFailOthers(t *testing.T) {
	var c cache[int]
	started := make(chan struct{})
	release := make(chan struct{})
	load := func(ctx context.Context) (int, time.Time, error) {
		close(started)
		<-release
		if err := ctx.Err(); err != nil {
			return 0, time.Time{}, err // the load must not see caller A's cancellation
		}
		return 7, run0, nil
	}

	ctxA, cancelA := context.WithCancel(context.Background())
	errA := make(chan error, 1)
	go func() {
		_, err := c.get(ctxA, t0, maxAge, load)
		errA <- err
	}()
	<-started

	type result struct {
		snap snapshot[int]
		err  error
	}
	resB := make(chan result, 1)
	go func() {
		snap, err := c.get(context.Background(), t0, maxAge, load)
		resB <- result{snap, err}
	}()

	cancelA()
	if err := <-errA; !errors.Is(err, context.Canceled) {
		t.Errorf("caller A: err = %v, want context.Canceled", err)
	}
	close(release)
	if b := <-resB; b.err != nil || b.snap.Value != 7 {
		t.Errorf("caller B: value %d, err %v; want 7, no error", b.snap.Value, b.err)
	}
}

func TestCacheStaleOnError(t *testing.T) {
	var c cache[int]
	ctx := context.Background()
	mustGet(t, &c, t0, func(context.Context) (int, time.Time, error) { return 1, run0, nil })

	failing := func(context.Context) (int, time.Time, error) { return 0, time.Time{}, errors.New("network down") }
	snap, err := c.get(ctx, t0.Add(25*time.Hour), maxAge, failing)

	if err != nil {
		t.Fatalf("err = %v, want the old value instead", err)
	}
	if snap.Value != 1 || !snap.Stale || snap.Err == nil {
		t.Errorf("got value %d, stale %v, err %v; want old value 1, stale, with the refresh error", snap.Value, snap.Stale, snap.Err)
	}
	if !snap.FetchedAt.Equal(t0) {
		t.Errorf("FetchedAt = %v, want the old %v", snap.FetchedAt, t0)
	}
}

func TestCacheErrorWithoutValue(t *testing.T) {
	var c cache[int]
	failing := func(context.Context) (int, time.Time, error) { return 0, time.Time{}, errors.New("network down") }

	if _, err := c.get(context.Background(), t0, maxAge, failing); err == nil {
		t.Error("want an error when nothing was ever loaded")
	}
}

func TestCacheStaleWhenCallerGivesUp(t *testing.T) {
	var c cache[int]
	mustGet(t, &c, t0, func(context.Context) (int, time.Time, error) { return 1, run0, nil })

	release := make(chan struct{})
	defer close(release)
	hanging := func(context.Context) (int, time.Time, error) {
		<-release // MeteoSwiss hangs instead of refusing
		return 2, run0, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	snap, err := c.get(ctx, t0.Add(25*time.Hour), maxAge, hanging)
	if err != nil {
		t.Fatalf("err = %v, want the old value instead", err)
	}
	if snap.Value != 1 || !snap.Stale || snap.Err == nil {
		t.Errorf("got value %d, stale %v, err %v; want old value 1, stale, with a reason", snap.Value, snap.Stale, snap.Err)
	}
}

func TestCacheBacksOffAfterFailure(t *testing.T) {
	var c cache[int]
	mustGet(t, &c, t0, func(context.Context) (int, time.Time, error) { return 1, run0, nil })

	var failures atomic.Int32
	failing := func(context.Context) (int, time.Time, error) {
		failures.Add(1)
		return 0, time.Time{}, errors.New("network down")
	}
	down := t0.Add(25 * time.Hour)

	mustGet(t, &c, down, failing)
	snap := mustGet(t, &c, down.Add(time.Minute), failing)
	if failures.Load() != 1 {
		t.Errorf("one minute after a failure: %d load attempts, want 1 (no retry yet)", failures.Load())
	}
	if !snap.Stale || snap.Err == nil || snap.Value != 1 {
		t.Errorf("during back-off: got value %d, stale %v, err %v; want old value, stale, with the error", snap.Value, snap.Stale, snap.Err)
	}

	mustGet(t, &c, down.Add(retryAfter+time.Second), failing)
	if failures.Load() != 2 {
		t.Errorf("after the back-off: %d load attempts, want 2", failures.Load())
	}
}

func TestCacheBacksOffWithoutValue(t *testing.T) {
	var c cache[int]
	var failures atomic.Int32
	failing := func(context.Context) (int, time.Time, error) {
		failures.Add(1)
		return 0, time.Time{}, errors.New("network down")
	}

	c.get(context.Background(), t0, maxAge, failing) //nolint:errcheck // the error is the point
	if _, err := c.get(context.Background(), t0.Add(time.Minute), maxAge, failing); err == nil {
		t.Error("during back-off without data: want the last error")
	}
	if failures.Load() != 1 {
		t.Errorf("got %d load attempts, want 1", failures.Load())
	}
}
