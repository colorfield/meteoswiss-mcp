# MeteoSwiss MCP Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use subagent-driven-development (recommended) or executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A stdio MCP server in Go with four tools (`search_locations`, `get_forecast`, `get_freezing_level`, `refresh_forecast_data`) backed by MeteoSwiss local forecasts.

**Architecture:** `internal/meteoswiss` downloads and parses MeteoSwiss open data, caches it in memory and answers domain questions through a `Service`; it has no MCP dependency. `internal/server` maps the `Service` to MCP tools and formats text. `cmd/meteoswiss-mcp` wires both to the stdio transport.

**Tech Stack:** Go 1.25+, `github.com/modelcontextprotocol/go-sdk` v1.9.0, `golang.org/x/text` (ISO-8859-1, accent folding), `golang.org/x/sync/singleflight`, golangci-lint, GitHub Actions.

**Spec:** `docs/superpowers/specs/2026-12-04-meteoswiss-mcp-design.md` (vocabulary: `GLOSSARY.md`, decision: `docs/adr/0001-freezing-level-before-snowfall-limit.md`).

## Global Constraints

- Module path `github.com/colorfield/meteoswiss-mcp`; `go.mod` declares `go 1.25`.
- Everything in the repo is in English: code, comments, docs, tool texts, commit messages.
- Use the glossary terms in names and texts: forecast point, point type, forecast run, daily summary, freezing level. Never call the freezing level a snow line or snowfall limit.
- Never write to stdout except through the MCP transport; logs go through `log/slog` to stderr.
- All user-facing times and dates in `Europe/Zurich`, RFC 3339 with offset; dates `YYYY-MM-DD`.
- Every tool result carries `source: "MeteoSwiss"`.
- HTTP User-Agent: `meteoswiss-mcp/<version> (+https://github.com/colorfield/meteoswiss-mcp)`; no personal data in requests.
- Unit tests never hit the network. Run `go test -race ./...` before every commit.
- Before any git command, load the `git-policies` skill and follow it.

## Review Focus

1. A value cell that is empty or not a number for some point: that field is absent from the result (`nil`/omitted), never `0`. Test in Task 3 and Task 6.
2. Queries like `"  zurich "`, `"GENÈVE"`, `"Geneve"`: match the accented names. Test in Task 2.
3. Just after midnight UTC, the newest STAC item has no assets, or the newest run is half uploaded: use the newest *complete* run. Test in Task 4.
4. Daylight-saving days (2027-03-28 is 23 h long in Europe/Zurich): freezing-level samples stay on local 00, 03, … 21 and on the right date. Test in Task 7.
5. Two tool calls at once on a cold cache: one download, both answered; one caller cancelling does not fail the other. Test in Task 8.

---

### Task 1: Module and forecast points

**Files:**
- Create: `go.mod`, `.gitignore` (`/meteoswiss-mcp`, `/dist/`), `LICENSE` (MIT, `Copyright (c) 2026 colorfield`)
- Create: `internal/meteoswiss/points.go`
- Create: `internal/meteoswiss/testdata/points.csv`
- Test: `internal/meteoswiss/points_test.go`

**Interfaces:**
- Produces:
  ```go
  type PointType int // MarshalText: "station" | "postal_code" | "mountain_point"
  const (Station PointType = 1; PostalCode PointType = 2; MountainPoint PointType = 3)
  type PointKey struct { Type PointType; ID int }
  type Point struct {
      ID          int       `json:"id"`
      Type        PointType `json:"type"`
      Name        string    `json:"name"`
      PostalCode  string    `json:"postal_code,omitempty"`
      StationAbbr string    `json:"station_abbr,omitempty"`
      AltitudeM   float64   `json:"altitude_m"`
      Lat         float64   `json:"lat"`
      Lon         float64   `json:"lon"`
  }
  func (p Point) Key() PointKey
  func ParsePoints(r io.Reader) ([]Point, error) // input is ISO-8859-1
  ```

- [ ] **Step 1: Init module and fixture**

`go mod init github.com/colorfield/meteoswiss-mcp`, set `go 1.25`. Build the fixture from the live file, keeping it ISO-8859-1, plus a duplicated station row:
```bash
curl -s https://data.geo.admin.ch/ch.meteoschweiz.ogd-local-forecasting/ogd-local-forecasting_meta_point.csv -o /tmp/points.csv
{ head -1 /tmp/points.csv; grep -aE '^(59|71|270|3958|123);1;' /tmp/points.csv; grep -aE ';2;;(8001|8002|1000|1003|1204|3000);' /tmp/points.csv; grep -a ';3;' /tmp/points.csv | head -3; } > internal/meteoswiss/testdata/points.csv
```
Check the fixture contains `Zürich`, `Genève` (postal code 1204) and a duplicated row for point 123.

