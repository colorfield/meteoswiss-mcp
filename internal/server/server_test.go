package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/colorfield/meteoswiss-mcp/internal/meteoswiss"
)

var (
	zurich = meteoswiss.Point{ID: 800100, Type: meteoswiss.PostalCode, Name: "Zürich", PostalCode: "8001", AltitudeM: 409}
	meta   = meteoswiss.Meta{
		ForecastRun: "2026-12-04T17:00:00+01:00",
		FetchedAt:   "2026-12-04T17:30:00+01:00",
		Source:      "MeteoSwiss",
	}
)

// fakeForecasts answers like meteoswiss.Service for a few known locations.
type fakeForecasts struct {
	stale bool
}

func (f fakeForecasts) meta() meteoswiss.Meta {
	m := meta
	if f.stale {
		m.Stale = true
		m.Warning = "Could not refresh MeteoSwiss data (network down); showing forecast run 2026-12-04T17:00:00+01:00."
	}
	return m
}

func (f fakeForecasts) Search(_ context.Context, query string, _ int) (meteoswiss.SearchResult, error) {
	if query == "Geneva" {
		return meteoswiss.SearchResult{Meta: f.meta()}, nil
	}
	return meteoswiss.SearchResult{Points: []meteoswiss.Point{zurich}, Meta: f.meta()}, nil
}

func (f fakeForecasts) Forecast(_ context.Context, location string, _ int) (meteoswiss.ForecastResult, error) {
	switch location {
	case "8001":
		return meteoswiss.ForecastResult{
			Location: &zurich,
			Days: []meteoswiss.DailySummary{
				{Date: "2026-12-04", MinTempC: ptr(-1.5), MaxTempC: ptr(5.2), PrecipitationMM: ptr(0.4),
					PrecipitationLowMM: ptr(0.0), PrecipitationHighMM: ptr(1.8), SymbolCode: ptr(35), Symbol: "overcast and dry"},
				{Date: "2026-12-05", MaxTempC: ptr(3.0)},
			},
			Meta: f.meta(),
		}, nil
	case "berg":
		return meteoswiss.ForecastResult{
			Candidates:          []meteoswiss.Point{{ID: 1, Type: meteoswiss.PointOfInterest, Name: "Zugerberg Hochwacht"}},
			CandidatesTruncated: true,
			Meta:                f.meta(),
		}, nil
	case "Lausanne":
		return meteoswiss.ForecastResult{
			Candidates: []meteoswiss.Point{
				{ID: 100300, Type: meteoswiss.PostalCode, Name: "Lausanne", PostalCode: "1003"},
				{ID: 270, Type: meteoswiss.Station, Name: "Lausanne", StationAbbr: "LSN"},
			},
			Meta: f.meta(),
		}, nil
	default:
		return meteoswiss.ForecastResult{}, fmt.Errorf("%w %q", meteoswiss.ErrNoMatch, location)
	}
}

func (f fakeForecasts) FreezingLevel(context.Context, string, int) (meteoswiss.FreezingLevelResult, error) {
	return meteoswiss.FreezingLevelResult{
		Location: &zurich,
		Days: []meteoswiss.FreezingLevelDay{{
			Date: "2026-12-04", MinM: 2100, MaxM: 2600,
			Samples: []meteoswiss.FreezingLevelSample{{Time: "2026-12-04T18:00:00+01:00", AltitudeM: 2400}},
		}},
		Meta: f.meta(),
	}, nil
}

func (f fakeForecasts) Refresh(context.Context) (meteoswiss.RefreshResult, error) {
	return meteoswiss.RefreshResult{Refreshed: true, Message: "Loaded forecast run 2026-12-04T17:00:00+01:00.", Meta: f.meta()}, nil
}

// connect runs New(f) over in-memory transports and returns a client session.
func connect(t *testing.T, f Forecasts) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	serverT, clientT := mcp.NewInMemoryTransports()

	ss, err := New(f, "test").Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })

	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", tool, err)
	}
	return res
}

func text(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("got %d content items, want 1", len(res.Content))
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content is %T, want *mcp.TextContent", res.Content[0])
	}
	return tc.Text
}

func TestListTools(t *testing.T) {
	cs := connect(t, fakeForecasts{})

	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.OutputSchema == nil {
			t.Errorf("%s has no output schema", tool.Name)
		}
	}
	slices.Sort(names)
	want := []string{"get_forecast", "get_freezing_level", "refresh_forecast_data", "search_locations"}
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}
}

