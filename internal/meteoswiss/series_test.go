package meteoswiss

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseSeries(t *testing.T) {
	f, err := os.Open("testdata/tre200px.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	param, series, err := ParseSeries(f)
	if err != nil {
		t.Fatalf("ParseSeries: %v", err)
	}
	if param != "tre200px" {
		t.Errorf("param = %q, want tre200px", param)
	}

	fluntern := series[PointKey{Station, 71}]
	if len(fluntern) != 3 {
		t.Fatalf("station 71: got %d values, want 3", len(fluntern))
	}
	if want := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC); !fluntern[0].Time.Equal(want) {
		t.Errorf("first time = %v, want %v", fluntern[0].Time, want)
	}
	if fluntern[2].V != -1.5 {
		t.Errorf("last value = %v, want -1.5", fluntern[2].V)
	}

	if got := len(series[PointKey{PostalCode, 800100}]); got != 2 {
		t.Errorf("postal code 800100 (one empty cell): got %d values, want 2", got)
	}
	if got := len(series[PointKey{Station, 270}]); got != 2 {
		t.Errorf("station 270 (one '-' cell): got %d values, want 2", got)
	}
}

func TestParseSeriesBadHeader(t *testing.T) {
	csv := "point_id;point_type_id;Datum;tre200px\n71;1;202612040000;5.1\n"
	if _, _, err := ParseSeries(strings.NewReader(csv)); err == nil {
		t.Error("want an error for a header without the Date column")
	}
}

func TestParseSeriesSkipsNonFinite(t *testing.T) {
	csv := "point_id;point_type_id;Date;tre200px\n" +
		"71;1;202612040000;NaN\n" +
		"71;1;202612050000;+Inf\n" +
		"71;1;202612060000;3.5\n"

	_, series, err := ParseSeries(strings.NewReader(csv))
	if err != nil {
		t.Fatalf("ParseSeries: %v", err)
	}
	if got := series[PointKey{Station, 71}]; len(got) != 1 || got[0].V != 3.5 {
		t.Errorf("got %+v, want only the 3.5 value (NaN and Inf are not numbers)", got)
	}
}

func TestParseSeriesWithoutValues(t *testing.T) {
	csv := "point_id;point_type_id;Date;tre200px\n" +
		"71;1;202612040000;3,5\n" + // a decimal comma: the format changed
		"71;1;202612050000;-\n"

	if _, _, err := ParseSeries(strings.NewReader(csv)); err == nil {
		t.Error("want an error when no row has a value: the file format may have changed")
	}
}