- [ ] **Step 2: Write the failing tests**

`TestParsePoints`: parses the fixture; point `{PostalCode, 800100}` has `Name == "Zürich"`, `PostalCode == "8001"`, `AltitudeM == 409`, `Lat == 47.372289`; point `{Station, 71}` has `StationAbbr == "SMA"`, `Name == "Zürich / Fluntern"`; no two points share a `Key()`.
`TestPointTypeMarshalText`: `json.Marshal(MountainPoint)` is `"mountain_point"`.

- [ ] **Step 3: Run `go test ./internal/meteoswiss/ -run 'TestParsePoints|TestPointType'`** — expected FAIL (undefined).

- [ ] **Step 4: Implement `points.go`**

Decode with `charmap.ISO8859_1.NewDecoder().Reader(r)`, `encoding/csv` with `Comma = ';'`, columns by header name (not index). Drop duplicate keys, keeping the first.

- [ ] **Step 5: Run the tests** — expected PASS.

- [ ] **Step 6: Commit** — `feat: parse MeteoSwiss forecast points`

---

### Task 2: Search and resolve forecast points

**Files:**
- Create: `internal/meteoswiss/search.go`
- Test: `internal/meteoswiss/search_test.go`

**Interfaces:**
- Consumes: `Point`, `ParsePoints` (Task 1).
- Produces:
  ```go
  func Search(points []Point, query string, limit int) []Point
  func Resolve(points []Point, query string, limit int) (match *Point, candidates []Point)
  ```

- [ ] **Step 1: Write the failing tests** (table-driven, on the Task 1 fixture)

| Test case | Query | Expected |
|---|---|---|
| postal code | `"8001"` | exactly point 800100 |
| postal code with several points | `"1000"` | all `PostalCode == "1000"` points, ordered by id |
| accent and case folding | `"  zurich "` | first result 800100 (postal codes before stations) |
| accented input | `"GENÈVE"` and `"Geneve"` | same non-empty result |
| exact name wins over substring | `"Lausanne"` | only points named exactly `Lausanne` (no `Lausanne 25`) |
| substring | `"Fluntern"` | point `{Station, 71}` |
| limit | `"z"` with limit 2 | 2 results |
| no match | `"Atlantis"` | empty |

`TestResolve`: `"8001"` → `match` 800100, no candidates; `"Lausanne"` → `match == nil`, `len(candidates) > 1`; `"Atlantis"` → both empty.

- [ ] **Step 2: Run `go test ./internal/meteoswiss/ -run 'TestSearch|TestResolve'`** — expected FAIL.

- [ ] **Step 3: Implement `search.go`**

Normalize with `transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)`, then `strings.ToLower`, `strings.TrimSpace`. Rules and order exactly as in the spec "Matching" bullet. `limit <= 0` means 10. `Resolve` returns `match` when `Search` returns exactly one point.

- [ ] **Step 4: Run the tests** — expected PASS.

- [ ] **Step 5: Commit** — `feat: search forecast points by name or postal code`

---

### Task 3: Value files

**Files:**
- Create: `internal/meteoswiss/series.go`
- Create: `internal/meteoswiss/testdata/tre200px.csv` (hand-written, 3 points × 3 days, one empty value cell)
- Test: `internal/meteoswiss/series_test.go`

**Interfaces:**
- Consumes: `PointKey` (Task 1).
- Produces:
  ```go
  type Value struct { Time time.Time; V float64 } // Time in UTC
  type Series map[PointKey][]Value                 // values sorted by Time
  func ParseSeries(r io.Reader) (param string, s Series, err error)
  ```

- [ ] **Step 1: Write the failing tests**

`TestParseSeries`: `param == "tre200px"`; point `{Station, 71}` has 3 values, first `Time == time.Date(2026,12,4,0,0,0,0,time.UTC)`; the empty cell's row is absent (that point has 2 values); a non-numeric cell (`-`) is also skipped.
`TestParseSeriesBadHeader`: a file whose 3rd column is not `Date` returns an error.

