package meteoswiss

import (
	"testing"
	"time"
)

func zurich(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// hourly returns one value per hour from start (inclusive) to end
// (exclusive), with value(t) at each hour.
func hourly(start, end time.Time, value func(time.Time) float64) []Value {
	var out []Value
	for t := start; t.Before(end); t = t.Add(time.Hour) {
		out = append(out, Value{Time: t.UTC(), V: value(t)})
	}
	return out
}

func TestBuildFreezingLevel(t *testing.T) {
	loc := zurich(t)
	// Altitude 2000 m + 10 m per local hour: the day's minimum is at 00:00,
	// before now; the maximum at 23:00.
	values := hourly(
		time.Date(2026, 12, 3, 0, 0, 0, 0, loc),
		time.Date(2026, 12, 7, 0, 0, 0, 0, loc),
		func(t time.Time) float64 { return 2000 + 10*float64(t.In(loc).Hour()) },
	)
	now := time.Date(2026, 12, 4, 10, 20, 0, 0, loc)

	got := BuildFreezingLevel(values, now, loc, 2)

	if len(got) != 2 {
		t.Fatalf("got %d days, want 2", len(got))
	}
	day := got[0]
	if day.Date != "2026-12-04" || got[1].Date != "2026-12-05" {
		t.Errorf("dates = %s, %s; want 2026-12-04, 2026-12-05", day.Date, got[1].Date)
	}
	if day.MinM != 2000 || day.MaxM != 2230 {
		t.Errorf("min/max = %v/%v, want 2000/2230 (whole local day)", day.MinM, day.MaxM)
	}

	wantTimes := []string{
		"2026-12-04T12:00:00+01:00", "2026-12-04T15:00:00+01:00",
		"2026-12-04T18:00:00+01:00", "2026-12-04T21:00:00+01:00",
	}
	if len(day.Samples) != len(wantTimes) {
		t.Fatalf("got %d samples, want %d: %+v", len(day.Samples), len(wantTimes), day.Samples)
	}
	for i, want := range wantTimes {
		if day.Samples[i].Time != want {
			t.Errorf("sample %d: Time = %s, want %s", i, day.Samples[i].Time, want)
		}
	}
	if day.Samples[0].AltitudeM != 2120 {
		t.Errorf("12:00 altitude = %v, want 2120", day.Samples[0].AltitudeM)
	}
	if len(got[1].Samples) != 8 {
		t.Errorf("second day: got %d samples, want 8", len(got[1].Samples))
	}
}

func TestBuildFreezingLevelDST(t *testing.T) {
	loc := zurich(t)
	// 2027-03-28 is 23 hours long in Zurich: 02:00 CET jumps to 03:00 CEST.
	values := hourly(
		time.Date(2027, 3, 28, 0, 0, 0, 0, loc),
		time.Date(2027, 3, 29, 0, 0, 0, 0, loc),
		func(time.Time) float64 { return 1500 },
	)
	now := time.Date(2027, 3, 28, 0, 0, 0, 0, loc)

	got := BuildFreezingLevel(values, now, loc, 1)

	if len(got) != 1 || got[0].Date != "2027-03-28" {
		t.Fatalf("got %+v, want one day 2027-03-28", got)
	}
	samples := got[0].Samples
	if len(samples) != 8 {
		t.Fatalf("got %d samples, want 8 (00, 03, ... 21)", len(samples))
	}
	if samples[0].Time != "2027-03-28T00:00:00+01:00" {
		t.Errorf("first sample = %s, want 2027-03-28T00:00:00+01:00", samples[0].Time)
	}
	if samples[1].Time != "2027-03-28T03:00:00+02:00" {
		t.Errorf("second sample = %s, want 2027-03-28T03:00:00+02:00", samples[1].Time)
	}
}

func TestBuildFreezingLevelNoData(t *testing.T) {
	loc := zurich(t)
	if got := BuildFreezingLevel(nil, time.Now(), loc, 3); len(got) != 0 {
		t.Errorf("got %+v, want no day", got)
	}
}
