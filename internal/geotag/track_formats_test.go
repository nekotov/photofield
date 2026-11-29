package geotag

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const sampleKML = `<?xml version="1.0" encoding="UTF-8"?>
<kml xmlns="http://www.opengis.net/kml/2.2" xmlns:gx="http://www.google.com/kml/ext/2.2">
  <Document>
    <name>KML Trip</name>
    <Placemark>
      <name>Path</name>
      <LineString>
        <coordinates>
          13.4000,52.5000,100
          13.4100,52.5100,110
        </coordinates>
      </LineString>
    </Placemark>
  </Document>
</kml>`

const sampleGXKML = `<?xml version="1.0" encoding="UTF-8"?>
<kml xmlns="http://www.opengis.net/kml/2.2" xmlns:gx="http://www.google.com/kml/ext/2.2">
  <Document>
    <name>GX Trip</name>
    <Placemark>
      <gx:Track>
        <when>2024-06-15T11:55:00Z</when>
        <gx:coord>13.4000 52.5000 100</gx:coord>
        <when>2024-06-15T12:05:00Z</when>
        <gx:coord>13.4100 52.5100 110</gx:coord>
      </gx:Track>
    </Placemark>
  </Document>
</kml>`

func TestParseKMLLineString(t *testing.T) {
	track, err := ParseKML([]byte(sampleKML), "trip.kml", "")
	if err != nil {
		t.Fatalf("ParseKML() error = %v", err)
	}
	if track.Name != "KML Trip" {
		t.Errorf("Name = %q", track.Name)
	}
	if track.PointCount != 2 || track.TimedPointCount != 0 {
		t.Errorf("points = %d timed = %d", track.PointCount, track.TimedPointCount)
	}
	if len(track.Segments) != 1 || len(track.Segments[0].Points) != 2 {
		t.Fatalf("unexpected segments: %+v", track.Segments)
	}
	if track.MinLatitude != 52.5 || track.MaxLongitude != 13.41 {
		t.Errorf("bounds = %v,%v", track.MinLatitude, track.MaxLongitude)
	}
}

func TestParseKMLGXTrack(t *testing.T) {
	track, err := ParseKML([]byte(sampleGXKML), "trip.kml", "")
	if err != nil {
		t.Fatalf("ParseKML() error = %v", err)
	}
	if track.TimedPointCount != 2 {
		t.Errorf("timed points = %d, want 2", track.TimedPointCount)
	}
	if track.Start.Format(time.RFC3339) != "2024-06-15T11:55:00Z" {
		t.Errorf("Start = %v", track.Start)
	}
	if track.End.Format(time.RFC3339) != "2024-06-15T12:05:00Z" {
		t.Errorf("End = %v", track.End)
	}
	if !track.Usable() {
		t.Error("expected track to be usable")
	}
}

func TestParseKMZ(t *testing.T) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	file, err := writer.Create("doc.kml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte(sampleGXKML)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	content := buffer.Bytes()

	track, err := ParseKMZ(content, "trip.kmz", "")
	if err != nil {
		t.Fatalf("ParseKMZ() error = %v", err)
	}
	if track.ID != TrackID(content) {
		t.Error("KMZ track ID should be the KMZ content hash")
	}
	if track.TimedPointCount != 2 {
		t.Errorf("timed points = %d, want 2", track.TimedPointCount)
	}
}

func TestParseGeoJSONTimes(t *testing.T) {
	content := `{
		"type": "FeatureCollection",
		"name": "Geo Trip",
		"features": [{
			"type": "Feature",
			"properties": {
				"name": "Line",
				"coordinateProperties": {
					"times": ["2024-06-15T11:55:00Z", "2024-06-15T12:05:00Z"]
				}
			},
			"geometry": {
				"type": "LineString",
				"coordinates": [[13.4, 52.5, 100], [13.41, 52.51, 110]]
			}
		}]
	}`
	track, err := ParseGeoJSON([]byte(content), "trip.geojson", "")
	if err != nil {
		t.Fatalf("ParseGeoJSON() error = %v", err)
	}
	if track.Name != "Geo Trip" {
		t.Errorf("Name = %q", track.Name)
	}
	if track.TimedPointCount != 2 {
		t.Errorf("timed points = %d, want 2", track.TimedPointCount)
	}
	if track.Start.Format(time.RFC3339) != "2024-06-15T11:55:00Z" {
		t.Errorf("Start = %v", track.Start)
	}
	if track.Segments[0].Points[1].Elevation != 110 {
		t.Errorf("elevation = %v", track.Segments[0].Points[1].Elevation)
	}
}