- [ ] **Step 2: Run `go test ./internal/meteoswiss/ -run TestParseSeries`** — expected FAIL.

- [ ] **Step 3: Implement `series.go`** — ISO-8859-1 decode, `;` CSV, `time.ParseInLocation("200601021504", …, time.UTC)`; header must be `point_id;point_type_id;Date;<param>`. Read row by row (hourly files are 33 MB).

- [ ] **Step 4: Run the tests** — expected PASS.

- [ ] **Step 5: Commit** — `feat: parse MeteoSwiss value files`

---

### Task 4: STAC client and latest complete forecast run

**Files:**
- Create: `internal/meteoswiss/client.go`
- Create: `internal/meteoswiss/testdata/stac/items.json`, `testdata/stac/assets-20261204.json`, `testdata/stac/assets-20261205.json` (trimmed copies of live responses)
- Test: `internal/meteoswiss/client_test.go`

**Interfaces:**
- Produces:
  ```go
  const DefaultBaseURL = "https://data.geo.admin.ch"
  type Client struct { BaseURL string; HTTP *http.Client; UserAgent string }
  func NewClient(version string) *Client // HTTP timeout 2 min, UserAgent per Global Constraints
  type Run struct { RefTime time.Time; Files map[string]string } // param -> href
  func (c *Client) LatestRun(ctx context.Context, params []string) (Run, error)
  func (c *Client) Open(ctx context.Context, url string) (io.ReadCloser, error) // non-2xx -> error with status
  func (c *Client) PointsURL() string
  // Fetcher is what Service needs; *Client implements it.
  type Fetcher interface {
      LatestRun(ctx context.Context, params []string) (Run, error)
      Open(ctx context.Context, url string) (io.ReadCloser, error)
      PointsURL() string
  }
  ```

- [ ] **Step 1: Build the fixtures**

From `https://data.geo.admin.ch/api/stac/v1/collections/ch.meteoschweiz.ogd-local-forecasting/items?limit=100` keep items `20261204-ch` and `20261205-ch` (the latter has no assets). In `assets-20261204.json` keep, for params `tre200px` and `jp2000d0`, runs `202612041400` (both params) and `202612041500` (`tre200px` only). Rewrite `href` hosts to a `{{BASE}}` placeholder the test replaces with the `httptest` URL.

- [ ] **Step 2: Write the failing tests** (`httptest.Server` serving the fixtures)

`TestLatestRunPicksNewestCompleteRun`: `LatestRun(ctx, []string{"tre200px","jp2000d0"})` returns `RefTime == 2026-12-04T14:00Z` and both `Files` hrefs (skips the empty item and the half-uploaded 15:00 run).
`TestLatestRunNoCompleteRun`: params `{"zzz"}` → error.
`TestOpenSendsUserAgent`: server records `User-Agent` starting with `meteoswiss-mcp/`.
`TestOpenNon2xx`: 403 → error mentioning `403`.

- [ ] **Step 3: Run `go test ./internal/meteoswiss/ -run 'TestLatestRun|TestOpen'`** — expected FAIL.

- [ ] **Step 4: Implement `client.go`**

Collection `ch.meteoschweiz.ogd-local-forecasting`. List items, sort ids descending; for each item fetch `/items/{id}/assets`, parse asset ids `vnut12.lssw.{YYYYMMDDHHMM}.{param}.csv`, pick the newest reftime that has every param; return at the first item that has one.

- [ ] **Step 5: Run the tests** — expected PASS.

- [ ] **Step 6: Commit** — `feat: find the latest complete MeteoSwiss forecast run`

---

### Task 5: Pictogram descriptions

**Files:**
- Create: `internal/meteoswiss/symbols.go`, `internal/meteoswiss/symbols.json`
- Test: `internal/meteoswiss/symbols_test.go`

**Interfaces:**
- Produces: `func SymbolDescription(code int) string`

- [ ] **Step 1: Write `symbols.json`**

Download `https://raw.githubusercontent.com/MeteoSwiss/opendata-localforecast-demos/main/notebooks/icons/symbols.json`. Compare `description_en` with `description_de` for all 84 codes; fix English that contradicts German (at least 103, 113, 133) or has typos ("cloudly", "intermittant"). Write a flat object `{"1": "sunny", …}`. The `symbols.go` doc comment names the source repo, its BSD-3-Clause licence, that English was corrected against German, and that MeteoSwiss graphics are not used.

