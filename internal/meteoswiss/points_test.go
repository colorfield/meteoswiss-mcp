package meteoswiss

import (
	"encoding/json"
	"os"
	"testing"
)

// loadFixturePoints parses testdata/points.csv, a small ISO-8859-1 extract of
// the MeteoSwiss points file.
func loadFixturePoints(t *testing.T) []Point {
	t.Helper()
	f, err := os.Open("testdata/points.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	points, err := ParsePoints(f)
	if err != nil {
		t.Fatalf("ParsePoints: %v", err)
	}
	return points
}

func findPoint(t *testing.T, points []Point, key PointKey) Point {
	t.Helper()
	for _, p := range points {
		if p.Key() == key {
			return p
		}
	}
	t.Fatalf("point %+v not found", key)
	return Point{}
}

func TestParsePoints(t *testing.T) {
	points := loadFixturePoints(t)

	zurich := findPoint(t, points, PointKey{Type: PostalCode, ID: 800100})
	if zurich.Name != "Zürich" {
		t.Errorf("Name = %q, want %q (ISO-8859-1 must be decoded)", zurich.Name, "Zürich")
	}
	if zurich.PostalCode != "8001" {
		t.Errorf("PostalCode = %q, want 8001", zurich.PostalCode)
	}
	if zurich.AltitudeM != 409 {
		t.Errorf("AltitudeM = %v, want 409", zurich.AltitudeM)
	}
	if zurich.Lat != 47.372289 {
		t.Errorf("Lat = %v, want 47.372289", zurich.Lat)
	}

	fluntern := findPoint(t, points, PointKey{Type: Station, ID: 71})
	if fluntern.StationAbbr != "SMA" {
		t.Errorf("StationAbbr = %q, want SMA", fluntern.StationAbbr)
	}
	if fluntern.Name != "Zürich / Fluntern" {
		t.Errorf("Name = %q, want %q", fluntern.Name, "Zürich / Fluntern")
	}

	seen := map[PointKey]bool{}
	for _, p := range points {
		if seen[p.Key()] {
			t.Errorf("duplicate point %+v", p.Key())
		}
		seen[p.Key()] = true
	}
}

func TestPointTypeMarshalText(t *testing.T) {
	got, err := json.Marshal(PointOfInterest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `"point_of_interest"` {
		t.Errorf("json.Marshal(PointOfInterest) = %s, want \"point_of_interest\"", got)
	}
}
