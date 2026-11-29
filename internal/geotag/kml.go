package geotag

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type kmlDocument struct {
	XMLName     xml.Name       `xml:"kml"`
	Name        string         `xml:"name"`
	Description string         `xml:"description"`
	Placemarks  []kmlPlacemark `xml:"Placemark"`
	Folders     []kmlContainer `xml:"Folder"`
	Document    *kmlContainer  `xml:"Document"`
}

type kmlContainer struct {
	Name        string         `xml:"name"`
	Description string         `xml:"description"`
	Placemarks  []kmlPlacemark `xml:"Placemark"`
	Folders     []kmlContainer `xml:"Folder"`
}

type kmlPlacemark struct {
	Name            string             `xml:"name"`
	Description     string             `xml:"description"`
	LineStrings     []kmlLineString    `xml:"LineString"`
	Tracks          []kmlTrack         `xml:"Track"`
	MultiGeometries []kmlMultiGeometry `xml:"MultiGeometry"`
	MultiTracks     []kmlMultiTrack    `xml:"MultiTrack"`
}

type kmlLineString struct {
	Coordinates string `xml:"coordinates"`
}

type kmlTrack struct {
	Whens       []string `xml:"when"`
	Coordinates []string `xml:"coord"`
}

type kmlMultiGeometry struct {
	LineStrings     []kmlLineString    `xml:"LineString"`
	Tracks          []kmlTrack         `xml:"Track"`
	MultiGeometries []kmlMultiGeometry `xml:"MultiGeometry"`
}

type kmlMultiTrack struct {
	Tracks []kmlTrack `xml:"Track"`
}

// ParseKML parses KML LineString and gx:Track geometries.
func ParseKML(content []byte, filename, path string) (*Track, error) {
	var document kmlDocument
	if err := xml.NewDecoder(bytes.NewReader(trimUTF8BOM(content))).Decode(&document); err != nil {
		return nil, fmt.Errorf("unable to parse KML: %w", err)
	}
	if document.XMLName.Local != "kml" {
		return nil, fmt.Errorf("not a KML document (root element %q)", document.XMLName.Local)
	}

	track := &Track{
		ID:          TrackID(content),
		Filename:    filename,
		Path:        path,
		Name:        strings.TrimSpace(document.Name),
		Description: strings.TrimSpace(document.Description),
	}

	firstPlacemarkName := ""
	firstPlacemarkDescription := ""
	addPlacemark := func(placemark kmlPlacemark) {
		if firstPlacemarkName == "" {
			firstPlacemarkName = strings.TrimSpace(placemark.Name)
		}
		if firstPlacemarkDescription == "" {
			firstPlacemarkDescription = strings.TrimSpace(placemark.Description)
		}
		appendKMLPlacemarkSegments(&track.Segments, placemark)
	}

	for _, placemark := range document.Placemarks {
		addPlacemark(placemark)
	}
	for _, folder := range document.Folders {
		walkKMLContainer(folder, addPlacemark)
	}
	if document.Document != nil {
		if track.Name == "" {
			track.Name = strings.TrimSpace(document.Document.Name)
		}
		if track.Description == "" {
			track.Description = strings.TrimSpace(document.Document.Description)
		}
		for _, placemark := range document.Document.Placemarks {
			addPlacemark(placemark)
		}
		for _, folder := range document.Document.Folders {
			walkKMLContainer(folder, addPlacemark)
		}
	}

	if track.Name == "" {
		track.Name = firstPlacemarkName
	}
	if track.Description == "" {
		track.Description = firstPlacemarkDescription
	}

	finalizeTrack(track)
	if track.PointCount == 0 {
		return nil, fmt.Errorf("KML contains no valid track points")
	}
	return track, nil
}

func walkKMLContainer(container kmlContainer, add func(kmlPlacemark)) {
	for _, placemark := range container.Placemarks {
		add(placemark)
	}
	for _, folder := range container.Folders {
		walkKMLContainer(folder, add)
	}
}

func appendKMLPlacemarkSegments(segments *[]Segment, placemark kmlPlacemark) {
	for _, line := range placemark.LineStrings {
		if segment, ok := parseKMLLineString(line); ok {
			*segments = append(*segments, segment)
		}
	}
	for _, gxTrack := range placemark.Tracks {
		if segment, ok := parseKMLTrack(gxTrack); ok {
			*segments = append(*segments, segment)
		}
	}
	for _, multi := range placemark.MultiGeometries {
		appendKMLMultiGeometrySegments(segments, multi)
	}
	for _, multi := range placemark.MultiTracks {
		for _, gxTrack := range multi.Tracks {
			if segment, ok := parseKMLTrack(gxTrack); ok {
				*segments = append(*segments, segment)
			}
		}
	}
}

func appendKMLMultiGeometrySegments(segments *[]Segment, multi kmlMultiGeometry) {
	for _, line := range multi.LineStrings {
		if segment, ok := parseKMLLineString(line); ok {
			*segments = append(*segments, segment)
		}
	}
	for _, gxTrack := range multi.Tracks {
		if segment, ok := parseKMLTrack(gxTrack); ok {
			*segments = append(*segments, segment)
		}
	}
	for _, nested := range multi.MultiGeometries {
		appendKMLMultiGeometrySegments(segments, nested)
	}
}

func parseKMLLineString(line kmlLineString) (Segment, bool) {
	points := parseKMLCoordinates(line.Coordinates)
	if len(points) == 0 {
		return Segment{}, false
	}
	return Segment{Points: points}, true
}

func parseKMLCoordinates(value string) []Point {
	points := make([]Point, 0)
	for _, tuple := range strings.Fields(value) {
		parts := strings.Split(tuple, ",")
		if len(parts) < 2 {
			continue
		}
		lat, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err != nil {
			continue
		}
		lng, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		if err != nil {
			continue
		}
		point, ok := newTrackPoint(lat, lng)
		if !ok {
			continue
		}
		if len(parts) >= 3 {
			if elevation, err := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64); err == nil && !math.IsNaN(elevation) {
				point.Elevation = elevation
				point.HasElevation = true
			}
		}
		points = append(points, point)
	}
	return points
}

func parseKMLTrack(track kmlTrack) (Segment, bool) {
	points := make([]Point, 0, len(track.Coordinates))
	for i, coordinate := range track.Coordinates {
		parts := strings.Fields(coordinate)
		if len(parts) < 2 {
			continue
		}
		lng, err := strconv.ParseFloat(parts[0], 64)
		if err != nil {
			continue
		}
		lat, err := strconv.ParseFloat(parts[1], 64)
		if err != nil {
			continue
		}
		point, ok := newTrackPoint(lat, lng)
		if !ok {
			continue
		}
		if len(parts) >= 3 {
			if elevation, err := strconv.ParseFloat(parts[2], 64); err == nil && !math.IsNaN(elevation) {
				point.Elevation = elevation
				point.HasElevation = true
			}
		}
		if i < len(track.Whens) {
			if at, ok := parseGPXTime(strings.TrimSpace(track.Whens[i])); ok {
				point.Time = at
				point.HasTime = true
			}
		}
		points = append(points, point)
	}
	if len(points) == 0 {
		return Segment{}, false
	}
	return Segment{Points: points}, true
}

func newTrackPoint(lat, lng float64) (Point, bool) {
	if math.IsNaN(lat) || math.IsNaN(lng) || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return Point{}, false
	}
	return Point{Latitude: lat, Longitude: lng}, true
}

func trimUTF8BOM(content []byte) []byte {
	return bytes.TrimPrefix(content, []byte{0xEF, 0xBB, 0xBF})
}