- [ ] **Step 2: Write the failing tests**

`TestSymbolDescriptionCoversAllCodes`: every code 1–42 and 101–142 returns a non-empty text not starting with `unknown`.
`TestSymbolDescriptionCorrected`: code 133 contains `rain` and not `snow`; no description contains `cloudly`.
`TestSymbolDescriptionUnknown`: `SymbolDescription(999) == "unknown (code 999)"`.

- [ ] **Step 3: Run `go test ./internal/meteoswiss/ -run TestSymbol`** — expected FAIL.

- [ ] **Step 4: Implement `symbols.go`** with `//go:embed symbols.json`, decoded once (`sync.OnceValue`).

- [ ] **Step 5: Run the tests** — expected PASS.

- [ ] **Step 6: Commit** — `feat: describe MeteoSwiss pictogram codes`

---

### Task 6: Daily summaries

**Files:**
- Create: `internal/meteoswiss/daily.go`
- Test: `internal/meteoswiss/daily_test.go`

**Interfaces:**
- Consumes: `Series`, `PointKey` (Tasks 1, 3), `SymbolDescription` (Task 5).
- Produces:
  ```go
  var DailyParams = []string{"tre200pn", "tre200px", "rka150p0", "rreq10p0", "rreq90p0", "jp2000d0"}
  type DailyData map[string]Series // param -> series
  type DailySummary struct {
      Date                string   `json:"date"`
      MinTempC            *float64 `json:"min_temp_c,omitempty"`
      MaxTempC            *float64 `json:"max_temp_c,omitempty"`
      PrecipitationMM     *float64 `json:"precipitation_mm,omitempty"`
      PrecipitationLowMM  *float64 `json:"precipitation_low_mm,omitempty"`  // 10 % quantile
      PrecipitationHighMM *float64 `json:"precipitation_high_mm,omitempty"` // 90 % quantile
      SymbolCode          *int     `json:"symbol_code,omitempty"`
      Symbol              string   `json:"symbol,omitempty"`
  }
  func BuildDailySummaries(d DailyData, key PointKey, today string, days int) []DailySummary
  ```

- [ ] **Step 1: Write the failing tests** (build `DailyData` in code)

`TestBuildDailySummaries`: values for 2026-12-03 … 2026-12-07, `today = "2026-12-04"`, `days = 3` → dates `2026-12-04`, `-05`, `-06`; fields map to the right params; `SymbolCode` 35 gives `Symbol == SymbolDescription(35)`.
`TestBuildDailySummariesMissingValue`: no `tre200pn` value for one day → `MinTempC == nil`, other fields set.
`TestBuildDailySummariesFewerDaysAvailable`: `days = 8` with 5 days of data → only the available days from `today`.

- [ ] **Step 2: Run `go test ./internal/meteoswiss/ -run TestBuildDaily`** — expected FAIL.

- [ ] **Step 3: Implement `daily.go`** — a daily value's date is its UTC timestamp formatted `2006-01-02` (MeteoSwiss labels the local day at 00:00).

- [ ] **Step 4: Run the tests** — expected PASS.

- [ ] **Step 5: Commit** — `feat: build daily summaries`

---

### Task 7: Freezing level

**Files:**
- Create: `internal/meteoswiss/freezing.go`
- Test: `internal/meteoswiss/freezing_test.go`

**Interfaces:**
- Consumes: `Value` (Task 3).
- Produces:
  ```go
  const FreezingLevelParam = "zprfr0hs"
  type FreezingLevelSample struct { Time string `json:"time"`; AltitudeM float64 `json:"altitude_m"` }
  type FreezingLevelDay struct {
      Date    string                `json:"date"`
      MinM    float64               `json:"min_m"`
      MaxM    float64               `json:"max_m"`
      Samples []FreezingLevelSample `json:"samples"`
  }
  func BuildFreezingLevel(values []Value, now time.Time, loc *time.Location, days int) []FreezingLevelDay
  ```

- [ ] **Step 1: Write the failing tests** (`loc` = `Europe/Zurich`, hourly values generated in code)

`TestBuildFreezingLevel`: `now = 2026-12-04T10:20+01:00`, `days = 2` → 2 days; day 1 samples at local `12:00`, `15:00`, `18:00`, `21:00` (from now, local hour divisible by 3), `Time` formatted RFC 3339 with `+01:00`; `MinM`/`MaxM` over all hourly values of that local day, including hours before now.
`TestBuildFreezingLevelDST`: `now = 2027-03-28T00:00+01:00`, `days = 1` → samples at local 00, 03, …, 21 (8 samples), all dated `2027-03-28`, the 03:00 sample has offset `+02:00`.
`TestBuildFreezingLevelNoData`: empty values → empty slice.

