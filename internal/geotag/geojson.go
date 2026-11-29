package geotag

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

type geoJSONDocument struct {
	Type        string                     `json:"type"`
	Name        string                     `json:"name"`
	Properties  map[string]json.RawMessage `json:"properties"`
	Features    []geoJSONFeature           `json:"features"`
	Geometry    json.RawMessage            `json:"geometry"`
	Coordinates json.RawMessage            `json:"coordinates"`
	Geometries  []json.RawMessage          `json:"geometries"`
}

type geoJSONFeature struct {
	Type       string                     `json:"type"`
	Properties map[string]json.RawMessage `json:"properties"`
	Geometry   json.RawMessage            `json:"geometry"`
}

type geoJSONGeometry struct {
	Type        string            `json:"type"`
	Coordinates json.RawMessage   `json:"coordinates"`
	Geometries  []json.RawMessage `json:"geometries"`
}

// ParseGeoJSON parses LineString/MultiLineString tracks. Times are read from
// common GeoJSON track properties such as
// properties.coordinateProperties.times or properties.times when present.
func ParseGeoJSON(content []byte, filename, path string) (*Track, error) {
	var document geoJSONDocument
	if err := json.Unmarshal(content, &document); err != nil {
		return nil, fmt.Errorf("unable to parse GeoJSON: %w", err)
	}

	track := &Track{
		ID:          TrackID(content),
		Filename:    filename,
		Path:        path,
		Name:        strings.TrimSpace(document.Name),
		Description: geoJSONDescription(document.Properties),
	}
	if track.Name == "" {
		track.Name = geoJSONName(document.Properties)
	}

	firstFeatureName := ""
	firstFeatureDescription := ""
	addFeature := func(feature geoJSONFeature) error {
		if firstFeatureName == "" {
			firstFeatureName = geoJSONName(feature.Properties)
		}
		if firstFeatureDescription == "" {
			firstFeatureDescription = geoJSONDescription(feature.Properties)
		}
		if len(feature.Geometry) == 0 || string(feature.Geometry) == "null" {
			return nil
		}
		return appendGeoJSONGeometry(&track.Segments, feature.Geometry, feature.Properties)
	}

	documentType := strings.ToLower(document.Type)
	switch documentType {
	case "featurecollection":
		for _, feature := range document.Features {
			if err := addFeature(feature); err != nil {
				return nil, err
			}
		}
	case "feature":
		feature := geoJSONFeature{
			Type:       document.Type,
			Properties: document.Properties,
			Geometry:   document.Geometry,
		}
		if err := addFeature(feature); err != nil {
			return nil, err
		}
	case "geometrycollection", "linestring", "multilinestring", "point", "multipoint", "polygon", "multipolygon":
		geometry, err := json.Marshal(geoJSONGeometry{
			Type:        document.Type,
			Coordinates: document.Coordinates,
			Geometries:  document.Geometries,
		})
		if err != nil {
			return nil, err
		}
		if err := appendGeoJSONGeometry(&track.Segments, geometry, document.Properties); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported GeoJSON type %q", document.Type)
	}

	if track.Name == "" {
		track.Name = firstFeatureName
	}
	if track.Description == "" {
		track.Description = firstFeatureDescription
	}

	finalizeTrack(track)
	if track.PointCount == 0 {
		return nil, fmt.Errorf("GeoJSON contains no valid track points")
	}
	return track, nil
}

func appendGeoJSONGeometry(segments *[]Segment, raw json.RawMessage, properties map[string]json.RawMessage) error {
	var geometry geoJSONGeometry
	if err := json.Unmarshal(raw, &geometry); err != nil {
		return fmt.Errorf("unable to parse GeoJSON geometry: %w", err)
	}
	flatTimes, nestedTimes, _ := geoJSONTimes(properties)

	switch strings.ToLower(geometry.Type) {
	case "linestring":
		var coordinates [][]float64
		if err := json.Unmarshal(geometry.Coordinates, &coordinates); err != nil {
			return fmt.Errorf("unable to parse GeoJSON LineString: %w", err)
		}
		times := flatTimes
		if len(nestedTimes) > 0 {
			times = nestedTimes[0]
		}
		if segment := geoJSONSegment(coordinates, times); len(segment.Points) > 0 {
			*segments = append(*segments, segment)
		}
	case "multilinestring":
		var lines [][][]float64
		if err := json.Unmarshal(geometry.Coordinates, &lines); err != nil {
			return fmt.Errorf("unable to parse GeoJSON MultiLineString: %w", err)
		}
		offset := 0
		for i, coordinates := range lines {
			var times []time.Time
			if len(nestedTimes) > i {
				times = nestedTimes[i]
			} else if len(flatTimes) > 0 {
				end := offset + len(coordinates)
				if end > len(flatTimes) {
					end = len(flatTimes)
				}
				if offset < end {
					times = flatTimes[offset:end]
				}
				offset = end
			}
			if segment := geoJSONSegment(coordinates, times); len(segment.Points) > 0 {
				*segments = append(*segments, segment)
			}
		}
	case "point":
		var coordinate []float64
		if err := json.Unmarshal(geometry.Coordinates, &coordinate); err != nil {
			return fmt.Errorf("unable to parse GeoJSON Point: %w", err)
		}
		var at time.Time
		if len(flatTimes) > 0 {
			at = flatTimes[0]
		}
		if point, ok := geoJSONPoint(coordinate, at); ok {
			*segments = append(*segments, Segment{Points: []Point{point}})
		}
	case "geometrycollection":
		for _, nested := range geometry.Geometries {
			if err := appendGeoJSONGeometry(segments, nested, properties); err != nil {
				return err
			}
		}
	}
	return nil
}

