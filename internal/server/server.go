// Package server exposes MeteoSwiss forecasts as MCP tools. It knows nothing
// about the transport: main decides whether the server runs over stdio or
// HTTP.
package server

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/colorfield/meteoswiss-mcp/internal/meteoswiss"
)

// maxSearchLimit is the most points search_locations returns.
const maxSearchLimit = 20

// Forecasts answers the questions behind the tools; *meteoswiss.Service
// implements it.
type Forecasts interface {
	Search(ctx context.Context, query string, limit int) (meteoswiss.SearchResult, error)
	Forecast(ctx context.Context, location string, days int) (meteoswiss.ForecastResult, error)
	FreezingLevel(ctx context.Context, location string, days int) (meteoswiss.FreezingLevelResult, error)
	Refresh(ctx context.Context) (meteoswiss.RefreshResult, error)
}

// SearchInput is the input of search_locations.
type SearchInput struct {
	Query string `json:"query" jsonschema:"Local place name, 4-digit Swiss postal code or station code, e.g. Genève (not Geneva), 8001 or LSN"`
	Limit int    `json:"limit,omitempty" jsonschema:"Maximum number of results, 1 to 20, default 10"`
}

// LocationInput is the input of get_forecast and get_freezing_level.
type LocationInput struct {
	Location string `json:"location" jsonschema:"Local place name (Genève, not Geneva; Luzern, not Lucerne), 4-digit Swiss postal code or station code; use search_locations first when unsure"`
	Days     int    `json:"days,omitempty" jsonschema:"Number of days starting today, 1 to 8, default 3"`
}

// RefreshInput is the (empty) input of refresh_forecast_data.
type RefreshInput struct{}

// New returns an MCP server with the MeteoSwiss tools, answered by f.
func New(f Forecasts, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "meteoswiss", Version: version}, nil)
	h := handlers{f: f}
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: ptr(true)}

	mcp.AddTool(s, &mcp.Tool{
		Name:         "search_locations",
		OutputSchema: outputSchema[meteoswiss.SearchResult](),
		Title:        "Search Swiss forecast points",
		Description:  "Find MeteoSwiss forecast points (postal code areas, weather stations, points of interest such as peaks and huts) by place name, postal code or station code. Use it to pick the location for get_forecast or get_freezing_level.",
		Annotations:  readOnly,
	}, h.search)

	mcp.AddTool(s, &mcp.Tool{
		Name:         "get_forecast",
		OutputSchema: outputSchema[meteoswiss.ForecastResult](),
		Title:        "Daily weather forecast",
		Description:  "Daily weather forecast for a place in Switzerland, from MeteoSwiss local forecasts: minimum and maximum temperature, precipitation with its likely range, and the weather pictogram, for 1 to 8 days from today. When several forecast points match, returns them as candidates instead.",
		Annotations:  readOnly,
	}, h.forecast)

	mcp.AddTool(s, &mcp.Tool{
		Name:         "get_freezing_level",
		OutputSchema: outputSchema[meteoswiss.FreezingLevelResult](),
		Title:        "Freezing level",
		Description:  "Freezing level for a place in Switzerland, from MeteoSwiss local forecasts: the altitude of the 0 °C isotherm in metres, every 3 hours and as a daily range, for 1 to 8 days. This is not the snowfall limit, which is usually a few hundred metres lower. When several forecast points match, returns them as candidates instead.",
		Annotations:  readOnly,
	}, h.freezingLevel)

	mcp.AddTool(s, &mcp.Tool{
		Name:         "refresh_forecast_data",
		OutputSchema: outputSchema[meteoswiss.RefreshResult](),
		Title:        "Refresh forecast data",
		Description:  "Download the latest MeteoSwiss forecast run now instead of waiting for the daily refresh. Allowed at most once an hour; otherwise says when it is allowed again.",
		Annotations:  &mcp.ToolAnnotations{IdempotentHint: true, OpenWorldHint: ptr(true)},
	}, h.refresh)

	return s
}

// handlers adapts Forecasts to MCP tool handlers: each returns the result as
// structured content plus a readable text.
type handlers struct {
	f Forecasts
}

func (h handlers) search(ctx context.Context, _ *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, meteoswiss.SearchResult, error) {
	if in.Limit < 0 || in.Limit > maxSearchLimit {
		return nil, meteoswiss.SearchResult{}, fmt.Errorf("limit must be between 1 and %d, got %d", maxSearchLimit, in.Limit)
	}
	res, err := h.f.Search(ctx, in.Query, in.Limit)
	if err != nil {
		return nil, res, err
	}
	return textResult(formatSearch(in.Query, res)), res, nil
}

func (h handlers) forecast(ctx context.Context, _ *mcp.CallToolRequest, in LocationInput) (*mcp.CallToolResult, meteoswiss.ForecastResult, error) {
	res, err := h.f.Forecast(ctx, in.Location, in.Days)
	if err != nil {
		return nil, res, withHint(err)
	}
	return textResult(formatForecast(in.Location, res)), res, nil
}

func (h handlers) freezingLevel(ctx context.Context, _ *mcp.CallToolRequest, in LocationInput) (*mcp.CallToolResult, meteoswiss.FreezingLevelResult, error) {
	res, err := h.f.FreezingLevel(ctx, in.Location, in.Days)
	if err != nil {
		return nil, res, withHint(err)
	}
	return textResult(formatFreezingLevel(in.Location, res)), res, nil
}

func (h handlers) refresh(ctx context.Context, _ *mcp.CallToolRequest, _ RefreshInput) (*mcp.CallToolResult, meteoswiss.RefreshResult, error) {
	res, err := h.f.Refresh(ctx)
	if err != nil {
		return nil, res, err
	}
	return textResult(formatRefresh(res)), res, nil
}

// outputSchema infers the JSON Schema of a tool result. Inference alone would
// describe a PointType as an integer, while it is written to JSON as its name
// (see PointType.MarshalText), so it is declared as a string here.
func outputSchema[T any]() *jsonschema.Schema {
	pointType := &jsonschema.Schema{Type: "string"}
	for _, t := range []meteoswiss.PointType{meteoswiss.Station, meteoswiss.PostalCode, meteoswiss.PointOfInterest} {
		pointType.Enum = append(pointType.Enum, t.String())
	}
	schema, err := jsonschema.For[T](&jsonschema.ForOptions{
		TypeSchemas: map[reflect.Type]*jsonschema.Schema{reflect.TypeFor[meteoswiss.PointType](): pointType},
	})
	if err != nil {
		panic(fmt.Sprintf("output schema of %T: %v", *new(T), err)) // a programming error, caught by tests
	}
	return schema
}

// withHint adds to a no-match error what the assistant can try next.
func withHint(err error) error {
	if errors.Is(err, meteoswiss.ErrNoMatch) {
		return fmt.Errorf("%w. Use the local name (Genève, Luzern, Basel, not Geneva, Lucerne, Basle), a postal code, or search_locations", err)
	}
	return err
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func ptr[T any](v T) *T { return &v }