- [ ] **Step 2: Run `go test ./internal/meteoswiss/ -run TestBuildFreezing`** — expected FAIL.

- [ ] **Step 3: Implement `freezing.go`** — group by `v.Time.In(loc)` date; days from `now.In(loc)` date; samples where `t >= now.Truncate(time.Hour)` and local hour % 3 == 0. Days without values are omitted.

- [ ] **Step 4: Run the tests** — expected PASS.

- [ ] **Step 5: Commit** — `feat: build freezing level per day`

---

### Task 8: Cache with shared loads and stale fallback

**Files:**
- Create: `internal/meteoswiss/cache.go`
- Test: `internal/meteoswiss/cache_test.go`

**Interfaces:**
- Produces (unexported, used by Task 9):
  ```go
  type snapshot[T any] struct { Value T; Run, FetchedAt time.Time; Stale bool; Err error } // Err: why a stale value was served
  type loader[T any] func(ctx context.Context) (value T, run time.Time, err error)
  type cache[T any] struct { /* mu, has, snap, group singleflight.Group */ }
  func (c *cache[T]) get(ctx context.Context, now time.Time, maxAge time.Duration, load loader[T]) (snapshot[T], error)
  func (c *cache[T]) reload(ctx context.Context, now time.Time, load loader[T]) (snapshot[T], error) // ignores maxAge
  func (c *cache[T]) invalidate() // next get reloads, the old value stays available as stale fallback
  func (c *cache[T]) fetchedAt() (time.Time, bool)
  ```

- [ ] **Step 1: Write the failing tests**

`TestCacheReusesFreshValue`: two `get` within `maxAge` → loader called once.
`TestCacheReloadsAfterMaxAge`: `now` advanced by 24 h + 1 s → loader called twice.
`TestCacheConcurrentLoadsShareOne`: 10 goroutines call `get` on a cold cache with a loader that blocks on a channel → loader called once, all 10 get the value.
`TestCacheCallerCancelDoesNotFailOthers`: caller A's ctx is cancelled while the load runs; caller B still gets the value.
`TestCacheStaleOnError`: first load OK, then after expiry the loader fails → `snap.Stale == true`, `snap.Err != nil`, old value returned, no error.
`TestCacheErrorWithoutValue`: cold cache, loader fails → error.

- [ ] **Step 2: Run `go test -race ./internal/meteoswiss/ -run TestCache`** — expected FAIL.

- [ ] **Step 3: Implement `cache.go`** — load inside `group.Do`, on `context.WithoutCancel(ctx)` with a 3 min timeout; callers wait with `group.DoChan` + `select` on their own `ctx.Done()`.

- [ ] **Step 4: Run `go test -race ./internal/meteoswiss/ -run TestCache`** — expected PASS.

- [ ] **Step 5: Commit** — `feat: cache MeteoSwiss data with shared loads`

---

### Task 9: Service

**Files:**
- Create: `internal/meteoswiss/service.go`
- Create: `internal/meteoswiss/testdata/run/{tre200pn,tre200px,rka150p0,rreq10p0,rreq90p0,jp2000d0,zprfr0hs}.csv`: header plus the rows of the Task 1 fixture points, filtered from one live run (`grep -aE '^(800100;2|71;1|…);'`); keep ISO-8859-1
- Test: `internal/meteoswiss/service_test.go` (fake `Fetcher`: `LatestRun` returns a fixed `Run` pointing at these files, `Open` serves them, counts calls per URL, and can be switched to fail)

