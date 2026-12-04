package meteoswiss

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	_ "time/tzdata" // Europe/Zurich must load on hosts without a time zone database
)

const (
	// DefaultDays is the number of days returned when none is asked for.
	DefaultDays = 3
	// MaxDays is the most days a forecast covers from today.
	MaxDays = 8

	// dataMaxAge is how long loaded data is reused before loading it again.
	dataMaxAge = 24 * time.Hour
	// defaultCandidateLimit is the most candidates returned when several
	// forecast points match a location.
	defaultCandidateLimit = 20

	// minRefreshInterval is the shortest time between two loads that a
	// refresh request may trigger: MeteoSwiss publishes a run every hour.
	minRefreshInterval = time.Hour
)

// source is the attribution every result carries (CC BY 4.0).
const source = "MeteoSwiss"

// ErrNoMatch is returned when no forecast point matches a location.
var ErrNoMatch = errors.New("no forecast point matches")

// Meta tells where a result comes from and how fresh it is.
type Meta struct {
	ForecastRun string `json:"forecast_run,omitempty"` // reference time of the forecast run, RFC 3339 local
	FetchedAt   string `json:"fetched_at"`             // when the data was downloaded, RFC 3339 local
	Stale       bool   `json:"stale,omitempty"`        // a refresh failed: older data is shown
	Warning     string `json:"warning,omitempty"`
	Source      string `json:"source"` // always "MeteoSwiss"
}

// SearchResult lists the forecast points matching a query.
type SearchResult struct {
	Points []Point `json:"points"`
	Meta
}

// ForecastResult is either the daily summaries of the one matching forecast
// point (Location), or the Candidates to choose from when several match.
type ForecastResult struct {
	Location            *Point         `json:"location,omitempty"`
	Candidates          []Point        `json:"candidates,omitempty"`
	CandidatesTruncated bool           `json:"candidates_truncated,omitempty"` // more points match than listed
	Days                []DailySummary `json:"days,omitempty"`
	Meta
}

// FreezingLevelResult is either the freezing level of the one matching
// forecast point (Location), or the Candidates when several match.
type FreezingLevelResult struct {
	Location            *Point             `json:"location,omitempty"`
	Candidates          []Point            `json:"candidates,omitempty"`
	CandidatesTruncated bool               `json:"candidates_truncated,omitempty"` // more points match than listed
	Days                []FreezingLevelDay `json:"days,omitempty"`
	Meta
}

// RefreshResult tells whether a refresh request loaded new data.
type RefreshResult struct {
	Refreshed bool   `json:"refreshed"`
	Message   string `json:"message"`
	Meta
}

// Service answers questions about forecast points from MeteoSwiss local
// forecasts. It loads data on demand and keeps it in memory for a day; it is
// safe for concurrent use.
type Service struct {
	fetcher Fetcher
	now     func() time.Time
	loc     *time.Location

	candidateLimit int

	points   cache[[]Point]
	daily    cache[DailyData]
	freezing cache[Series] // loaded only when asked for: the file is ~33 MB
}

// NewService returns a Service reading from f; now is the clock (time.Now in
// production).
func NewService(f Fetcher, now func() time.Time) *Service {
	loc, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		panic(err) // embedded by time/tzdata: cannot happen
	}
	return &Service{fetcher: f, now: now, loc: loc, candidateLimit: defaultCandidateLimit}
}

// Search returns the forecast points matching query (see Search).
func (s *Service) Search(ctx context.Context, query string, limit int) (SearchResult, error) {
	pts, err := s.points.get(ctx, s.now(), dataMaxAge, s.loadPoints)
	if err != nil {
		return SearchResult{}, err
	}
	return SearchResult{Points: Search(pts.Value, query, limit), Meta: s.meta(pts.info())}, nil
}

