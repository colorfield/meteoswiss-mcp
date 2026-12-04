package meteoswiss

import (
	"slices"
	"testing"
)

func keysOf(points []Point) []PointKey {
	keys := make([]PointKey, len(points))
	for i, p := range points {
		keys[i] = p.Key()
	}
	return keys
}

func TestSearch(t *testing.T) {
	points := loadFixturePoints(t)

	tests := []struct {
		name  string
		query string
		limit int
		check func(t *testing.T, got []Point)
	}{
		{
			name:  "postal code",
			query: "8001",
			check: func(t *testing.T, got []Point) {
				want := []PointKey{{PostalCode, 800100}}
				if !slices.Equal(keysOf(got), want) {
					t.Errorf("got %v, want %v", keysOf(got), want)
				}
			},
		},
		{
			name:  "postal code with several points",
			query: "1000",
			check: func(t *testing.T, got []Point) {
				want := []PointKey{{PostalCode, 100025}, {PostalCode, 100026}, {PostalCode, 100027}}
				if !slices.Equal(keysOf(got), want) {
					t.Errorf("got %v, want %v", keysOf(got), want)
				}
			},
		},
		{
			name:  "accent and case folding",
			query: "  zurich ",
			check: func(t *testing.T, got []Point) {
				if len(got) == 0 || got[0].Key() != (PointKey{PostalCode, 800100}) {
					t.Errorf("first result: got %v, want postal code 800100 first", keysOf(got))
				}
			},
		},
		{
			name:  "exact name wins over substring",
			query: "Lausanne",
			check: func(t *testing.T, got []Point) {
				if len(got) == 0 {
					t.Fatal("no result")
				}
				for _, p := range got {
					if p.Name != "Lausanne" {
						t.Errorf("got %q, want only points named exactly Lausanne", p.Name)
					}
				}
			},
		},
		{
			name:  "station code",
			query: "lsn",
			check: func(t *testing.T, got []Point) {
				want := []PointKey{{Station, 270}}
				if !slices.Equal(keysOf(got), want) {
					t.Errorf("got %v, want %v", keysOf(got), want)
				}
			},
		},
		{
			name:  "substring",
			query: "Fluntern",
			check: func(t *testing.T, got []Point) {
				want := []PointKey{{Station, 71}}
				if !slices.Equal(keysOf(got), want) {
					t.Errorf("got %v, want %v", keysOf(got), want)
				}
			},
		},
		{
			name:  "limit",
			query: "z",
			limit: 2,
			check: func(t *testing.T, got []Point) {
				if len(got) != 2 {
					t.Errorf("got %d results, want 2", len(got))
				}
			},
		},
		{
			name:  "no match",
			query: "Atlantis",
			check: func(t *testing.T, got []Point) {
				if len(got) != 0 {
					t.Errorf("got %v, want none", keysOf(got))
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.check(t, Search(points, tt.query, tt.limit))
		})
	}
}

func TestSearchAccentedInput(t *testing.T) {
	points := loadFixturePoints(t)

	upper := keysOf(Search(points, "GENÈVE", 0))
	plain := keysOf(Search(points, "Geneve", 0))
	if len(upper) == 0 {
		t.Fatal("GENÈVE: no result")
	}
	if !slices.Equal(upper, plain) {
		t.Errorf("GENÈVE gives %v, Geneve gives %v; want the same", upper, plain)
	}
}

func TestResolve(t *testing.T) {
	points := loadFixturePoints(t)

	match, candidates := Resolve(points, "8001", 0)
	if match == nil || match.Key() != (PointKey{PostalCode, 800100}) || len(candidates) != 0 {
		t.Errorf("8001: got match %v, candidates %v; want 800100 and no candidates", match, keysOf(candidates))
	}

	match, candidates = Resolve(points, "Lausanne", 0)
	if match != nil || len(candidates) < 2 {
		t.Errorf("Lausanne: got match %v, %d candidates; want no match and several candidates", match, len(candidates))
	}

	match, candidates = Resolve(points, "Atlantis", 0)
	if match != nil || len(candidates) != 0 {
		t.Errorf("Atlantis: got match %v, candidates %v; want neither", match, keysOf(candidates))
	}
}

func TestNormalizeIgnoresPunctuation(t *testing.T) {
	pairs := [][2]string{
		{"St Moritz", "St. Moritz"},
		{"la chaux de fonds", "La Chaux-de-Fonds"},
		{"l'Abbaye", "L’Abbaye"},
		{"Zurich Fluntern", "Zürich / Fluntern"},
		{"  Bad   Ragaz ", "Bad Ragaz"},
	}
	for _, p := range pairs {
		if a, b := normalize(p[0]), normalize(p[1]); a != b {
			t.Errorf("normalize(%q) = %q, normalize(%q) = %q; want equal", p[0], a, p[1], b)
		}
	}
}
