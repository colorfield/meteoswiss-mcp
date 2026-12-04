# MeteoSwiss MCP server: design

A Go MCP server, first a Go learning project, later possibly a production tool. It answers weather questions about Swiss places from MeteoSwiss open data. Vocabulary: [GLOSSARY.md](../../../GLOSSARY.md). Freezing level instead of snowfall limit: [ADR 0001](../../adr/0001-freezing-level-before-snowfall-limit.md).

## Data source

- STAC collection `ch.meteoschweiz.ogd-local-forecasting` on `https://data.geo.admin.ch` (no API key, CC BY 4.0, attribution "Source: MeteoSwiss", no excessive downloads).
- Points: `https://data.geo.admin.ch/ch.meteoschweiz.ogd-local-forecasting/ogd-local-forecasting_meta_point.csv`, `;`-separated, ISO-8859-1. Columns: `point_id;point_type_id;station_abbr;postal_code;point_name;point_type_de;point_type_fr;point_type_it;point_type_en;point_height_masl;point_coordinates_lv95_east;point_coordinates_lv95_north;point_coordinates_wgs84_lat;point_coordinates_wgs84_lon`. Point types: 1 station, 2 postal code, 3 point of interest (mostly peaks, passes, huts; a few broad areas such as "Ouest romand"). Some rows are duplicated. One postal code can have several points (1000 → Lausanne 25, 26, 27…).
- Items: one per UTC day, id `YYYYMMDD-ch`; an item for tomorrow may exist with no assets. Assets: `GET /api/stac/v1/collections/{collection}/items/{id}/assets`, ids `vnut12.lssw.{YYYYMMDDHHMM}.{param}.csv` (the timestamp is the forecast run reference time, UTC), `href` is the download URL. A run's files are uploaded one by one.
- Value files: `point_id;point_type_id;Date;{param}`, `Date` = `YYYYMMDDHHMM` UTC. Daily files (~1.4 MB) hold 9 days, `Date` = the day at 00:00. Hourly files (~33 MB) start some hours before the run.
- Parameters used: daily (local day) `tre200pn` min °C, `tre200px` max °C, `rka150p0` precipitation mm, `rreq10p0`/`rreq90p0` precipitation 10 %/90 % quantiles mm, `jp2000d0` pictogram code; hourly `zprfr0hs` freezing level m.
- Pictogram texts: `symbols.json` from github.com/MeteoSwiss/opendata-localforecast-demos (BSD-3-Clause), English corrected against German where they contradict (e.g. 133). Codes 1–42 day, 101–142 night. MeteoSwiss graphics are not reused.

## Tools

| Tool | Input | Output |
|---|---|---|
| `search_locations` | `query` (name or 4-digit postal code), `limit` 1–20, default 10 | matching forecast points |
| `get_forecast` | `location`, `days` 1–8, default 3 | one daily summary per local day from today: min/max °C, precipitation mm with 10–90 % range, pictogram code and text |
| `get_freezing_level` | `location`, `days` 1–8, default 3 | per local day: min/max freezing level (m), and samples every 3 h (local 00, 03, … 21) from now |
| `refresh_forecast_data` | none | whether data was refreshed, and the run now in use |

- Matching: ignores case, accents, punctuation and spacing (`St Moritz` = `St. Moritz`). Local names only: English exonyms (Geneva, Lucerne) are not matched; tool texts ask for local names. A 4-digit query matches postal codes. Else exact name matches, if any; else the station with that station code (e.g. `LSN`, so that stations sharing a name stay reachable); else names containing the query. Ordered postal codes, stations, points of interest, then name, then id; at most `limit` (10).
- `get_forecast` / `get_freezing_level`: one match → the answer; several → the candidates (at most 20, with `candidates_truncated` when more match), no forecast; none → tool error.
- Every result carries `forecast_run` and `fetched_at` (Europe/Zurich, RFC 3339), `source: "MeteoSwiss"`, and `stale`/`warning` when relevant. Structured output plus a short English text. All times and days in Europe/Zurich.

## Data freshness

- Loaded on demand, kept in memory, reused for 24 h. Points and daily files load together; the freezing-level file (33 MB) loads only when `get_freezing_level` is called.
- Concurrent requests share one download (singleflight). A load is not cancelled when one caller goes away.
- `refresh_forecast_data` reloads at most once per hour (since the last successful load); otherwise it says when it may refresh next.
- When a load fails and older data exists, the older data is returned with `stale: true` and a warning; without older data, a tool error.
- No ETag: run files have unique URLs per run, and loads happen at most daily.

## Code

- Module `github.com/colorfield/meteoswiss-mcp`, `go 1.26` (Go supports the two latest releases; current x/text needs 1.26), `github.com/modelcontextprotocol/go-sdk` v1.9.0, stdio transport. `server.New` knows nothing about the transport, so HTTP can be added in `main.go` later.
- `cmd/meteoswiss-mcp` entry point; `internal/meteoswiss` data and domain, no MCP dependency; `internal/server` MCP tools.
- `log/slog` to stderr only. Tests first, `httptest` and fixtures, no network in unit tests; live test behind `-tags=integration`. golangci-lint, GitHub Actions, README (Claude Code and Claude Desktop setup, attribution), MIT licence.