// Forecast returns daily summaries for location, a place name or postal code,
// for days days from today (DefaultDays when 0).
func (s *Service) Forecast(ctx context.Context, location string, days int) (ForecastResult, error) {
	days, err := checkDays(days)
	if err != nil {
		return ForecastResult{}, err
	}
	match, candidates, truncated, pts, err := s.resolve(ctx, location)
	if err != nil || match == nil {
		return ForecastResult{Candidates: candidates, CandidatesTruncated: truncated, Meta: s.meta(pts)}, err
	}

	daily, err := s.daily.get(ctx, s.now(), dataMaxAge, s.loadDaily)
	if err != nil {
		return ForecastResult{}, err
	}
	today := s.now().In(s.loc).Format(dateLayout)
	return ForecastResult{
		Location: match,
		Days:     BuildDailySummaries(daily.Value, match.Key(), today, days),
		Meta:     s.meta(daily.info(), pts),
	}, nil
}

// FreezingLevel returns the freezing level for location over days days from
// today (DefaultDays when 0).
func (s *Service) FreezingLevel(ctx context.Context, location string, days int) (FreezingLevelResult, error) {
	days, err := checkDays(days)
	if err != nil {
		return FreezingLevelResult{}, err
	}
	match, candidates, truncated, pts, err := s.resolve(ctx, location)
	if err != nil || match == nil {
		return FreezingLevelResult{Candidates: candidates, CandidatesTruncated: truncated, Meta: s.meta(pts)}, err
	}

	fl, err := s.freezing.get(ctx, s.now(), dataMaxAge, s.loadFreezing)
	if err != nil {
		return FreezingLevelResult{}, err
	}
	return FreezingLevelResult{
		Location: match,
		Days:     BuildFreezingLevel(fl.Value[match.Key()], s.now(), s.loc, days),
		Meta:     s.meta(fl.info(), pts),
	}, nil
}

// Refresh loads the latest forecast run now, unless data was loaded less
// than an hour ago. The freezing level reloads on its next request.
func (s *Service) Refresh(ctx context.Context) (RefreshResult, error) {
	now := s.now()
	if last, ok := s.daily.fetchedAt(); ok && now.Sub(last) < minRefreshInterval {
		daily, err := s.daily.get(ctx, now, dataMaxAge, s.loadDaily)
		if err != nil {
			return RefreshResult{}, err
		}
		next := last.Add(minRefreshInterval).In(s.loc).Format(time.RFC3339)
		return RefreshResult{
			Message: fmt.Sprintf("Data was loaded less than an hour ago; a refresh is allowed again from %s.", next),
			Meta:    s.meta(daily.info()),
		}, nil
	}

	pts, err := s.points.reload(ctx, now, s.loadPoints)
	if err != nil {
		return RefreshResult{}, err
	}
	daily, err := s.daily.reload(ctx, now, s.loadDaily)
	if err != nil {
		return RefreshResult{}, err
	}
	s.freezing.invalidate()

	meta := s.meta(daily.info(), pts.info())
	if meta.Stale {
		return RefreshResult{Message: "Could not refresh MeteoSwiss data.", Meta: meta}, nil
	}
	return RefreshResult{
		Refreshed: true,
		Message:   "Loaded forecast run " + meta.ForecastRun + ".",
		Meta:      meta,
	}, nil
}

// resolve finds the forecast point for location. It returns the match, or the
// candidates when several points match (truncated when there are more than
// candidateLimit), with the points' snapshot info.
func (s *Service) resolve(ctx context.Context, location string) (match *Point, candidates []Point, truncated bool, info snapshotInfo, err error) {
	pts, err := s.points.get(ctx, s.now(), dataMaxAge, s.loadPoints)
	if err != nil {
		return nil, nil, false, snapshotInfo{}, err
	}
	// Ask for one more than the limit to know whether the list is complete.
	match, candidates = Resolve(pts.Value, location, s.candidateLimit+1)
	if match == nil && len(candidates) == 0 {
		return nil, nil, false, pts.info(), fmt.Errorf("%w %q", ErrNoMatch, location)
	}
	if len(candidates) > s.candidateLimit {
		candidates, truncated = candidates[:s.candidateLimit], true
	}
	return match, candidates, truncated, pts.info(), nil
}