**Interfaces:**
- Consumes: everything above.
- Produces:
  ```go
  type Meta struct {
      ForecastRun string `json:"forecast_run,omitempty"`
      FetchedAt   string `json:"fetched_at"`
      Stale       bool   `json:"stale,omitempty"`
      Warning     string `json:"warning,omitempty"`
      Source      string `json:"source"` // always "MeteoSwiss"
  }
  type SearchResult struct { Points []Point `json:"points"`; Meta }
  type ForecastResult struct {
      Location   *Point         `json:"location,omitempty"`
      Candidates []Point        `json:"candidates,omitempty"`
      Days       []DailySummary `json:"days,omitempty"`
      Meta
  }
  type FreezingLevelResult struct {
      Location   *Point             `json:"location,omitempty"`
      Candidates []Point            `json:"candidates,omitempty"`
      Days       []FreezingLevelDay `json:"days,omitempty"`
      Meta
  }
  type RefreshResult struct { Refreshed bool `json:"refreshed"`; Message string `json:"message"`; Meta }
  var ErrNoMatch = errors.New("no forecast point matches")
  func NewService(f Fetcher, now func() time.Time) *Service // loads Europe/Zurich
  func (s *Service) Search(ctx context.Context, query string, limit int) (SearchResult, error)
  func (s *Service) Forecast(ctx context.Context, location string, days int) (ForecastResult, error)
  func (s *Service) FreezingLevel(ctx context.Context, location string, days int) (FreezingLevelResult, error)
  func (s *Service) Refresh(ctx context.Context) (RefreshResult, error)
  ```

- [ ] **Step 1: Write the failing tests**

`TestForecastResolvesAndSummarizes`: `Forecast(ctx, "8001", 3)` → `Location.ID == 800100`, 3 days, `Source == "MeteoSwiss"`, `ForecastRun`/`FetchedAt` RFC 3339 in Europe/Zurich.
`TestForecastAmbiguous`: `"Lausanne"` → `Location == nil`, candidates, no days, no error.
`TestForecastNoMatch`: `"Atlantis"` → `errors.Is(err, ErrNoMatch)`.
`TestForecastDaysOutOfRange`: `days = 9` and `days = -1` → error; `days = 0` → 3 days.
`TestFreezingLevelLoadsOnlyWhenAsked`: `Forecast` then `Search` never open the `zprfr0hs` URL; `FreezingLevel` opens it once, a second call does not.
`TestDataReusedFor24h`: two `Forecast` calls 23 h apart → points and daily files opened once; 25 h apart → twice.
`TestRefreshRateLimited`: `Refresh` 30 min after the first load → `Refreshed == false`, `Message` names the time a refresh is allowed again; 61 min after → `Refreshed == true`, daily files reopened, and the next `FreezingLevel` reopens `zprfr0hs`.
`TestStaleWarning`: after a successful load, the fetcher fails and 25 h pass → `Stale == true`, `Warning` contains the forecast run time.

- [ ] **Step 2: Run `go test -race ./internal/meteoswiss/ -run 'TestForecast|TestFreezingLevel|TestDataReused|TestRefresh|TestStale'`** — expected FAIL.

- [ ] **Step 3: Implement `service.go`**

Three caches: points (`cache[[]Point]`, no run), daily (`cache[DailyData]`, `LatestRun(DailyParams)`), freezing (`cache[Series]`, `LatestRun([]string{FreezingLevelParam})`); `maxAge = 24 * time.Hour`. `Forecast` loads points and daily; `Refresh` reloads points and daily when the last daily load is ≥ 1 h old, and invalidates freezing. Stale warning: `"Could not refresh MeteoSwiss data (<err>); showing forecast run <run>."`

- [ ] **Step 4: Run the tests with `-race`** — expected PASS.

- [ ] **Step 5: Commit** — `feat: answer forecast and freezing level questions`

---

### Task 10: MCP tools

**Files:**
- Create: `internal/server/server.go`, `internal/server/text.go`
- Test: `internal/server/server_test.go`

**Interfaces:**
- Consumes: result types and `ErrNoMatch` from Task 9.
- Produces:
  ```go
  type Forecasts interface { // implemented by *meteoswiss.Service
      Search(ctx context.Context, query string, limit int) (meteoswiss.SearchResult, error)
      Forecast(ctx context.Context, location string, days int) (meteoswiss.ForecastResult, error)
      FreezingLevel(ctx context.Context, location string, days int) (meteoswiss.FreezingLevelResult, error)
      Refresh(ctx context.Context) (meteoswiss.RefreshResult, error)
  }
  type SearchInput struct {
      Query string `json:"query" jsonschema:"Place name or 4-digit Swiss postal code, e.g. Zürich or 8001"`
      Limit int    `json:"limit,omitempty" jsonschema:"Maximum number of results, 1 to 20, default 10"`
  }
  type LocationInput struct {
      Location string `json:"location" jsonschema:"Place name or 4-digit Swiss postal code; use search_locations first when unsure"`
      Days     int    `json:"days,omitempty" jsonschema:"Number of days starting today, 1 to 8, default 3"`
  }
  type RefreshInput struct{}
  func New(f Forecasts, version string) *mcp.Server // Implementation{Name: "meteoswiss", Version: version}
  ```

