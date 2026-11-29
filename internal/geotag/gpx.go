package geotag

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Point is a single track point.
type Point struct {
	Time         time.Time
	HasTime      bool
	Latitude     float64
	Longitude    float64
	Elevation    float64
	HasElevation bool
}

// Segment is a contiguous sequence of track points. Segments are never
// interpolated across, since a gap between them usually means a break in
// recording rather than travel.
type Segment struct {
	Points []Point
}

// Track is a parsed location track.
type Track struct {
	ID          string
	Filename    string
	Path        string
	Name        string
	Description string
	Segments    []Segment

	PointCount      int
	TimedPointCount int

	Start time.Time
	End   time.Time

	MinLatitude  float64
	MinLongitude float64
	MaxLatitude  float64
	MaxLongitude float64

	ModTime time.Time
	Size    int64
}

// Usable reports whether the track contains enough timed points for matching.
func (t *Track) Usable() bool {
	return t != nil && t.TimedPointCount >= 2 && !t.Start.IsZero() && !t.End.IsZero()
}

// TimedSegments returns only segments with timed points, with each segment
// sorted by time. It is used by the matcher and does not mutate the track.
func (t *Track) TimedSegments() [][]Point {
	segments := make([][]Point, 0, len(t.Segments))
	for _, segment := range t.Segments {
		points := make([]Point, 0, len(segment.Points))
		for _, point := range segment.Points {
			if point.HasTime {
				points = append(points, point)
			}
		}
		if len(points) < 2 {
			continue
		}
		sort.SliceStable(points, func(i, j int) bool {
			return points[i].Time.Before(points[j].Time)
		})
		segments = append(segments, points)
	}
	return segments
}

type gpxDocument struct {
	XMLName  xml.Name    `xml:"gpx"`
	Name     string      `xml:"name"` // GPX 1.0 root-level name
	Desc     string      `xml:"desc"`
	Metadata gpxMetadata `xml:"metadata"`
	Tracks   []gpxTrack  `xml:"trk"`
	Routes   []gpxRoute  `xml:"rte"`
}

type gpxMetadata struct {
	Name string `xml:"name"`
	Desc string `xml:"desc"`
}

type gpxTrack struct {
	Name     string       `xml:"name"`
	Desc     string       `xml:"desc"`
	Segments []gpxSegment `xml:"trkseg"`
}

type gpxSegment struct {
	Points []gpxPoint `xml:"trkpt"`
}

type gpxRoute struct {
	Name   string     `xml:"name"`
	Desc   string     `xml:"desc"`
	Points []gpxPoint `xml:"rtept"`
}

type gpxPoint struct {
	Lat       string `xml:"lat,attr"`
	Lng       string `xml:"lon,attr"`
	Elevation string `xml:"ele"`
	Time      string `xml:"time"`
}

// ParseGPX parses a GPX 1.0/1.1 document. Namespaces are ignored by matching
// on local element names. Invalid points are skipped.
func ParseGPX(content []byte, filename, path string) (*Track, error) {
	if len(content) == 0 {
		return nil, fmt.Errorf("empty GPX file")
	}

	parseContent := bytes.TrimPrefix(content, []byte{0xEF, 0xBB, 0xBF})
	var document gpxDocument
	decoder := xml.NewDecoder(bytes.NewReader(parseContent))
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("unable to parse GPX: %w", err)
	}

	if document.XMLName.Local != "gpx" {
		return nil, fmt.Errorf("not a GPX document (root element %q)", document.XMLName.Local)
	}

	name := document.Metadata.Name
	if strings.TrimSpace(name) == "" {
		name = document.Name
	}
	description := document.Metadata.Desc
	if strings.TrimSpace(description) == "" {
		description = document.Desc
	}
	track := &Track{
		ID:          TrackID(content),
		Filename:    filename,
		Path:        path,
		Name:        strings.TrimSpace(name),
		Description: strings.TrimSpace(description),
	}

	for _, gpxTrack := range document.Tracks {
		if track.Name == "" {
			track.Name = strings.TrimSpace(gpxTrack.Name)
		}
		if track.Description == "" {
			track.Description = strings.TrimSpace(gpxTrack.Desc)
		}
		for _, gpxSegment := range gpxTrack.Segments {
			segment := parseSegment(gpxSegment.Points)
			if len(segment.Points) > 0 {
				track.Segments = append(track.Segments, segment)
			}
		}
	}

	for _, gpxRoute := range document.Routes {
		if track.Name == "" {
			track.Name = strings.TrimSpace(gpxRoute.Name)
		}
		if track.Description == "" {
			track.Description = strings.TrimSpace(gpxRoute.Desc)
		}
		segment := parseSegment(gpxRoute.Points)
		if len(segment.Points) > 0 {
			track.Segments = append(track.Segments, segment)
		}
	}

	finalizeTrack(track)
	if track.PointCount == 0 {
		return nil, fmt.Errorf("GPX contains no valid points")
	}
	return track, nil
}

