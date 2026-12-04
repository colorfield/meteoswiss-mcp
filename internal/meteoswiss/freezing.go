package meteoswiss

import "time"

// FreezingLevelParam is the hourly freezing level parameter: altitude of the
// 0 °C isotherm, metres above sea level. It is not the snowfall limit, see
// docs/adr/0001-freezing-level-before-snowfall-limit.md.
const FreezingLevelParam = "zprfr0hs"

// sampleEvery is the spacing of freezing level samples, in local hours.
const sampleEvery = 3

// FreezingLevelSample is the freezing level at one time.
type FreezingLevelSample struct {
	Time      string  `json:"time"` // RFC 3339, local time
	AltitudeM float64 `json:"altitude_m"`
}

// FreezingLevelDay is the freezing level over one local day: its range over
// the whole day, and samples every 3 hours from now on.
type FreezingLevelDay struct {
	Date    string                `json:"date"`
	MinM    float64               `json:"min_m"`
	MaxM    float64               `json:"max_m"`
	Samples []FreezingLevelSample `json:"samples"`
}

// BuildFreezingLevel groups hourly freezing level values (sorted by time)
// into local days, from the day of now on, for up to days days. Days without
// values are left out.
func BuildFreezingLevel(values []Value, now time.Time, loc *time.Location, days int) []FreezingLevelDay {
	now = now.In(loc)
	first := now.Format(dateLayout)
	// Build the last date from the calendar, at noon: adding 24-hour
	// durations would drift on daylight-saving days.
	last := time.Date(now.Year(), now.Month(), now.Day()+days-1, 12, 0, 0, 0, loc).Format(dateLayout)
	sampleFrom := now.Truncate(time.Hour)

	var out []FreezingLevelDay
	for _, v := range values {
		t := v.Time.In(loc)
		date := t.Format(dateLayout)
		if date < first || date > last {
			continue
		}

		if len(out) == 0 || out[len(out)-1].Date != date {
			out = append(out, FreezingLevelDay{Date: date, MinM: v.V, MaxM: v.V})
		}
		day := &out[len(out)-1]
		day.MinM = min(day.MinM, v.V)
		day.MaxM = max(day.MaxM, v.V)

		if !t.Before(sampleFrom) && t.Hour()%sampleEvery == 0 && t.Minute() == 0 {
			day.Samples = append(day.Samples, FreezingLevelSample{
				Time:      t.Format(time.RFC3339),
				AltitudeM: v.V,
			})
		}
	}
	return out
}
