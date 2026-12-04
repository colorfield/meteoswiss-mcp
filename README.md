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

**Claude Desktop**: the configuration is
`~/Library/Application Support/Claude/claude_desktop_config.json` (macOS),
also reachable from Settings → Developer → Edit Config.

1. Quit Claude Desktop completely (⌘Q). It rewrites this file when it quits,
   so an edit made while it runs is lost.
2. Add an `mcpServers` key next to the keys already in the file, such as
   `preferences`. Keep them: they hold the app's own settings. `command` is
   the path of the binary, not of the clone.

   ```json
   {
     "preferences": { "...": "keep as is" },
     "mcpServers": {
       "meteoswiss": {
         "command": "/Users/you/go/bin/meteoswiss-mcp"
       }
     }
   }
   ```

3. Open Claude Desktop. `meteoswiss` appears in the chat's tools menu, and
   its logs in `~/Library/Logs/Claude/mcp-server-meteoswiss.log`.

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

### Add a tool

Work test first, from the data to the protocol:

1. **Domain** (`internal/meteoswiss`): parse or compute what the tool needs,
   then add a `Service` method returning a result struct that embeds `Meta`
   (forecast run, download time, stale warning). Tests use the fixtures in
   `testdata/` and the fake fetcher and clock in `service_test.go`.
2. **Contract** (`internal/server/server.go`): add the method to the
   `Forecasts` interface, and to `fakeForecasts` in `server_test.go`.
3. **Tool** (`internal/server`): an input struct whose `jsonschema` tags
   describe each argument to the assistant, a `handlers` method, a text
   formatter in `text.go` ending with `writeFooter`, and an `mcp.AddTool` call
   in `New` with `outputSchema[YourResult]()` and annotations.
4. **Check**: `go test -race ./...`, `golangci-lint run ./...`, then the
   Inspector with `--method tools/list` and `--method tools/call`.
5. **Document**: the Tools table above, and [GLOSSARY.md](GLOSSARY.md) for any
   new domain term.

### Rebuild and reload the client

An MCP client starts the server once and lists its tools at that moment: a
new build is only seen after the client restarts it.

```sh
go install -ldflags "-X main.version=$(git describe --tags --always --dirty)" ./cmd/meteoswiss-mcp
meteoswiss-mcp -version   # the new build, if $(go env GOPATH)/bin is on PATH
```

Registering `$(go env GOPATH)/bin/meteoswiss-mcp` in the client once (see
[Connect to an MCP client](#connect-to-an-mcp-client)) means a rebuild never
needs a configuration change, only a reload:

- **Claude Code**: run `/mcp`, select `meteoswiss` and reconnect, or start a
  new session. `claude mcp list` shows whether the server starts.
- **Claude Desktop**: quit it completely (⌘Q, not just closing the window)
  and open it again.

A new tool missing from the client usually means the old process is still
running: reload again, then check `tools/list` with the Inspector.

## Data and licences

- Weather data: Source: MeteoSwiss, [CC BY 4.0](https://opendatadocs.meteoswiss.ch/general/terms-of-use).
- Weather descriptions: texts from
  [MeteoSwiss/opendata-localforecast-demos](https://github.com/MeteoSwiss/opendata-localforecast-demos)
  (BSD-3-Clause). MeteoSwiss pictogram graphics are not used.
- Code: [MIT](LICENSE).
