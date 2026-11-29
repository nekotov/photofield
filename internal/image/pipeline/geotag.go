package pipeline

import (
	"context"
	"fmt"
	"log"

	"photofield/internal/geotag"
	img "photofield/internal/image"
	"photofield/internal/task"
)

// RunGeotagMatch matches photos against GPX tracks and writes derived
// coordinates to the cache database. Original photos are never modified.
func RunGeotagMatch(ctx context.Context, cfg Config, t *task.Task) error {
	if cfg.DB == nil || cfg.Geotag == nil || !cfg.Geotag.Enabled() {
		return nil
	}

	if err := cfg.Geotag.Scan(); err != nil {
		log.Printf("geotag: unable to refresh tracks: %v", err)
	}

	tracks := cfg.Geotag.Store.Tracks()
	if len(t.TrackIDs) > 0 {
		selected := make(map[string]struct{}, len(t.TrackIDs))
		for _, id := range t.TrackIDs {
			selected[id] = struct{}{}
		}
		found := 0
		for _, track := range tracks {
			if _, ok := selected[track.ID]; ok {
				found++
			}
		}
		if found == 0 {
			return fmt.Errorf("none of the selected GPX tracks are available")
		}
	}
	// Remove matches belonging to track files that no longer exist. Do this
	// even when there are no tracks left so external file deletions do not
	// leave stale derived coordinates behind.
	active := make(map[string]struct{}, len(tracks))
	for _, track := range tracks {
		active[track.ID] = struct{}{}
	}
	if clearOrphanedDerived(cfg.DB, active) && cfg.InvalidateInfoCache != nil {
		cfg.InvalidateInfoCache()
	}

	if len(tracks) == 0 {
		log.Printf("geotag: no GPX tracks available")
		return nil
	}

	log.Printf("geotag: matching against %d track(s)", len(tracks))

	photos := make([]geotag.Photo, 0)
	for candidate := range cfg.DB.ListGeotagCandidates(t.Dirs, t.Force) {
		if err := ctx.Err(); err != nil {
			return err
		}
		photos = append(photos, geotag.Photo{
			ID:              int64(candidate.Id),
			Unix:            candidate.Unix,
			TZOffsetMinutes: candidate.TZOffsetMinutes,
		})
	}

	t.SetTotal(len(photos))
	if len(photos) == 0 {
		log.Printf("geotag: no candidate photos without EXIF GPS")
		return nil
	}

	processed := 0
	matches, stats := cfg.Geotag.MatchWithProgress(photos, t.TrackIDs, func(count int) {
		if count > processed {
			t.AddDone(count - processed)
			processed = count
		}
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	if processed < len(photos) {
		t.AddDone(len(photos) - processed)
		processed = len(photos)
	}

	// Compute first, then clear and write. This avoids losing existing
	// matches if the task is cancelled before matching finishes.
	if t.Force {
		if len(t.TrackIDs) == 0 {
			<-cfg.DB.ClearDerivedGeo("")
		} else {
			for _, trackID := range t.TrackIDs {
				<-cfg.DB.ClearDerivedGeo(trackID)
			}
		}
	}

	// Tracks may have been deleted while matching was in progress.
	activeAfterMatch := make(map[string]struct{})
	for _, track := range cfg.Geotag.Store.Tracks() {
		activeAfterMatch[track.ID] = struct{}{}
	}

	for i, match := range matches {
		if i%1000 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if _, ok := activeAfterMatch[match.TrackID]; !ok {
			continue
		}
		geo := img.DerivedGeo{
			Latitude:     match.Latitude,
			Longitude:    match.Longitude,
			Elevation:    match.Elevation,
			HasElevation: match.HasElevation,
			TrackID:      match.TrackID,
			AtUnix:       match.AtUnix,
		}
		if err := cfg.DB.WriteDerivedGeo(img.ImageId(match.PhotoID), geo); err != nil {
			return err
		}
	}

	<-cfg.DB.CommitBarrier()
	if cfg.InvalidateInfoCache != nil {
		cfg.InvalidateInfoCache()
	}

	log.Printf(
		"geotag: matched %d/%d photos, %d no match, %d speed rejected, tracks offsets %v",
		stats.Matched, stats.Photos, stats.SkippedGap, stats.SkippedSpeed, stats.TrackOffsets,
	)
	return nil
}

func clearOrphanedDerived(db *img.Database, active map[string]struct{}) bool {
	derivedIDs, err := db.ListDerivedTrackIDs()
	if err != nil {
		log.Printf("geotag: unable to list derived tracks: %v", err)
		return false
	}
	cleared := false
	for _, trackID := range derivedIDs {
		if _, ok := active[trackID]; ok {
			continue
		}
		<-db.ClearDerivedGeo(trackID)
		cleared = true
	}
	return cleared
}