func checkDays(days int) (int, error) {
	switch {
	case days == 0:
		return DefaultDays, nil
	case days < 1 || days > MaxDays:
		return 0, fmt.Errorf("days must be between 1 and %d, got %d", MaxDays, days)
	default:
		return days, nil
	}
}

func (s *Service) loadPoints(ctx context.Context) ([]Point, time.Time, error) {
	body, err := s.fetcher.Open(ctx, s.fetcher.PointsURL())
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("download forecast points: %w", err)
	}
	defer body.Close()
	start := time.Now()
	points, err := ParsePoints(body)
	if err == nil {
		slog.InfoContext(ctx, "loaded forecast points", "points", len(points), "took", time.Since(start))
	}
	return points, time.Time{}, err
}

func (s *Service) loadDaily(ctx context.Context) (DailyData, time.Time, error) {
	run, err := s.fetcher.LatestRun(ctx, DailyParams)
	if err != nil {
		return nil, time.Time{}, err
	}
	start := time.Now()
	data := DailyData{}
	for _, param := range DailyParams {
		series, err := s.loadSeries(ctx, run, param)
		if err != nil {
			return nil, time.Time{}, err
		}
		data[param] = series
	}
	slog.InfoContext(ctx, "loaded daily forecast", "run", run.RefTime, "took", time.Since(start))
	return data, run.RefTime, nil
}

func (s *Service) loadFreezing(ctx context.Context) (Series, time.Time, error) {
	run, err := s.fetcher.LatestRun(ctx, []string{FreezingLevelParam})
	if err != nil {
		return nil, time.Time{}, err
	}
	start := time.Now()
	series, err := s.loadSeries(ctx, run, FreezingLevelParam)
	if err == nil {
		slog.InfoContext(ctx, "loaded freezing level", "run", run.RefTime, "took", time.Since(start))
	}
	return series, run.RefTime, err
}

func (s *Service) loadSeries(ctx context.Context, run Run, param string) (Series, error) {
	body, err := s.fetcher.Open(ctx, run.Files[param])
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", param, err)
	}
	defer body.Close()

	got, series, err := ParseSeries(body)
	if err != nil {
		return nil, err
	}
	if got != param {
		return nil, fmt.Errorf("file for %s holds %s", param, got)
	}
	return series, nil
}

// snapshotInfo is the freshness of a snapshot, whatever its value type.
type snapshotInfo struct {
	Run, FetchedAt time.Time
	Stale          bool
	Err            error
}

func (sn snapshot[T]) info() snapshotInfo {
	return snapshotInfo{Run: sn.Run, FetchedAt: sn.FetchedAt, Stale: sn.Stale, Err: sn.Err}
}

// meta describes main, the data a result is built from; others are the data
// it also relies on (such as the points), which can only add a warning.
func (s *Service) meta(main snapshotInfo, others ...snapshotInfo) Meta {
	m := Meta{Source: source}
	if !main.FetchedAt.IsZero() {
		m.FetchedAt = s.format(main.FetchedAt)
	}
	if !main.Run.IsZero() {
		m.ForecastRun = s.format(main.Run)
	}
	for _, sn := range append([]snapshotInfo{main}, others...) {
		if !sn.Stale {
			continue
		}
		m.Stale = true
		if sn.Run.IsZero() {
			m.Warning = fmt.Sprintf("Could not refresh MeteoSwiss data (%v); showing data downloaded at %s.", sn.Err, s.format(sn.FetchedAt))
		} else {
			m.Warning = fmt.Sprintf("Could not refresh MeteoSwiss data (%v); showing forecast run %s.", sn.Err, s.format(sn.Run))
		}
		break
	}
	return m
}

func (s *Service) format(t time.Time) string {
	return t.In(s.loc).Format(time.RFC3339)
}
