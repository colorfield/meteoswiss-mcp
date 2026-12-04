package server

import (
	"fmt"
	"strings"

	"github.com/colorfield/meteoswiss-mcp/internal/meteoswiss"
)

// The text content of each tool result: short, readable English that an
// assistant can quote. The structured content carries the same data.

func formatSearch(query string, res meteoswiss.SearchResult) string {
	var b strings.Builder
	writeWarning(&b, res.Meta)
	if len(res.Points) == 0 {
		fmt.Fprintf(&b, "No forecast point matches %q. Use the local name (Genève, Luzern, Basel, not Geneva, Lucerne, Basle) or a postal code.\n", query)
	} else {
		fmt.Fprintf(&b, "Forecast points matching %q:\n", query)
		for _, p := range res.Points {
			fmt.Fprintf(&b, "- %s, %.0f m\n", pointLabel(p), p.AltitudeM)
		}
	}
	writeFooter(&b, res.Meta)
	return b.String()
}

func formatForecast(location string, res meteoswiss.ForecastResult) string {
	var b strings.Builder
	writeWarning(&b, res.Meta)
	if res.Location == nil {
		writeCandidates(&b, location, res.Candidates, res.CandidatesTruncated)
		return b.String()
	}

	fmt.Fprintf(&b, "Weather forecast for %s, %.0f m:\n", pointLabel(*res.Location), res.Location.AltitudeM)
	for _, d := range res.Days {
		var parts []string
		if d.Symbol != "" {
			parts = append(parts, d.Symbol)
		}
		if d.MinTempC != nil || d.MaxTempC != nil {
			parts = append(parts, fmt.Sprintf("%s to %s °C", number(d.MinTempC), number(d.MaxTempC)))
		}
		if d.PrecipitationMM != nil {
			p := fmt.Sprintf("precipitation %s mm", number(d.PrecipitationMM))
			if d.PrecipitationLowMM != nil && d.PrecipitationHighMM != nil {
				p += fmt.Sprintf(" (likely %s to %s mm)", number(d.PrecipitationLowMM), number(d.PrecipitationHighMM))
			}
			parts = append(parts, p)
		}
		fmt.Fprintf(&b, "- %s: %s\n", d.Date, strings.Join(parts, ", "))
	}
	writeFooter(&b, res.Meta)
	return b.String()
}

func formatFreezingLevel(location string, res meteoswiss.FreezingLevelResult) string {
	var b strings.Builder
	writeWarning(&b, res.Meta)
	if res.Location == nil {
		writeCandidates(&b, location, res.Candidates, res.CandidatesTruncated)
		return b.String()
	}

	fmt.Fprintf(&b, "Freezing level (altitude of 0 °C) above %s, %.0f m:\n", pointLabel(*res.Location), res.Location.AltitudeM)
	for _, d := range res.Days {
		fmt.Fprintf(&b, "- %s: %.0f to %.0f m", d.Date, d.MinM, d.MaxM)
		var samples []string
		for _, s := range d.Samples {
			samples = append(samples, fmt.Sprintf("%s %.0f m", clock(s.Time), s.AltitudeM))
		}
		if len(samples) > 0 {
			fmt.Fprintf(&b, " (%s)", strings.Join(samples, ", "))
		}
		b.WriteString("\n")
	}
	writeFooter(&b, res.Meta)
	return b.String()
}

func formatRefresh(res meteoswiss.RefreshResult) string {
	var b strings.Builder
	writeWarning(&b, res.Meta)
	b.WriteString(res.Message + "\n")
	writeFooter(&b, res.Meta)
	return b.String()
}

func writeWarning(b *strings.Builder, m meteoswiss.Meta) {
	if m.Warning != "" {
		fmt.Fprintf(b, "Warning: %s\n\n", m.Warning)
	}
}

func writeCandidates(b *strings.Builder, location string, candidates []meteoswiss.Point, truncated bool) {
	fmt.Fprintf(b, "Several forecast points match %q. Ask again with the exact name, postal code or station code of one of them:\n", location)
	for _, p := range candidates {
		fmt.Fprintf(b, "- %s\n", pointLabel(p))
	}
	if truncated {
		fmt.Fprintf(b, "Only the first %d are listed; use search_locations with a more precise query.\n", len(candidates))
	}
}

func writeFooter(b *strings.Builder, m meteoswiss.Meta) {
	b.WriteString("\n")
	if m.ForecastRun != "" {
		fmt.Fprintf(b, "Based on the MeteoSwiss forecast run of %s, downloaded %s. ", m.ForecastRun, m.FetchedAt)
	}
	b.WriteString("Source: MeteoSwiss\n")
}

// pointLabel names a forecast point with what tells it apart, e.g.
// "Lausanne (station, LSN)".
func pointLabel(p meteoswiss.Point) string {
	switch p.Type {
	case meteoswiss.PostalCode:
		return fmt.Sprintf("%s (postal code, %s)", p.Name, p.PostalCode)
	case meteoswiss.Station:
		return fmt.Sprintf("%s (station, %s)", p.Name, p.StationAbbr)
	default:
		return fmt.Sprintf("%s (point of interest)", p.Name)
	}
}

// number formats an optional value, "?" when missing.
func number(v *float64) string {
	if v == nil {
		return "?"
	}
	return fmt.Sprintf("%.1f", *v)
}

// clock returns the HH:MM part of an RFC 3339 time.
func clock(rfc3339 string) string {
	if len(rfc3339) >= 16 {
		return rfc3339[11:16]
	}
	return rfc3339
}
