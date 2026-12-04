package meteoswiss

import (
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"time"
)

// Value is one forecast value of a parameter at a time (UTC).
type Value struct {
	Time time.Time
	V    float64
}

// Series holds the values of one parameter for every forecast point, each
// point's values sorted by time.
type Series map[PointKey][]Value

// timestampLayout is the MeteoSwiss timestamp format, e.g. 202612041500.
const timestampLayout = "200601021504"

// ParseSeries reads a MeteoSwiss value file (one parameter, all forecast
// points): header point_id;point_type_id;Date;<param>, ISO-8859-1, UTC
// timestamps. A missing or non-numeric value skips its row: absent data is
// never read as 0. A file without any value is an error.
func ParseSeries(r io.Reader) (param string, s Series, err error) {
	cr := newCSVReader(r)

	header, err := cr.Read()
	if err != nil {
		return "", nil, fmt.Errorf("read value header: %w", err)
	}
	if len(header) != 4 || header[0] != "point_id" || header[1] != "point_type_id" || header[2] != "Date" {
		return "", nil, fmt.Errorf("unexpected value header %q", header)
	}
	param = header[3]

	s = Series{}
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", nil, fmt.Errorf("read %s values: %w", param, err)
		}

		v, err := strconv.ParseFloat(rec[3], 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			continue // missing value: "", "-", or not a finite number
		}
		key, t, err := parseRowKey(rec)
		if err != nil {
			return "", nil, fmt.Errorf("%s line %d: %w", param, lineOf(cr), err)
		}
		s[key] = append(s[key], Value{Time: t, V: v})
	}

	if len(s) == 0 {
		// Every row lacked a value: more likely a format change than a forecast
		// without data. Failing lets the cache keep serving older data.
		return "", nil, fmt.Errorf("%s: no values in file", param)
	}
	for _, values := range s {
		slices.SortFunc(values, func(a, b Value) int { return a.Time.Compare(b.Time) })
	}
	return param, s, nil
}

func parseRowKey(rec []string) (PointKey, time.Time, error) {
	id, err := strconv.Atoi(rec[0])
	if err != nil {
		return PointKey{}, time.Time{}, fmt.Errorf("point_id: %w", err)
	}
	typ, err := strconv.Atoi(rec[1])
	if err != nil {
		return PointKey{}, time.Time{}, fmt.Errorf("point_type_id: %w", err)
	}
	t, err := time.ParseInLocation(timestampLayout, rec[2], time.UTC)
	if err != nil {
		return PointKey{}, time.Time{}, fmt.Errorf("date: %w", err)
	}
	return PointKey{Type: PointType(typ), ID: id}, t, nil
}