func geoJSONSegment(coordinates [][]float64, times []time.Time) Segment {
	points := make([]Point, 0, len(coordinates))
	for i, coordinate := range coordinates {
		var at time.Time
		if i < len(times) {
			at = times[i]
		}
		if point, ok := geoJSONPoint(coordinate, at); ok {
			points = append(points, point)
		}
	}
	return Segment{Points: points}
}

func geoJSONPoint(coordinate []float64, at time.Time) (Point, bool) {
	if len(coordinate) < 2 {
		return Point{}, false
	}
	point, ok := newTrackPoint(coordinate[1], coordinate[0])
	if !ok {
		return Point{}, false
	}
	if len(coordinate) >= 3 && !math.IsNaN(coordinate[2]) {
		point.Elevation = coordinate[2]
		point.HasElevation = true
	}
	if !at.IsZero() {
		point.Time = at
		point.HasTime = true
	}
	return point, true
}

func geoJSONTimes(properties map[string]json.RawMessage) ([]time.Time, [][]time.Time, bool) {
	if properties == nil {
		return nil, nil, false
	}

	if raw, ok := properties["coordinateProperties"]; ok {
		var coordinateProperties map[string]json.RawMessage
		if json.Unmarshal(raw, &coordinateProperties) == nil {
			if flat, nested, ok := geoJSONTimesRaw(coordinateProperties); ok {
				return flat, nested, true
			}
		}
	}
	return geoJSONTimesRaw(properties)
}

func geoJSONTimesRaw(properties map[string]json.RawMessage) ([]time.Time, [][]time.Time, bool) {
	for _, key := range []string{"times", "timestamps"} {
		raw, ok := properties[key]
		if !ok {
			continue
		}
		if flat, nested, ok := decodeGeoJSONTimes(raw); ok {
			return flat, nested, true
		}
	}
	return nil, nil, false
}

func decodeGeoJSONTimes(raw json.RawMessage) ([]time.Time, [][]time.Time, bool) {
	var nestedRaw [][]json.RawMessage
	if err := json.Unmarshal(raw, &nestedRaw); err == nil && len(nestedRaw) > 0 {
		nested := make([][]time.Time, len(nestedRaw))
		for i, values := range nestedRaw {
			nested[i] = parseGeoJSONTimes(values)
		}
		return nil, nested, true
	}

	var flatRaw []json.RawMessage
	if err := json.Unmarshal(raw, &flatRaw); err == nil && len(flatRaw) > 0 {
		return parseGeoJSONTimes(flatRaw), nil, true
	}
	return nil, nil, false
}

func parseGeoJSONTimes(values []json.RawMessage) []time.Time {
	times := make([]time.Time, 0, len(values))
	for _, value := range values {
		if at, ok := parseGeoJSONTime(value); ok {
			times = append(times, at)
		} else {
			times = append(times, time.Time{})
		}
	}
	return times
}

func parseGeoJSONTime(raw json.RawMessage) (time.Time, bool) {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		text = strings.TrimSpace(text)
		if at, ok := parseGPXTime(text); ok {
			return at, true
		}
		if seconds, err := strconv.ParseFloat(text, 64); err == nil {
			return timeFromGeoJSONNumber(seconds), true
		}
		return time.Time{}, false
	}

	var number float64
	if err := json.Unmarshal(raw, &number); err == nil && !math.IsNaN(number) {
		return timeFromGeoJSONNumber(number), true
	}
	return time.Time{}, false
}

func timeFromGeoJSONNumber(value float64) time.Time {
	// Heuristic for seconds, milliseconds, microseconds, or nanoseconds.
	switch {
	case math.Abs(value) < 1e11:
		seconds := int64(value)
		nanoseconds := int64((value - float64(seconds)) * 1e9)
		return time.Unix(seconds, nanoseconds).UTC()
	case math.Abs(value) < 1e14:
		return time.UnixMilli(int64(value)).UTC()
	case math.Abs(value) < 1e17:
		return time.UnixMicro(int64(value)).UTC()
	default:
		return time.Unix(0, int64(value)).UTC()
	}
}

func geoJSONName(properties map[string]json.RawMessage) string {
	for _, key := range []string{"name", "title"} {
		if value := geoJSONString(properties, key); value != "" {
			return value
		}
	}
	return ""
}

func geoJSONDescription(properties map[string]json.RawMessage) string {
	for _, key := range []string{"description", "desc"} {
		if value := geoJSONString(properties, key); value != "" {
			return value
		}
	}
	return ""
}

func geoJSONString(properties map[string]json.RawMessage, key string) string {
	if properties == nil {
		return ""
	}
	raw, ok := properties[key]
	if !ok {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return strings.TrimSpace(value)
}
