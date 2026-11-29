package geotag

import (
	"math"
	"sort"
	"time"
)

// Photo is a geotag candidate. Unix is the absolute time stored in the cache
// database. TZOffsetMinutes is the EXIF timezone offset; zero means the photo
// timestamp has no usable timezone and needs the configured/inferred offset.
type Photo struct {
	ID              int64
	Unix            int64
	TZOffsetMinutes int
}

// Match is a derived location for a photo.
type Match struct {
	PhotoID      int64
	TrackID      string
	Latitude     float64
	Longitude    float64
	Elevation    float64
	HasElevation bool
	AtUnix       int64
	TimeGap      time.Duration
}

// Stats summarizes a matching run.
type Stats struct {
	Photos       int
	Matched      int
	SkippedGap   int
	SkippedSpeed int
	TrackOffsets map[string]int // track ID -> inferred UTC offset in minutes
}

type trackMatcher struct {
	track    *Track
	segments [][]Point
	// offsetMinutes is only used in auto timezone mode.
	offsetMinutes int
}

// Matcher matches photos to location tracks by timestamp.
type Matcher struct {
	tracks   []*trackMatcher
	maxGap   time.Duration
	maxSpeed float64
	timezone Timezone
	// Progress is called with the cumulative number of processed photos.
	// It is optional and used to update background task progress.
	Progress func(int)
}

// NewMatcher creates a matcher for the given tracks.
func NewMatcher(tracks []*Track, maxGap time.Duration, maxSpeedKmh float64, timezone Timezone) *Matcher {
	m := &Matcher{
		maxGap:   maxGap,
		maxSpeed: maxSpeedKmh,
		timezone: timezone,
	}
	for _, track := range tracks {
		if track == nil || !track.Usable() {
			continue
		}
		segments := track.TimedSegments()
		if len(segments) == 0 {
			continue
		}
		m.tracks = append(m.tracks, &trackMatcher{
			track:    track,
			segments: segments,
		})
	}
	return m
}

// Tracks returns the number of usable tracks in the matcher.
func (m *Matcher) TrackCount() int {
	return len(m.tracks)
}

// Match matches all photos and returns the matches. Photos with no match are
// omitted. If a photo matches multiple tracks, the track with the smallest
// interpolation gap wins.
func (m *Matcher) Match(photos []Photo) ([]Match, Stats) {
	stats := Stats{
		Photos:       len(photos),
		TrackOffsets: make(map[string]int, len(m.tracks)),
	}
	matches := make([]Match, 0, len(photos))
	if len(m.tracks) == 0 {
		return matches, stats
	}

	if m.timezone.Auto {
		for _, track := range m.tracks {
			track.offsetMinutes = m.inferOffset(track, photos)
			stats.TrackOffsets[track.track.ID] = track.offsetMinutes
		}
	}

	for photoIndex, photo := range photos {
		var best *Match
		bestGap := time.Duration(math.MaxInt64)
		sawSpeedRejection := false
		for _, track := range m.tracks {
			unix := m.photoUnix(photo, track.offsetMinutes)
			lat, lng, elevation, hasElevation, gap, speedRejected, ok := m.matchTrack(track, unix)
			if !ok {
				if speedRejected {
					sawSpeedRejection = true
				}
				continue
			}
			if gap < bestGap {
				bestGap = gap
				match := Match{
					PhotoID:      photo.ID,
					TrackID:      track.track.ID,
					Latitude:     lat,
					Longitude:    lng,
					Elevation:    elevation,
					HasElevation: hasElevation,
					AtUnix:       unix,
					TimeGap:      gap,
				}
				best = &match
			}
		}
		if best != nil {
			matches = append(matches, *best)
			stats.Matched++
		} else if sawSpeedRejection {
			stats.SkippedSpeed++
		} else {
			stats.SkippedGap++
		}

		if m.Progress != nil && (photoIndex+1)%1000 == 0 {
			m.Progress(photoIndex + 1)
		}
	}
	return matches, stats
}

func (m *Matcher) photoUnix(photo Photo, inferredOffsetMinutes int) int64 {
	if photo.TZOffsetMinutes != 0 {
		// The timestamp already carries a usable timezone.
		return photo.Unix
	}
	if m.timezone.Location != nil {
		return WallClockToLocation(photo.Unix, m.timezone.Location)
	}
	return photo.Unix - int64(inferredOffsetMinutes)*60
}

