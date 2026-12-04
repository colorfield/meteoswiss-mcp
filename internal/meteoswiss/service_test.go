package meteoswiss

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fixtureRun is the reference time of the files in testdata/run.
var fixtureRun = time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC)

// fakeFetcher serves testdata/points.csv and testdata/run/*.csv, counts how
// often each URL is opened, and fails every call while fail is set.
type fakeFetcher struct {
	fail atomic.Bool

	mu     sync.Mutex
	opened map[string]int
}

const fakePointsURL = "fake://points.csv"

func fakeRunURL(param string) string { return "fake://run/" + param + ".csv" }

func (f *fakeFetcher) PointsURL() string { return fakePointsURL }

func (f *fakeFetcher) LatestRun(_ context.Context, params []string) (Run, error) {
	if f.fail.Load() {
		return Run{}, errors.New("network down")
	}
	run := Run{RefTime: fixtureRun, Files: map[string]string{}}
	for _, p := range params {
		run.Files[p] = fakeRunURL(p)
	}
	return run, nil
}

func (f *fakeFetcher) Open(_ context.Context, url string) (io.ReadCloser, error) {
	if f.fail.Load() {
		return nil, errors.New("network down")
	}
	f.mu.Lock()
	if f.opened == nil {
		f.opened = map[string]int{}
	}
	f.opened[url]++
	f.mu.Unlock()

	path := "testdata/points.csv"
	if url != fakePointsURL {
		path = "testdata/run/" + strings.TrimPrefix(url, "fake://run/")
	}
	return os.Open(path)
}

func (f *fakeFetcher) count(url string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.opened[url]
}

// must returns a checker that fails the test when a setup call errs:
// must(t)(s.Forecast(ctx, "8001", 3)).
func must(t *testing.T) func(any, error) {
	return func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
}

// fakeClock is a settable clock.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// newTestService starts the clock at 2026-12-04 17:30 in Zurich, half an
// hour after the fixture run.
func newTestService() (*Service, *fakeFetcher, *fakeClock) {
	f := &fakeFetcher{}
	clock := &fakeClock{t: time.Date(2026, 12, 4, 16, 30, 0, 0, time.UTC)}
	return NewService(f, clock.Now), f, clock
}

func TestForecastResolvesAndSummarizes(t *testing.T) {
	s, _, _ := newTestService()

	res, err := s.Forecast(context.Background(), "8001", 3)
	if err != nil {
		t.Fatalf("Forecast: %v", err)
	}
	if res.Location == nil || res.Location.ID != 800100 {
		t.Fatalf("Location = %+v, want postal code 800100", res.Location)
	}
	if len(res.Days) != 3 || res.Days[0].Date != "2026-12-04" {
		t.Errorf("Days = %+v, want 3 days from 2026-12-04", res.Days)
	}
	if res.Days[0].MaxTempC == nil || res.Days[0].Symbol == "" {
		t.Errorf("first day = %+v, want a max temperature and a symbol", res.Days[0])
	}
	if res.Source != "MeteoSwiss" {
		t.Errorf("Source = %q, want MeteoSwiss", res.Source)
	}
	if res.ForecastRun != "2026-12-04T17:00:00+01:00" {
		t.Errorf("ForecastRun = %q, want 2026-12-04T17:00:00+01:00", res.ForecastRun)
	}
	if res.FetchedAt != "2026-12-04T17:30:00+01:00" {
		t.Errorf("FetchedAt = %q, want 2026-12-04T17:30:00+01:00", res.FetchedAt)
	}
}

func TestForecastAmbiguous(t *testing.T) {
	s, _, _ := newTestService()

	res, err := s.Forecast(context.Background(), "Lausanne", 3)
	if err != nil {
		t.Fatalf("Forecast: %v", err)
	}
	if res.Location != nil || len(res.Candidates) < 2 || len(res.Days) != 0 {
		t.Errorf("got location %v, %d candidates, %d days; want candidates only", res.Location, len(res.Candidates), len(res.Days))
	}
}

func TestForecastNoMatch(t *testing.T) {
	s, _, _ := newTestService()

	_, err := s.Forecast(context.Background(), "Atlantis", 3)
	if !errors.Is(err, ErrNoMatch) || !strings.Contains(err.Error(), "Atlantis") {
		t.Errorf("err = %v, want ErrNoMatch naming Atlantis", err)
	}
}

func TestForecastDaysOutOfRange(t *testing.T) {
	s, _, _ := newTestService()
	ctx := context.Background()

	for _, days := range []int{9, -1} {
		if _, err := s.Forecast(ctx, "8001", days); err == nil {
			t.Errorf("days = %d: want an error", days)
		}
	}
	res, err := s.Forecast(ctx, "8001", 0)
	if err != nil || len(res.Days) != DefaultDays {
		t.Errorf("days = 0: got %d days, err %v; want %d days", len(res.Days), err, DefaultDays)
	}
}

