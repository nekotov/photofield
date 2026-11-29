package geotag

import (
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	// Embed the timezone database so IANA names work in minimal containers.
	_ "time/tzdata"

	"github.com/docker/go-units"
)

const (
	defaultDirName      = "gpx"
	defaultMaxTimeGap   = 15 * time.Minute
	defaultMaxTrackFile = 64 << 20 // 64 MiB
	defaultConcurrency  = 2
	maxTrackPointCount  = 2_000_000
	maxTrackFileBytes   = 256 << 20
)

// Config configures non-destructive location-track geotagging.
//
// All paths are stored separately from the original photos. Matched
// coordinates are written to the cache database only and original files are
// never modified.
type Config struct {
	Enable        bool    `json:"enable"`
	Dir           string  `json:"dir"`
	AutoMatch     bool    `json:"auto_match"`
	MaxTimeGap    string  `json:"max_time_gap"`
	MaxSpeedKmh   float64 `json:"max_speed_kmh"`
	PhotoTimezone string  `json:"photo_timezone"`
	MaxFileSize   string  `json:"max_file_size"`

	// Deprecated: use MaxFileSize. Kept for existing configurations.
	MaxUploadSize string `json:"max_upload_size"`
}

// DirPath resolves the configured track directory.
func (c Config) DirPath(dataDir string) string {
	dir := c.Dir
	if dir == "" {
		dir = defaultDirName
	}
	if filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(dataDir, dir)
}

// MaxTimeGapDuration returns the maximum interpolation gap.
func (c Config) MaxTimeGapDuration() time.Duration {
	if c.MaxTimeGap == "" {
		return defaultMaxTimeGap
	}
	d, err := time.ParseDuration(c.MaxTimeGap)
	if err != nil || d <= 0 {
		log.Printf("geotag: invalid max_time_gap %q, using %s", c.MaxTimeGap, defaultMaxTimeGap)
		return defaultMaxTimeGap
	}
	return d
}

// MaxFileSizeBytes returns the maximum accepted track file size.
func (c Config) MaxFileSizeBytes() int64 {
	value := c.MaxFileSize
	if value == "" {
		value = c.MaxUploadSize
	}
	if value == "" {
		return defaultMaxTrackFile
	}
	size, err := units.FromHumanSize(value)
	if err != nil || size <= 0 {
		log.Printf("geotag: invalid max_file_size %q, using %d", value, defaultMaxTrackFile)
		return defaultMaxTrackFile
	}
	return size
}

// MaxSpeed returns the sanity check speed in km/h. Zero disables the check.
func (c Config) MaxSpeed() float64 {
	if c.MaxSpeedKmh < 0 {
		return 0
	}
	return c.MaxSpeedKmh
}

// Timezone describes how photo timestamps without an EXIF timezone are
// interpreted.
type Timezone struct {
	// Auto means infer an offset per track from the photo timestamps.
	Auto bool
	// Location is set for explicit timezones (including UTC).
	Location *time.Location
	// Name is a human readable description for logs and the API.
	Name string
}

// ParseTimezone parses a photo_timezone config value.
//
// Supported values:
//   - "" or "auto": infer per track
//   - "UTC": fixed UTC
//   - "+02:00" / "-05:00": fixed offset
//   - any IANA name supported by the embedded tzdata, e.g. "Europe/Kyiv"
func ParseTimezone(value string) (Timezone, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "auto") {
		return Timezone{Auto: true, Name: "auto"}, nil
	}
	if strings.EqualFold(value, "utc") || strings.EqualFold(value, "z") {
		return Timezone{Location: time.UTC, Name: "UTC"}, nil
	}
	if strings.HasPrefix(value, "+") || strings.HasPrefix(value, "-") {
		offset, err := parseOffset(value)
		if err != nil {
			return Timezone{}, err
		}
		return Timezone{
			Location: time.FixedZone(value, int(offset.Seconds())),
			Name:     value,
		}, nil
	}
	location, err := time.LoadLocation(value)
	if err != nil {
		return Timezone{}, fmt.Errorf("invalid photo_timezone %q: %w", value, err)
	}
	return Timezone{Location: location, Name: value}, nil
}

func parseOffset(value string) (time.Duration, error) {
	for _, layout := range []string{"-07:00", "-0700"} {
		if t, err := time.Parse(layout, value); err == nil {
			_, offset := t.Zone()
			return time.Duration(offset) * time.Second, nil
		}
	}
	return 0, fmt.Errorf("invalid timezone offset %q, expected +HH:MM or -HH:MM", value)
}

// WallClockToLocation converts a wall-clock instant stored as UTC back to the
// given location. Photo timestamps without a timezone are stored as if the
// local wall clock were UTC, so re-attaching the location produces the correct
// absolute instant.
func WallClockToLocation(unix int64, location *time.Location) int64 {
	wall := time.Unix(unix, 0).UTC()
	return time.Date(
		wall.Year(), wall.Month(), wall.Day(),
		wall.Hour(), wall.Minute(), wall.Second(), wall.Nanosecond(),
		location,
	).Unix()
}
