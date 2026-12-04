# meteoswiss-mcp

An [MCP](https://modelcontextprotocol.io) server, written in Go, that answers
weather questions about places in Switzerland from
[MeteoSwiss open data](https://opendatadocs.meteoswiss.ch/) local forecasts.

## Tools

| Tool | What it returns |
|---|---|
| `search_locations` | Forecast points matching a place name, a 4-digit postal code or a station code (`Zürich`, `8001`, `LSN`). |
| `get_forecast` | Daily forecast for 1 to 8 days from today: min/max temperature, precipitation with its likely range, weather description. |
| `get_freezing_level` | Freezing level (altitude of 0 °C) every 3 hours and as a daily range, for 1 to 8 days. |
| `refresh_forecast_data` | Downloads the latest forecast run now, at most once an hour. |

When a place matches several forecast points (Lausanne has nine postal codes
and two stations), `get_forecast` and `get_freezing_level` return the
candidates instead, so the assistant can ask again with a postal code or
station code.

Every result has structured content (JSON, with an output schema) and a short
English text. Times are in Europe/Zurich.

## Install

Requires Go 1.26 or later.

```sh
go install github.com/colorfield/meteoswiss-mcp/cmd/meteoswiss-mcp@latest
```

The binary lands in `$(go env GOPATH)/bin`. To build from a clone instead:

```sh
go build -ldflags "-X main.version=$(git describe --tags --always)" -o meteoswiss-mcp ./cmd/meteoswiss-mcp
```

Flags: `-log-level debug|info|warn|error` (default `info`, logs go to
stderr), `-version`.

## Connect to an MCP client

The server speaks MCP over stdio: the client starts it as a subprocess.

**Claude Code**

```sh
claude mcp add meteoswiss -- /absolute/path/to/meteoswiss-mcp
```

Add `--scope user` to make it available in every project.

**Claude Desktop**: in `~/Library/Application Support/Claude/claude_desktop_config.json`
(macOS), then restart Claude Desktop:

```json
{
  "mcpServers": {
    "meteoswiss": {
      "command": "/absolute/path/to/meteoswiss-mcp"
    }
  }
}
```

Then ask, for example: "What's the weather in Lausanne this weekend?" or
"How high is the freezing level above Zermatt tomorrow?".

## Data freshness

Data is downloaded on first use and kept in memory for 24 hours. The daily
forecast needs ~8 MB; the freezing level file (~33 MB) is only downloaded when
asked for. `refresh_forecast_data` reloads sooner, at most once an hour.
Concurrent requests share one download. If MeteoSwiss cannot be reached, older
data is returned with a warning.

## Limits

- The freezing level is not the snowfall limit, which is usually a few hundred
  metres lower. MeteoSwiss publishes the snowfall limit only in its gridded
  numerical models; see
  [ADR 0001](docs/adr/0001-freezing-level-before-snowfall-limit.md).
- Forecast points are those MeteoSwiss publishes: postal code areas, weather
  stations and points of interest (peaks, passes, huts). There are no regions.

## Development

```sh
go test -race ./...                                              # unit tests, no network
go test -tags=integration ./internal/meteoswiss/ -run TestLive  # against the live API
golangci-lint run ./...
```

- `cmd/meteoswiss-mcp`: entry point, stdio transport.
- `internal/meteoswiss`: MeteoSwiss data and domain, no MCP dependency.
- `internal/server`: MCP tools.
- [GLOSSARY.md](GLOSSARY.md): domain vocabulary. [docs/](docs/): design,
  decisions and plan.

Try the tools without a client using the
[MCP Inspector](https://github.com/modelcontextprotocol/inspector):

```sh
npx @modelcontextprotocol/inspector --cli ./meteoswiss-mcp --method tools/call --tool-name get_forecast --tool-arg location=8001
```

## Data and licences

- Weather data: Source: MeteoSwiss, [CC BY 4.0](https://opendatadocs.meteoswiss.ch/general/terms-of-use).
- Weather descriptions: texts from
  [MeteoSwiss/opendata-localforecast-demos](https://github.com/MeteoSwiss/opendata-localforecast-demos)
  (BSD-3-Clause). MeteoSwiss pictogram graphics are not used.
- Code: [MIT](LICENSE).
