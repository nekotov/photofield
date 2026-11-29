package geotag

import (
	"strings"
	"testing"
	"time"
)

const sampleGPX = `<?xml version="1.0" encoding="UTF-8"?>
<gpx version="1.1" creator="test" xmlns="http://www.topografix.com/GPX/1/1">
  <metadata><name>Sample trip</name></metadata>
  <trk>
    <name>Morning walk</name>
    <trkseg>
      <trkpt lat="52.0000" lon="13.0000"><ele>100</ele><time>2024-05-01T10:00:00Z</time></trkpt>
      <trkpt lat="52.0010" lon="13.0010"><ele>110</ele><time>2024-05-01T10:05:00Z</time></trkpt>
      <trkpt lat="bad" lon="13.0020"><time>2024-05-01T10:06:00Z</time></trkpt>
      <trkpt lat="52.0020" lon="13.0020"><time>2024-05-01T10:10:00Z</time></trkpt>
    </trkseg>
    <trkseg>
      <trkpt lat="52.1000" lon="13.1000"><time>2024-05-01T11:00:00Z</time></trkpt>
      <trkpt lat="52.1010" lon="13.1010"><time>2024-05-01T11:05:00Z</time></trkpt>
    </trkseg>
  </trk>
</gpx>`

func TestParseGPX(t *testing.T) {
	track, err := ParseGPX([]byte(sampleGPX), "sample.gpx", "/tmp/sample.gpx")
	if err != nil {
		t.Fatalf("ParseGPX() error = %v", err)
	}
	if track.ID == "" {
		t.Fatal("expected a content hash ID")
	}
	if track.Name != "Sample trip" {
		t.Errorf("Name = %q, want %q", track.Name, "Sample trip")
	}
	if track.Filename != "sample.gpx" {
		t.Errorf("Filename = %q", track.Filename)
	}
	if track.PointCount != 5 {
		t.Errorf("PointCount = %d, want 5", track.PointCount)
	}
	if track.TimedPointCount != 5 {
		t.Errorf("TimedPointCount = %d, want 5", track.TimedPointCount)
	}
	if len(track.Segments) != 2 {
		t.Fatalf("Segments = %d, want 2", len(track.Segments))
	}
	if len(track.Segments[0].Points) != 3 {
		t.Errorf("first segment points = %d, want 3", len(track.Segments[0].Points))
	}
	if track.Start.Format(time.RFC3339) != "2024-05-01T10:00:00Z" {
		t.Errorf("Start = %v", track.Start)
	}
	if track.End.Format(time.RFC3339) != "2024-05-01T11:05:00Z" {
		t.Errorf("End = %v", track.End)
	}
	if !track.Usable() {
		t.Error("expected track to be usable")
	}
	if track.MinLatitude != 52.0 || track.MaxLatitude != 52.101 {
		t.Errorf("latitude bounds = %v..%v", track.MinLatitude, track.MaxLatitude)
	}
}

func TestParseGPXRoute(t *testing.T) {
	content := `<gpx version="1.0"><rte><name>Route</name>
		<rtept lat="1" lon="2"><time>2024-01-01T00:00:00Z</time></rtept>
		<rtept lat="1.1" lon="2.1"><time>2024-01-01T00:01:00Z</time></rtept>
	</rte></gpx>`
	track, err := ParseGPX([]byte(content), "route.gpx", "")
	if err != nil {
		t.Fatalf("ParseGPX() error = %v", err)
	}
	if track.Name != "Route" {
		t.Errorf("Name = %q", track.Name)
	}
	if track.PointCount != 2 || len(track.Segments) != 1 {
		t.Errorf("unexpected route: points=%d segments=%d", track.PointCount, len(track.Segments))
	}
}

func TestParseGPXRejectsInvalid(t *testing.T) {
	if _, err := ParseGPX([]byte(`<notgpx/>`), "x.gpx", ""); err == nil {
		t.Error("expected error for non-GPX document")
	}
	if _, err := ParseGPX([]byte(`<gpx><trk><trkseg></trkseg></trk></gpx>`), "x.gpx", ""); err == nil {
		t.Error("expected error for empty GPX")
	}
	if _, err := ParseGPX([]byte(`<gpx><trk><trkseg><trkpt lat="91" lon="0"/></trkseg></trk></gpx>`), "x.gpx", ""); err == nil {
		t.Error("expected error for invalid latitude")
	}
}

func TestTrackIDStable(t *testing.T) {
	a := TrackID([]byte(sampleGPX))
	b := TrackID([]byte(sampleGPX))
	if a != b {
		t.Error("TrackID is not stable")
	}
	if strings.ContainsAny(a, " \n\t") || len(a) != 64 {
		t.Errorf("unexpected track ID %q", a)
	}
}