func parseSegment(gpxPoints []gpxPoint) Segment {
	segment := Segment{
		Points: make([]Point, 0, len(gpxPoints)),
	}
	for _, gpxPoint := range gpxPoints {
		point, ok := parsePoint(gpxPoint)
		if !ok {
			continue
		}
		segment.Points = append(segment.Points, point)
	}
	return segment
}

// finalizeTrack computes point counts, bounds, and the time range from the
// parsed segments.
func finalizeTrack(track *Track) {
	track.PointCount = 0
	track.TimedPointCount = 0
	track.Start = time.Time{}
	track.End = time.Time{}
	track.MinLatitude = math.Inf(1)
	track.MinLongitude = math.Inf(1)
	track.MaxLatitude = math.Inf(-1)
	track.MaxLongitude = math.Inf(-1)

	for _, segment := range track.Segments {
		for _, point := range segment.Points {
			track.PointCount++
			if point.Latitude < track.MinLatitude {
				track.MinLatitude = point.Latitude
			}
			if point.Latitude > track.MaxLatitude {
				track.MaxLatitude = point.Latitude
			}
			if point.Longitude < track.MinLongitude {
				track.MinLongitude = point.Longitude
			}
			if point.Longitude > track.MaxLongitude {
				track.MaxLongitude = point.Longitude
			}
			if !point.HasTime {
				continue
			}
			track.TimedPointCount++
			if track.Start.IsZero() || point.Time.Before(track.Start) {
				track.Start = point.Time
			}
			if track.End.IsZero() || point.Time.After(track.End) {
				track.End = point.Time
			}
		}
	}

	if track.Name == "" {
		name := filepath.Base(track.Filename)
		name = strings.TrimSuffix(name, filepath.Ext(name))
		if name != "" {
			track.Name = name
		}
	}
}

func parsePoint(gpxPoint gpxPoint) (Point, bool) {
	lat, err := strconv.ParseFloat(strings.TrimSpace(gpxPoint.Lat), 64)
	if err != nil || math.IsNaN(lat) || lat < -90 || lat > 90 {
		return Point{}, false
	}
	lng, err := strconv.ParseFloat(strings.TrimSpace(gpxPoint.Lng), 64)
	if err != nil || math.IsNaN(lng) || lng < -180 || lng > 180 {
		return Point{}, false
	}

	point := Point{
		Latitude:  lat,
		Longitude: lng,
	}

	if value := strings.TrimSpace(gpxPoint.Elevation); value != "" {
		if elevation, err := strconv.ParseFloat(value, 64); err == nil && !math.IsNaN(elevation) {
			point.Elevation = elevation
			point.HasElevation = true
		}
	}

	if value := strings.TrimSpace(gpxPoint.Time); value != "" {
		if t, ok := parseGPXTime(value); ok {
			point.Time = t
			point.HasTime = true
		}
	}

	return point, true
}

func parseGPXTime(value string) (time.Time, bool) {
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// TrackID returns a stable content hash used as the track identifier.
func TrackID(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// TrackExtensions lists the supported track file extensions.
var TrackExtensions = []string{".gpx", ".kml", ".kmz", ".geojson", ".json"}

// IsTrackFile reports whether filename has a supported track extension.
func IsTrackFile(filename string) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	for _, supported := range TrackExtensions {
		if ext == supported {
			return true
		}
	}
	return false
}

// ParseTrack parses a supported track file based on its extension.
func ParseTrack(content []byte, filename, path string) (*Track, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".gpx":
		return ParseGPX(content, filename, path)
	case ".kml":
		return ParseKML(content, filename, path)
	case ".kmz":
		return ParseKMZ(content, filename, path)
	case ".geojson", ".json":
		return ParseGeoJSON(content, filename, path)
	default:
		return nil, fmt.Errorf("unsupported track file extension %q", ext)
	}
}

// ReadTrack reads and parses a track file, enforcing the configured maximum
// size.
func ReadTrack(reader io.Reader, limit int64, filename, path string) (*Track, error) {
	if limit <= 0 {
		limit = defaultMaxUpload
	}
	if limit > maxTrackUploadBytes {
		limit = maxTrackUploadBytes
	}
	content, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("track file exceeds maximum size of %d bytes", limit)
	}
	track, err := ParseTrack(content, filename, path)
	if err != nil {
		return nil, err
	}
	if track.PointCount > maxTrackPointCount {
		return nil, fmt.Errorf("track contains too many points (%d, maximum %d)", track.PointCount, maxTrackPointCount)
	}
	return track, nil
}
