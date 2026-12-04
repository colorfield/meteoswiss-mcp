package meteoswiss

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"

	"golang.org/x/text/encoding/charmap"
)

// PointType is the kind of forecast point, as numbered by MeteoSwiss.
type PointType int

// Point types used by MeteoSwiss in the point_type_id column.
const (
	Station         PointType = 1
	PostalCode      PointType = 2
	PointOfInterest PointType = 3
)

// String returns the name used in tool output, e.g. "postal_code".
func (t PointType) String() string {
	switch t {
	case Station:
		return "station"
	case PostalCode:
		return "postal_code"
	case PointOfInterest:
		return "point_of_interest"
	default:
		return fmt.Sprintf("unknown_%d", int(t))
	}
}

// known reports whether t is one of the point types this package knows.
func (t PointType) known() bool {
	return t == Station || t == PostalCode || t == PointOfInterest
}

// MarshalText makes JSON encode a PointType as its name instead of a number.
func (t PointType) MarshalText() ([]byte, error) {
	return []byte(t.String()), nil
}

// PointKey identifies a forecast point: a point id is only unique within its
// point type.
type PointKey struct {
	Type PointType
	ID   int
}

// Point is a forecast point: a place MeteoSwiss publishes a local forecast for.
type Point struct {
	ID          int       `json:"id"`
	Type        PointType `json:"type"`
	Name        string    `json:"name"`
	PostalCode  string    `json:"postal_code,omitempty"`
	StationAbbr string    `json:"station_abbr,omitempty"`
	AltitudeM   float64   `json:"altitude_m"`
	Lat         float64   `json:"lat"`
	Lon         float64   `json:"lon"`
}

// Key returns the point's identity.
func (p Point) Key() PointKey {
	return PointKey{Type: p.Type, ID: p.ID}
}

// Columns of the points file that ParsePoints reads.
var pointColumns = []string{
	"point_id", "point_type_id", "station_abbr", "postal_code", "point_name",
	"point_height_masl", "point_coordinates_wgs84_lat", "point_coordinates_wgs84_lon",
}

// ParsePoints reads the MeteoSwiss points file
// (ogd-local-forecasting_meta_point.csv): semicolon-separated, ISO-8859-1.
// Duplicate rows are dropped, keeping the first. Points of a type this
// package does not know are skipped: tool output declares the known types.
func ParsePoints(r io.Reader) ([]Point, error) {
	cr := newCSVReader(r)

	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("read points header: %w", err)
	}
	col, err := columnIndex(header, pointColumns)
	if err != nil {
		return nil, fmt.Errorf("points header: %w", err)
	}

	var points []Point
	seen := map[PointKey]bool{}
	unknown := 0
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read points: %w", err)
		}

		p, err := parsePoint(rec, col)
		if err != nil {
			return nil, fmt.Errorf("points line %d: %w", lineOf(cr), err)
		}
		if !p.Type.known() {
			unknown++
			continue
		}
		if seen[p.Key()] {
			continue
		}
		seen[p.Key()] = true
		points = append(points, p)
	}
	if unknown > 0 {
		slog.Warn("skipped forecast points of an unknown type", "count", unknown)
	}
	return points, nil
}

func parsePoint(rec []string, col map[string]int) (Point, error) {
	id, err := strconv.Atoi(rec[col["point_id"]])
	if err != nil {
		return Point{}, fmt.Errorf("point_id: %w", err)
	}
	typ, err := strconv.Atoi(rec[col["point_type_id"]])
	if err != nil {
		return Point{}, fmt.Errorf("point_type_id: %w", err)
	}
	// Altitude and coordinates are informative: a malformed value becomes 0
	// rather than dropping the whole point.
	alt, _ := strconv.ParseFloat(rec[col["point_height_masl"]], 64)
	lat, _ := strconv.ParseFloat(rec[col["point_coordinates_wgs84_lat"]], 64)
	lon, _ := strconv.ParseFloat(rec[col["point_coordinates_wgs84_lon"]], 64)

	return Point{
		ID:          id,
		Type:        PointType(typ),
		Name:        rec[col["point_name"]],
		PostalCode:  rec[col["postal_code"]],
		StationAbbr: rec[col["station_abbr"]],
		AltitudeM:   alt,
		Lat:         lat,
		Lon:         lon,
	}, nil
}

// newCSVReader returns a reader for MeteoSwiss CSV files: ISO-8859-1 encoded,
// semicolon-separated.
func newCSVReader(r io.Reader) *csv.Reader {
	cr := csv.NewReader(charmap.ISO8859_1.NewDecoder().Reader(r))
	cr.Comma = ';'
	cr.ReuseRecord = true // fewer allocations on the 33 MB hourly files
	return cr
}

// columnIndex maps each wanted column name to its position in header.
func columnIndex(header, wanted []string) (map[string]int, error) {
	idx := make(map[string]int, len(header))
	for i, name := range header {
		idx[name] = i
	}
	col := make(map[string]int, len(wanted))
	for _, name := range wanted {
		i, ok := idx[name]
		if !ok {
			return nil, fmt.Errorf("missing column %q", name)
		}
		col[name] = i
	}
	return col, nil
}

func lineOf(cr *csv.Reader) int {
	line, _ := cr.FieldPos(0)
	return line
}
