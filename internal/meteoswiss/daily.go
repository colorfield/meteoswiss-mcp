package meteoswiss

import (
	"slices"
	"strings"
)

// Daily parameters of the local forecast, all for the local calendar day.
const (
	paramMinTemp       = "tre200pn" // minimum air temperature, °C
	paramMaxTemp       = "tre200px" // maximum air temperature, °C
	paramPrecipitation = "rka150p0" // precipitation total, mm
	paramPrecipLow     = "rreq10p0" // precipitation total, 10 % quantile, mm
	paramPrecipHigh    = "rreq90p0" // precipitation total, 90 % quantile, mm
	paramSymbol        = "jp2000d0" // MeteoSwiss pictogram code for the day
)

// DailyParams are the parameters a daily summary needs.
var DailyParams = []string{
	paramMinTemp, paramMaxTemp, paramPrecipitation, paramPrecipLow, paramPrecipHigh, paramSymbol,
}

// DailyData holds the series of each daily parameter, keyed by parameter.
type DailyData map[string]Series

// DailySummary is the forecast for one forecast point on one local day. A nil
// field means MeteoSwiss published no value for it.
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

// dateLayout formats a calendar day.
const dateLayout = "2006-01-02"

// BuildDailySummaries returns up to days daily summaries for the forecast
// point key, from today (YYYY-MM-DD, local) on, for the days that have data.
func BuildDailySummaries(d DailyData, key PointKey, today string, days int) []DailySummary {
	// MeteoSwiss labels a local day by its date at 00:00 UTC, so the date part
	// of the timestamp is the local day.
	byDate := map[string]*DailySummary{}
	for _, param := range DailyParams {
		for _, v := range d[param][key] {
			date := v.Time.Format(dateLayout)
			if date < today { // YYYY-MM-DD strings sort like dates
				continue
			}
			s := byDate[date]
			if s == nil {
				s = &DailySummary{Date: date}
				byDate[date] = s
			}
			s.set(param, v.V)
		}
	}

	out := make([]DailySummary, 0, len(byDate))
	for _, s := range byDate {
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b DailySummary) int { return strings.Compare(a.Date, b.Date) })
	if len(out) > days {
		out = out[:days]
	}
	return out
}

// set stores the value of a daily parameter in the matching field.
func (s *DailySummary) set(param string, v float64) {
	switch param {
	case paramMinTemp:
		s.MinTempC = &v
	case paramMaxTemp:
		s.MaxTempC = &v
	case paramPrecipitation:
		s.PrecipitationMM = &v
	case paramPrecipLow:
		s.PrecipitationLowMM = &v
	case paramPrecipHigh:
		s.PrecipitationHighMM = &v
	case paramSymbol:
		code := int(v)
		s.SymbolCode = &code
		s.Symbol = SymbolDescription(code)
	}
}
