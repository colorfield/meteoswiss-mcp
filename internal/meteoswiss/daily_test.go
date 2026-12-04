package meteoswiss

import (
	"testing"
	"time"
)

var dailyKey = PointKey{PostalCode, 800100}

// dailyData builds DailyData for dailyKey over n days from 2026-12-03, with a
// value per param chosen by value(param, day index).
func dailyData(n int, value func(param string, day int) (float64, bool)) DailyData {
	d := DailyData{}
	for _, param := range DailyParams {
		s := Series{}
		for day := range n {
			v, ok := value(param, day)
			if !ok {
				continue
			}
			t := time.Date(2026, 12, 3+day, 0, 0, 0, 0, time.UTC)
			s[dailyKey] = append(s[dailyKey], Value{Time: t, V: v})
		}
		d[param] = s
	}
	return d
}

// sampleValue gives each param a distinct value per day, so a field mapped to
// the wrong param shows up.
func sampleValue(param string, day int) (float64, bool) {
	base := map[string]float64{
		"tre200pn": -10, "tre200px": 10, "rka150p0": 1,
		"rreq10p0": 0.5, "rreq90p0": 3, "jp2000d0": 35,
	}[param]
	if param == "jp2000d0" {
		return base, true
	}
	return base + float64(day), true
}

func TestBuildDailySummaries(t *testing.T) {
	got := BuildDailySummaries(dailyData(5, sampleValue), dailyKey, "2026-12-04", 3)

	wantDates := []string{"2026-12-04", "2026-12-05", "2026-12-06"}
	if len(got) != len(wantDates) {
		t.Fatalf("got %d days, want %d", len(got), len(wantDates))
	}
	for i, want := range wantDates {
		if got[i].Date != want {
			t.Errorf("day %d: Date = %q, want %q", i, got[i].Date, want)
		}
	}

	first := got[0] // 2026-12-04 is day index 1 of the data
	checks := []struct {
		name string
		got  *float64
		want float64
	}{
		{"MinTempC", first.MinTempC, -9},
		{"MaxTempC", first.MaxTempC, 11},
		{"PrecipitationMM", first.PrecipitationMM, 2},
		{"PrecipitationLowMM", first.PrecipitationLowMM, 1.5},
		{"PrecipitationHighMM", first.PrecipitationHighMM, 4},
	}
	for _, c := range checks {
		if c.got == nil || *c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, deref(c.got), c.want)
		}
	}
	if first.SymbolCode == nil || *first.SymbolCode != 35 {
		t.Errorf("SymbolCode = %v, want 35", first.SymbolCode)
	}
	if first.Symbol != SymbolDescription(35) {
		t.Errorf("Symbol = %q, want %q", first.Symbol, SymbolDescription(35))
	}
}

func TestBuildDailySummariesMissingValue(t *testing.T) {
	data := dailyData(5, func(param string, day int) (float64, bool) {
		if param == "tre200pn" && day == 1 { // 2026-12-04
			return 0, false
		}
		return sampleValue(param, day)
	})

	got := BuildDailySummaries(data, dailyKey, "2026-12-04", 1)
	if len(got) != 1 {
		t.Fatalf("got %d days, want 1", len(got))
	}
	if got[0].MinTempC != nil {
		t.Errorf("MinTempC = %v, want nil (missing, not 0)", *got[0].MinTempC)
	}
	if got[0].MaxTempC == nil {
		t.Error("MaxTempC = nil, want a value")
	}
}

func TestBuildDailySummariesFewerDaysAvailable(t *testing.T) {
	got := BuildDailySummaries(dailyData(5, sampleValue), dailyKey, "2026-12-04", 8)

	// Data covers 2026-12-03 to 2026-12-07: four days from today.
	if len(got) != 4 {
		t.Errorf("got %d days, want 4", len(got))
	}
}

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
