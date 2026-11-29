package geotag

import (
	"math"
	"testing"
	"time"
)

func testTrack(start time.Time, points ...Point) *Track {
	track := &Track{
		ID:       "track-1",
		Filename: "track.gpx",
		Segments: []Segment{{Points: points}},
	}
	track.PointCount = len(points)
	for _, point := range points {
		if point.HasTime {
			track.TimedPointCount++
			if track.Start.IsZero() || point.Time.Before(track.Start) {
				track.Start = point.Time
			}
			if track.End.IsZero() || point.Time.After(track.End) {
				track.End = point.Time
			}
		}
	}
	return track
}

func timedPoint(at time.Time, lat, lng float64, elevation float64) Point {
	return Point{
		Time:         at,
		HasTime:      true,
		Latitude:     lat,
		Longitude:    lng,
		Elevation:    elevation,
		HasElevation: true,
	}
}

func newTestMatcher(tracks []*Track, timezone Timezone) *Matcher {
	return NewMatcher(tracks, 15*time.Minute, 250, timezone)
}

func TestMatchInterpolates(t *testing.T) {
	start := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	track := testTrack(start,
		timedPoint(start, 52.0, 13.0, 100),
		timedPoint(start.Add(10*time.Minute), 52.1, 13.1, 200),
	)
	matcher := newTestMatcher([]*Track{track}, Timezone{Location: time.UTC, Name: "UTC"})
	photos := []Photo{{
		ID:   1,
		Unix: start.Add(5 * time.Minute).Unix(),
	}}

	matches, stats := matcher.Match(photos)
	if len(matches) != 1 {
		t.Fatalf("matches = %d, want 1", len(matches))
	}
	match := matches[0]
	if math.Abs(match.Latitude-52.05) > 1e-9 {
		t.Errorf("latitude = %v, want 52.05", match.Latitude)
	}
	if math.Abs(match.Longitude-13.05) > 1e-9 {
		t.Errorf("longitude = %v, want 13.05", match.Longitude)
	}
	if !match.HasElevation || math.Abs(match.Elevation-150) > 1e-9 {
		t.Errorf("elevation = %v (%v), want 150", match.Elevation, match.HasElevation)
	}
	if stats.Matched != 1 {
		t.Errorf("stats.Matched = %d", stats.Matched)
	}
}

func TestMatchSkipsLargeGap(t *testing.T) {
	start := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	track := testTrack(start,
		timedPoint(start, 52.0, 13.0, 0),
		timedPoint(start.Add(2*time.Hour), 52.1, 13.1, 0),
	)
	matcher := newTestMatcher([]*Track{track}, Timezone{Location: time.UTC, Name: "UTC"})
	matches, _ := matcher.Match([]Photo{{
		ID:   1,
		Unix: start.Add(time.Hour).Unix(),
	}})
	if len(matches) != 0 {
		t.Fatalf("expected no match across a large gap, got %+v", matches)
	}
}

func TestMatchRejectsImplausibleSpeed(t *testing.T) {
	start := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	// ~111 km in one minute is physically implausible.
	track := testTrack(start,
		timedPoint(start, 0.5, 13.0, 0),
		timedPoint(start.Add(time.Minute), 1.5, 13.0, 0),
	)
	matcher := newTestMatcher([]*Track{track}, Timezone{Location: time.UTC, Name: "UTC"})
	matches, _ := matcher.Match([]Photo{{
		ID:   1,
		Unix: start.Add(30 * time.Second).Unix(),
	}})
	if len(matches) != 0 {
		t.Fatalf("expected speed rejection, got %+v", matches)
	}
}