func TestGetForecast(t *testing.T) {
	cs := connect(t, fakeForecasts{})
	res := call(t, cs, "get_forecast", map[string]any{"location": "8001"})

	if res.IsError {
		t.Fatalf("IsError, text: %s", text(t, res))
	}
	var structured struct {
		Location struct{ ID int } `json:"location"`
		Days     []any            `json:"days"`
		Source   string           `json:"source"`
	}
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &structured); err != nil {
		t.Fatal(err)
	}
	if structured.Location.ID != 800100 || len(structured.Days) != 2 || structured.Source != "MeteoSwiss" {
		t.Errorf("structured content = %s", raw)
	}

	got := text(t, res)
	for _, want := range []string{"Zürich", "2026-12-04", "2026-12-05", "°C", "overcast and dry", "forecast run", "Source: MeteoSwiss"} {
		if !strings.Contains(got, want) {
			t.Errorf("text lacks %q:\n%s", want, got)
		}
	}
}

func TestGetForecastCandidates(t *testing.T) {
	cs := connect(t, fakeForecasts{})
	got := text(t, call(t, cs, "get_forecast", map[string]any{"location": "Lausanne"}))

	if !strings.HasPrefix(got, `Several forecast points match "Lausanne"`) {
		t.Errorf("text does not start with the ambiguity notice:\n%s", got)
	}
	for _, want := range []string{"exact name", "Lausanne (postal code, 1003)", "Lausanne (station, LSN)"} {
		if !strings.Contains(got, want) {
			t.Errorf("text lacks candidate %q:\n%s", want, got)
		}
	}
}

func TestGetForecastNoMatch(t *testing.T) {
	cs := connect(t, fakeForecasts{})
	res := call(t, cs, "get_forecast", map[string]any{"location": "Atlantis"})

	if !res.IsError || !strings.Contains(text(t, res), "Atlantis") {
		t.Errorf("IsError = %v, text %q; want a tool error naming Atlantis", res.IsError, text(t, res))
	}
	for _, want := range []string{"local name", "search_locations"} {
		if !strings.Contains(text(t, res), want) {
			t.Errorf("no-match text lacks the hint %q: %s", want, text(t, res))
		}
	}
}

func TestSearchLimitOutOfRange(t *testing.T) {
	cs := connect(t, fakeForecasts{})
	res := call(t, cs, "search_locations", map[string]any{"query": "Zürich", "limit": 21})

	if !res.IsError {
		t.Errorf("limit 21: want a tool error, got %q", text(t, res))
	}
}

func TestGetFreezingLevelText(t *testing.T) {
	cs := connect(t, fakeForecasts{})
	got := text(t, call(t, cs, "get_freezing_level", map[string]any{"location": "8001"}))

	if !strings.Contains(strings.ToLower(got), "freezing level") || !strings.Contains(got, "2400 m") {
		t.Errorf("text lacks the freezing level:\n%s", got)
	}
	if strings.Contains(strings.ToLower(got), "snow") {
		t.Errorf("text mentions snow; the freezing level is not the snowfall limit:\n%s", got)
	}
}

func TestStaleWarningInText(t *testing.T) {
	cs := connect(t, fakeForecasts{stale: true})
	got := text(t, call(t, cs, "get_forecast", map[string]any{"location": "8001"}))

	if !strings.HasPrefix(got, "Warning: ") {
		t.Errorf("text does not start with the warning:\n%s", got)
	}
}

func TestRefreshText(t *testing.T) {
	cs := connect(t, fakeForecasts{})
	got := text(t, call(t, cs, "refresh_forecast_data", nil))

	if !strings.Contains(got, "Loaded forecast run") {
		t.Errorf("text = %q, want the refresh message", got)
	}
}

func TestGetForecastCandidatesTruncated(t *testing.T) {
	cs := connect(t, fakeForecasts{})
	got := text(t, call(t, cs, "get_forecast", map[string]any{"location": "berg"}))

	if !strings.Contains(got, "Only the first") || !strings.Contains(got, "search_locations") {
		t.Errorf("text does not say the list is truncated:\n%s", got)
	}
}

func TestSearchNoResultHint(t *testing.T) {
	cs := connect(t, fakeForecasts{})
	got := text(t, call(t, cs, "search_locations", map[string]any{"query": "Geneva"}))

	if !strings.Contains(got, "No forecast point matches") || !strings.Contains(got, "local name") {
		t.Errorf("text lacks the local-name hint:\n%s", got)
	}
}