func TestParseGeoJSONWithoutTimes(t *testing.T) {
	content := `{"type":"LineString","coordinates":[[13.4,52.5],[13.41,52.51]]}`
	track, err := ParseGeoJSON([]byte(content), "trip.geojson", "")
	if err != nil {
		t.Fatalf("ParseGeoJSON() error = %v", err)
	}
	if track.PointCount != 2 || track.TimedPointCount != 0 {
		t.Errorf("points = %d timed = %d", track.PointCount, track.TimedPointCount)
	}
}

func TestStoreSupportsMultipleTrackFormats(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(Config{Enable: true, Dir: "tracks"}, dataDir)

	for _, test := range []struct {
		filename string
		content  []byte
	}{
		{"trip.kml", []byte(sampleGXKML)},
		{"trip.geojson", []byte(`{"type":"LineString","coordinates":[[13.4,52.5],[13.41,52.51]]}`)},
	} {
		track, created, err := store.Upload(test.filename, test.content)
		if err != nil {
			t.Fatalf("Upload(%s) error = %v", test.filename, err)
		}
		if !created {
			t.Fatalf("Upload(%s) was not created", test.filename)
		}
		path := track.Path
		ext := filepath.Ext(path)
		if ext != filepath.Ext(test.filename) {
			t.Errorf("stored extension = %q, want %q", ext, filepath.Ext(test.filename))
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("stored file missing: %v", err)
		}
	}

	fresh := NewStore(Config{Enable: true, Dir: "tracks"}, dataDir)
	if err := fresh.Scan(); err != nil {
		t.Fatal(err)
	}
	if len(fresh.Tracks()) != 2 {
		t.Errorf("tracks after rescan = %d, want 2", len(fresh.Tracks()))
	}
}

func TestIsTrackFile(t *testing.T) {
	for _, name := range []string{"a.gpx", "a.kml", "a.kmz", "a.geojson", "a.JSON"} {
		if !IsTrackFile(name) {
			t.Errorf("IsTrackFile(%q) = false", name)
		}
	}
	for _, name := range []string{"a.jpg", "a.txt"} {
		if IsTrackFile(name) {
			t.Errorf("IsTrackFile(%q) = true", name)
		}
	}
}

func TestParseKMLMultiGeometry(t *testing.T) {
	content := `<kml xmlns="http://www.opengis.net/kml/2.2"><Document><Placemark><MultiGeometry>
		<LineString><coordinates>13.4,52.5 13.41,52.51</coordinates></LineString>
		<LineString><coordinates>13.5,52.6 13.51,52.61</coordinates></LineString>
	</MultiGeometry></Placemark></Document></kml>`
	track, err := ParseKML([]byte(content), "multi.kml", "")
	if err != nil {
		t.Fatalf("ParseKML() error = %v", err)
	}
	if len(track.Segments) != 2 || track.PointCount != 4 {
		t.Errorf("segments = %d points = %d, want 2/4", len(track.Segments), track.PointCount)
	}
}

func TestParseGeoJSONMultiLineString(t *testing.T) {
	content := `{
		"type": "Feature",
		"properties": {"times": [1764039000, 1764039060, 1764039120, 1764039180]},
		"geometry": {
			"type": "MultiLineString",
			"coordinates": [
				[[13.4, 52.5], [13.41, 52.51]],
				[[13.5, 52.6], [13.51, 52.61]]
			]
		}
	}`
	track, err := ParseGeoJSON([]byte(content), "multi.geojson", "")
	if err != nil {
		t.Fatalf("ParseGeoJSON() error = %v", err)
	}
	if len(track.Segments) != 2 || track.TimedPointCount != 4 {
		t.Errorf("segments = %d timed points = %d, want 2/4", len(track.Segments), track.TimedPointCount)
	}
}