func (m *Matcher) matchTrack(track *trackMatcher, unix int64) (lat, lng, elevation float64, hasElevation bool, gap time.Duration, speedRejected bool, ok bool) {
	t := time.Unix(unix, 0).UTC()
	for _, points := range track.segments {
		if len(points) < 2 {
			continue
		}
		if t.Before(points[0].Time) || t.After(points[len(points)-1].Time) {
			continue
		}

		// First point with time >= t.
		index := sort.Search(len(points), func(i int) bool {
			return !points[i].Time.Before(t)
		})

		var left, right Point
		if index < len(points) && points[index].Time.Equal(t) {
			// Exact point hit.
			left = points[index]
			right = points[index]
			gap = 0
		} else {
			if index == 0 || index >= len(points) {
				continue
			}
			left = points[index-1]
			right = points[index]
			gap = right.Time.Sub(left.Time)
			if gap > m.maxGap {
				continue
			}
		}

		if gap > 0 && m.maxSpeed > 0 {
			distance := distanceKm(left.Latitude, left.Longitude, right.Latitude, right.Longitude)
			speedKmh := distance / (float64(gap) / float64(time.Hour)) // km/h
			if speedKmh > m.maxSpeed {
				speedRejected = true
				continue
			}
		}

		fraction := 0.0
		if gap > 0 {
			fraction = float64(t.Sub(left.Time)) / float64(gap)
		}
		lat = interpolate(left.Latitude, right.Latitude, fraction)
		lng = interpolateLongitude(left.Longitude, right.Longitude, fraction)
		if left.HasElevation && right.HasElevation {
			elevation = interpolate(left.Elevation, right.Elevation, fraction)
			hasElevation = true
		} else if left.HasElevation {
			elevation = left.Elevation
			hasElevation = true
		} else if right.HasElevation {
			elevation = right.Elevation
			hasElevation = true
		}
		return lat, lng, elevation, hasElevation, gap, speedRejected, true
	}
	return 0, 0, 0, false, 0, speedRejected, false
}

func (m *Matcher) inferOffset(track *trackMatcher, photos []Photo) int {
	if !track.track.Usable() {
		return 0
	}
	longitudeOffset := longitudeOffsetMinutes(track)

	// Only consider photos that could plausibly belong to this track, with
	// enough slack for any real-world UTC offset.
	start := track.track.Start.Add(-14 * time.Hour).Unix()
	end := track.track.End.Add(14 * time.Hour).Unix()
	candidates := make([]Photo, 0, len(photos))
	for _, photo := range photos {
		if photo.TZOffsetMinutes != 0 {
			// Already has an absolute timestamp; no inference needed for it.
			continue
		}
		if photo.Unix < start || photo.Unix > end {
			continue
		}
		candidates = append(candidates, photo)
	}
	if len(candidates) == 0 {
		return 0
	}

	bestOffset := 0
	bestCount := -1
	bestDistance := math.MaxInt
	// UTC offsets range from -12:00 to +14:00.
	for offset := -12 * 60; offset <= 14*60; offset += 15 {
		count := 0
		for _, photo := range candidates {
			unix := photo.Unix - int64(offset)*60
			if _, _, _, _, _, _, ok := m.matchTrack(track, unix); ok {
				count++
			}
		}
		distance := absInt(offset - longitudeOffset)
		if count > bestCount || (count == bestCount && distance < bestDistance) {
			bestCount = count
			bestDistance = distance
			bestOffset = offset
		}
	}
	return bestOffset
}

func longitudeOffsetMinutes(track *trackMatcher) int {
	sum := 0.0
	count := 0
	for _, segment := range track.segments {
		for _, point := range segment {
			sum += point.Longitude
			count++
		}
	}
	if count == 0 {
		return 0
	}
	lng := sum / float64(count)
	offset := lng / 15.0 * 60.0
	// Round to the nearest 15 minutes.
	offset = math.Round(offset/15.0) * 15.0
	return int(offset)
}

func interpolate(a, b, fraction float64) float64 {
	return a + (b-a)*fraction
}

// interpolateLongitude takes the shorter path across the antimeridian.
func interpolateLongitude(a, b, fraction float64) float64 {
	delta := b - a
	if delta > 180 {
		delta -= 360
	} else if delta < -180 {
		delta += 360
	}
	lng := a + delta*fraction
	for lng > 180 {
		lng -= 360
	}
	for lng < -180 {
		lng += 360
	}
	return lng
}

func distanceKm(lat1, lng1, lat2, lng2 float64) float64 {
	const earthRadiusKm = 6371.01
	lat1Rad := lat1 * math.Pi / 180
	lat2Rad := lat2 * math.Pi / 180
	dLat := (lat2 - lat1) * math.Pi / 180
	dLng := (lng2 - lng1) * math.Pi / 180
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1Rad)*math.Cos(lat2Rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return earthRadiusKm * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
