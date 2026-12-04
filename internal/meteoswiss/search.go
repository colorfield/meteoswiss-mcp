package meteoswiss

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// DefaultSearchLimit is the number of points Search returns when limit <= 0.
const DefaultSearchLimit = 10

// Search finds the forecast points matching query: a place name, a 4-digit
// postal code or a station code such as LSN. Matching ignores case, accents,
// punctuation and spacing (see normalize):
//
//   - a 4-digit query matches the points of that postal code;
//   - otherwise points whose name equals the query, if there are any;
//   - otherwise the station with that station code, if there is one;
//   - otherwise points whose name contains the query.
//
// Results are ordered postal codes first, then stations, then points of
// interest, then by name and id, and cut to limit (DefaultSearchLimit when
// limit <= 0).
func Search(points []Point, query string, limit int) []Point {
	if limit <= 0 {
		limit = DefaultSearchLimit
	}
	q := normalize(query)
	if q == "" {
		return nil
	}

	var found []Point
	if isPostalCode(q) {
		found = filter(points, func(p Point) bool { return p.PostalCode == q })
	} else {
		found = filter(points, func(p Point) bool { return normalize(p.Name) == q })
		if len(found) == 0 {
			found = filter(points, func(p Point) bool { return p.StationAbbr != "" && normalize(p.StationAbbr) == q })
		}
		if len(found) == 0 {
			found = filter(points, func(p Point) bool { return strings.Contains(normalize(p.Name), q) })
		}
	}

	slices.SortFunc(found, comparePoints)
	if len(found) > limit {
		found = found[:limit]
	}
	return found
}

// Resolve returns the single forecast point matching query, or, when several
// match, the candidates to choose from. Both are empty when nothing matches.
func Resolve(points []Point, query string, limit int) (match *Point, candidates []Point) {
	found := Search(points, query, limit)
	if len(found) == 1 {
		return &found[0], nil
	}
	return nil, found
}

// normalize folds a name for comparison: case, accents, punctuation and
// spacing are ignored, so "  St. Moritz" and "st moritz" are equal, as are
// "La Chaux-de-Fonds" and "la chaux de fonds".
func normalize(s string) string {
	// A transform.Transformer keeps state, so build one per call: Search may
	// run concurrently.
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, err := transform.String(t, s)
	if err != nil {
		folded = s
	}
	folded = strings.Map(func(r rune) rune {
		if unicode.IsPunct(r) || unicode.IsSymbol(r) {
			return ' '
		}
		return unicode.ToLower(r)
	}, folded)
	return strings.Join(strings.Fields(folded), " ")
}

func isPostalCode(q string) bool {
	if len(q) != 4 {
		return false
	}
	for _, r := range q {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func filter(points []Point, keep func(Point) bool) []Point {
	var out []Point
	for _, p := range points {
		if keep(p) {
			out = append(out, p)
		}
	}
	return out
}

// typeRank orders point types in search results.
var typeRank = map[PointType]int{PostalCode: 0, Station: 1, PointOfInterest: 2}

func comparePoints(a, b Point) int {
	return cmp.Or(
		cmp.Compare(typeRank[a.Type], typeRank[b.Type]),
		cmp.Compare(a.Name, b.Name),
		cmp.Compare(a.ID, b.ID),
	)
}