func TestMatchDoesNotCrossSegments(t *testing.T) {
	start := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	track := &Track{
		ID: "track-1",
		Segments: []Segment{
			{Points: []Point{
				timedPoint(start, 52.0, 13.0, 0),
				timedPoint(start.Add(time.Minute), 52.01, 13.01, 0),
			}},
			{Points: []Point{
				timedPoint(start.Add(10*time.Minute), 53.0, 14.0, 0),
				timedPoint(start.Add(11*time.Minute), 53.01, 14.01, 0),
			}},
		},
	}
	track.Start = start
	track.End = start.Add(11 * time.Minute)
	track.PointCount = 4
	track.TimedPointCount = 4
	matcher := newTestMatcher([]*Track{track}, Timezone{Location: time.UTC, Name: "UTC"})
	matches, _ := matcher.Match([]Photo{{
		ID:   1,
		Unix: start.Add(5 * time.Minute).Unix(),
	}})
	if len(matches) != 0 {
		t.Fatalf("expected no interpolation across segments, got %+v", matches)
	}
}

func TestMatchAutoTimezone(t *testing.T) {
	// The track is in UTC. The photo has no timezone and its local wall
	// clock is UTC+2, so it should be treated as two hours earlier.
	trackStart := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	track := testTrack(trackStart,
		timedPoint(trackStart, 52.0, 13.0, 0),
		timedPoint(trackStart.Add(10*time.Minute), 52.1, 13.1, 0),
	)
	matcher := newTestMatcher([]*Track{track}, Timezone{Auto: true, Name: "auto"})
	photos := []Photo{
		{ID: 1, Unix: trackStart.Add(2*time.Hour + 1*time.Minute).Unix()},
		{ID: 2, Unix: trackStart.Add(2*time.Hour + 4*time.Minute).Unix()},
		{ID: 3, Unix: trackStart.Add(2*time.Hour + 8*time.Minute).Unix()},
	}
	matches, stats := matcher.Match(photos)
	if len(matches) != len(photos) {
		t.Fatalf("matches = %d, want %d (offsets %v)", len(matches), len(photos), stats.TrackOffsets)
	}
	if offset := stats.TrackOffsets[track.ID]; offset != 120 {
		t.Errorf("inferred offset = %d, want 120", offset)
	}
}

func TestMatchExplicitTimezone(t *testing.T) {
	trackStart := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	track := testTrack(trackStart,
		timedPoint(trackStart, 52.0, 13.0, 0),
		timedPoint(trackStart.Add(10*time.Minute), 52.1, 13.1, 0),
	)
	location := time.FixedZone("", 2*60*60)
	matcher := newTestMatcher([]*Track{track}, Timezone{Location: location, Name: "+02:00"})
	localWallClock := trackStart.Add(2 * time.Hour)
	matches, _ := matcher.Match([]Photo{{
		ID:   1,
		Unix: localWallClock.Unix(),
	}})
	if len(matches) != 1 {
		t.Fatalf("matches = %d, want 1", len(matches))
	}
}

func TestMatchPrefersSmallestGap(t *testing.T) {
	start := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	coarse := testTrack(start,
		timedPoint(start, 10, 10, 0),
		timedPoint(start.Add(10*time.Minute), 10.1, 10.1, 0),
	)
	coarse.ID = "coarse"
	fine := testTrack(start,
		timedPoint(start.Add(4*time.Minute), 52, 13, 0),
		timedPoint(start.Add(6*time.Minute), 52.02, 13.02, 0),
	)
	fine.ID = "fine"
	matcher := newTestMatcher([]*Track{coarse, fine}, Timezone{Location: time.UTC, Name: "UTC"})
	matches, _ := matcher.Match([]Photo{{
		ID:   1,
		Unix: start.Add(5 * time.Minute).Unix(),
	}})
	if len(matches) != 1 {
		t.Fatalf("matches = %d, want 1", len(matches))
	}
	if matches[0].TrackID != "fine" {
		t.Errorf("TrackID = %q, want fine", matches[0].TrackID)
	}
}

func TestInterpolateLongitudeAcrossAntimeridian(t *testing.T) {
	if got := interpolateLongitude(179, -179, 0.5); math.Abs(got) != 180 {
		t.Errorf("longitude = %v, want +/-180", got)
	}
}