- [ ] **Step 1: Write the failing tests**

Connect a client with `mcp.NewInMemoryTransports()` to `New(fake, "test")`.
`TestListTools`: exactly `search_locations`, `get_forecast`, `get_freezing_level`, `refresh_forecast_data`; each has an output schema.
`TestGetForecast`: structured content has `location.id`, `days`, `source == "MeteoSwiss"`; the text content contains the place name, each date, `°C`, `forecast run` and `Source: MeteoSwiss`.
`TestGetForecastCandidates`: text starts with `Several forecast points match "Lausanne"` and lists each candidate as `name (type, postal code)`.
`TestGetForecastNoMatch`: `IsError == true`, text mentions `Atlantis`.
`TestGetFreezingLevelText`: text says `freezing level`, never `snow`.
`TestStaleWarningInText`: a stale result's text starts with `Warning:`.

- [ ] **Step 2: Run `go test ./internal/server/`** — expected FAIL.

- [ ] **Step 3: Implement `server.go` and `text.go`**

Register with `mcp.AddTool`; handlers return `&mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: …}}}` plus the typed result. Tool descriptions, in English: what the tool returns, that data comes from MeteoSwiss local forecasts, and for `get_freezing_level` that it is the 0 °C altitude, not the snowfall limit. `limit` outside 1–20 → tool error.

- [ ] **Step 4: Run `go test -race ./internal/server/`** — expected PASS.

- [ ] **Step 5: Commit** — `feat: expose MeteoSwiss tools over MCP`

---

### Task 11: Entry point, live test, tooling and docs

**Files:**
- Create: `cmd/meteoswiss-mcp/main.go`
- Create: `internal/meteoswiss/integration_test.go` (`//go:build integration`)
- Create: `.golangci.yml`, `.github/workflows/ci.yml`, `README.md`

**Interfaces:**
- Consumes: `meteoswiss.NewClient`, `meteoswiss.NewService`, `server.New`.

- [ ] **Step 1: Write the live test**

`TestLiveForecast`: real `NewService(NewClient("test"), time.Now)`; `Forecast(ctx, "8001", 3)` → `Location.Name == "Zürich"`, 3 days, `MaxTempC != nil`. `TestLiveFreezingLevel`: `FreezingLevel(ctx, "8001", 1)` → at least one sample.

- [ ] **Step 2: Implement `main.go`**

`var version = "dev"` (set by `-ldflags "-X main.version=…"`); flag `-log-level` (`debug|info|warn|error`, default `info`); `slog.New(slog.NewTextHandler(os.Stderr, …))`; `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`; `server.New(service, version).Run(ctx, &mcp.StdioTransport{})`.

- [ ] **Step 3: Verify**

Run: `go build -o meteoswiss-mcp ./cmd/meteoswiss-mcp && go test -race ./... && go test -tags=integration ./internal/meteoswiss/ -run TestLive`
Expected: all PASS.
Run: `npx @modelcontextprotocol/inspector --cli ./meteoswiss-mcp --method tools/list`
Expected: the four tools.

- [ ] **Step 4: Tooling**

`.golangci.yml` (v2 format): linters `errcheck`, `govet`, `staticcheck`, `revive`, `gosec`, `misspell`; formatter `gofmt`. CI on push and pull request: `actions/setup-go` with `go-version-file: go.mod`, `golangci/golangci-lint-action`, `go test -race ./...`. Run `golangci-lint run` locally and fix findings.

- [ ] **Step 5: README**

Sections: what it does (four tools); requirements (Go 1.25+); build; connect to Claude Code (`claude mcp add meteoswiss -- /absolute/path/to/meteoswiss-mcp`) and Claude Desktop (`claude_desktop_config.json` snippet); data freshness (24 h, refresh at most hourly); limits (freezing level, not snowfall limit, link to ADR 0001); tests (`go test ./...`, `-tags=integration`); data attribution "Source: MeteoSwiss", CC BY 4.0, pictogram texts from MeteoSwiss/opendata-localforecast-demos (BSD-3-Clause); licence MIT.

- [ ] **Step 6: Commit** — `feat: add entry point, CI and documentation`
