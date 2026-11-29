package geotag

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

// Service bundles track storage, matching, and EXIF copy generation.
type Service struct {
	Config Config
	Store  *Store
	Exif   *ExifWriter

	timezone Timezone
	maxGap   time.Duration
	maxSpeed float64
}

// NewService creates a geotag service. If the feature is disabled, the
// returned service is non-nil but Enabled() is false.
func NewService(config Config, dataDir, exifToolPath string, exifConcurrency int) (*Service, error) {
	service := &Service{
		Config: config,
	}
	if !config.Enable {
		return service, nil
	}

	timezone, err := ParseTimezone(config.PhotoTimezone)
	if err != nil {
		return nil, err
	}
	service.timezone = timezone
	service.maxGap = config.MaxTimeGapDuration()
	service.maxSpeed = config.MaxSpeed()
	service.Store = NewStore(config, dataDir)
	if err := service.Store.Scan(); err != nil {
		log.Printf("geotag: unable to scan track directory: %v", err)
	} else {
		log.Printf("geotag: %d track(s) loaded from %s", len(service.Store.Tracks()), service.Store.Dir())
	}

	tempDir := filepath.Join(dataDir, "geotag-tmp")
	service.Exif = NewExifWriter(exifToolPath, tempDir, exifConcurrency)
	if !service.Exif.Available() && exifToolPath != "" {
		// The data directory may be read-only; use the system temp dir for
		// temporary download copies instead.
		service.Exif = NewExifWriter(exifToolPath, os.TempDir(), exifConcurrency)
	}
	if service.Exif.Available() {
		log.Printf("geotag: exiftool found at %s, download embedding enabled", exifToolPath)
	} else {
		log.Printf("geotag: exiftool not available, downloads will fall back to the original file")
	}
	return service, nil
}

// Enabled reports whether the feature is enabled.
func (s *Service) Enabled() bool {
	return s != nil && s.Config.Enable && s.Store != nil
}

// ExifWriteAvailable reports whether downloads can include embedded GPS.
func (s *Service) ExifWriteAvailable() bool {
	return s != nil && s.Exif != nil && s.Exif.Available()
}

// Match matches photos against the loaded tracks. If trackIDs is non-empty,
// only those tracks are considered.
func (s *Service) Match(photos []Photo, trackIDs []string) ([]Match, Stats) {
	return s.MatchWithProgress(photos, trackIDs, nil)
}

// MatchWithProgress is like Match but calls progress with the cumulative
// number of processed photos as matching advances.
func (s *Service) MatchWithProgress(photos []Photo, trackIDs []string, progress func(int)) ([]Match, Stats) {
	if !s.Enabled() {
		return nil, Stats{Photos: len(photos)}
	}
	tracks := s.Store.Tracks()
	if len(trackIDs) > 0 {
		selected := make(map[string]struct{}, len(trackIDs))
		for _, id := range trackIDs {
			selected[id] = struct{}{}
		}
		filtered := make([]*Track, 0, len(tracks))
		for _, track := range tracks {
			if _, ok := selected[track.ID]; ok {
				filtered = append(filtered, track)
			}
		}
		tracks = filtered
	}
	if len(tracks) == 0 {
		return nil, Stats{Photos: len(photos), TrackOffsets: map[string]int{}}
	}
	matcher := NewMatcher(tracks, s.maxGap, s.maxSpeed, s.timezone)
	matcher.Progress = progress
	return matcher.Match(photos)
}

// TimezoneDescription returns the configured/inferred timezone mode for
// logging and status output.
func (s *Service) TimezoneDescription() string {
	if s == nil {
		return ""
	}
	return s.timezone.Name
}

// Scan refreshes the track list from disk.
func (s *Service) Scan() error {
	if !s.Enabled() {
		return nil
	}
	return s.Store.Scan()
}

// Validate ensures required configuration values are usable.
func (s *Service) Validate() error {
	if s == nil || !s.Config.Enable {
		return nil
	}
	if s.Store == nil {
		return fmt.Errorf("geotag store is not initialized")
	}
	return nil
}