func TestFreezingLevelLoadsOnlyWhenAsked(t *testing.T) {
	s, f, _ := newTestService()
	ctx := context.Background()

	must(t)(s.Forecast(ctx, "8001", 3))
	must(t)(s.Search(ctx, "Zürich", 0))
	if n := f.count(fakeRunURL(FreezingLevelParam)); n != 0 {
		t.Fatalf("freezing level file opened %d times before being asked for", n)
	}

	res, err := s.FreezingLevel(ctx, "8001", 2)
	if err != nil {
		t.Fatalf("FreezingLevel: %v", err)
	}
	if len(res.Days) != 2 || len(res.Days[0].Samples) == 0 {
		t.Errorf("Days = %+v, want 2 days with samples", res.Days)
	}
	must(t)(s.FreezingLevel(ctx, "8001", 2))
	if n := f.count(fakeRunURL(FreezingLevelParam)); n != 1 {
		t.Errorf("freezing level file opened %d times, want 1", n)
	}
}

func TestDataReusedFor24h(t *testing.T) {
	s, f, clock := newTestService()
	ctx := context.Background()

	must(t)(s.Forecast(ctx, "8001", 3))
	clock.Advance(23 * time.Hour)
	must(t)(s.Forecast(ctx, "8001", 3))
	if f.count(fakePointsURL) != 1 || f.count(fakeRunURL("tre200px")) != 1 {
		t.Errorf("after 23 h: points opened %d, daily %d times; want 1 each", f.count(fakePointsURL), f.count(fakeRunURL("tre200px")))
	}

	clock.Advance(2 * time.Hour)
	must(t)(s.Forecast(ctx, "8001", 3))
	if f.count(fakePointsURL) != 2 || f.count(fakeRunURL("tre200px")) != 2 {
		t.Errorf("after 25 h: points opened %d, daily %d times; want 2 each", f.count(fakePointsURL), f.count(fakeRunURL("tre200px")))
	}
}

func TestRefreshRateLimited(t *testing.T) {
	s, f, clock := newTestService()
	ctx := context.Background()
	must(t)(s.Forecast(ctx, "8001", 3))
	must(t)(s.FreezingLevel(ctx, "8001", 1))

	clock.Advance(30 * time.Minute)
	res, err := s.Refresh(ctx)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if res.Refreshed || !strings.Contains(res.Message, "2026-12-04T18:30:00+01:00") {
		t.Errorf("after 30 min: Refreshed = %v, Message = %q; want no refresh, allowed again from 18:30", res.Refreshed, res.Message)
	}
	if f.count(fakeRunURL("tre200px")) != 1 {
		t.Errorf("after 30 min: daily file opened %d times, want 1", f.count(fakeRunURL("tre200px")))
	}

	clock.Advance(31 * time.Minute)
	res, err = s.Refresh(ctx)
	if err != nil || !res.Refreshed {
		t.Fatalf("after 61 min: Refreshed = %v, err %v; want a refresh", res.Refreshed, err)
	}
	if f.count(fakeRunURL("tre200px")) != 2 {
		t.Errorf("after 61 min: daily file opened %d times, want 2", f.count(fakeRunURL("tre200px")))
	}

	must(t)(s.FreezingLevel(ctx, "8001", 1))
	if n := f.count(fakeRunURL(FreezingLevelParam)); n != 2 {
		t.Errorf("freezing level file opened %d times after a refresh, want 2", n)
	}
}

func TestStaleWarning(t *testing.T) {
	s, f, clock := newTestService()
	ctx := context.Background()
	must(t)(s.Forecast(ctx, "8001", 3))

	f.fail.Store(true)
	clock.Advance(25 * time.Hour)
	res, err := s.Forecast(ctx, "8001", 3)
	if err != nil {
		t.Fatalf("Forecast: %v, want the old data instead", err)
	}
	if !res.Stale || !strings.Contains(res.Warning, "2026-12-04T17:00:00+01:00") {
		t.Errorf("Stale = %v, Warning = %q; want stale, naming forecast run 2026-12-04T17:00:00+01:00", res.Stale, res.Warning)
	}
}

func TestErrorWithoutData(t *testing.T) {
	s, f, _ := newTestService()
	f.fail.Store(true)

	if _, err := s.Forecast(context.Background(), "8001", 3); err == nil {
		t.Error("want an error when MeteoSwiss was never reached")
	}
}

func TestForecastCandidatesTruncated(t *testing.T) {
	s, _, _ := newTestService()
	s.candidateLimit = 2 // the fixture has 3 points named Lausanne

	res, err := s.Forecast(context.Background(), "Lausanne", 3)
	if err != nil {
		t.Fatalf("Forecast: %v", err)
	}
	if len(res.Candidates) != 2 || !res.CandidatesTruncated {
		t.Errorf("got %d candidates, truncated %v; want 2, truncated", len(res.Candidates), res.CandidatesTruncated)
	}
}

func TestForecastCandidatesComplete(t *testing.T) {
	s, _, _ := newTestService()

	res, _ := s.Forecast(context.Background(), "Lausanne", 3)
	if len(res.Candidates) != 3 || res.CandidatesTruncated {
		t.Errorf("got %d candidates, truncated %v; want all 3, not truncated", len(res.Candidates), res.CandidatesTruncated)
	}
}
