package main

import (
	"encoding/base64"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	chirender "github.com/go-chi/render"

	"photofield/internal/collection"
	"photofield/internal/geotag"
	"photofield/internal/image"
	"photofield/internal/openapi"
	inttask "photofield/internal/task"
)

func geotagAvailable() bool {
	return globalGeotag != nil && globalGeotag.Enabled()
}

func (*Api) GetGeotagTracks(w http.ResponseWriter, r *http.Request) {
	if !geotagAvailable() {
		problem(w, r, http.StatusNotFound, "Geotagging is not enabled")
		return
	}
	if err := globalGeotag.Scan(); err != nil {
		log.Printf("geotag: unable to refresh tracks: %v", err)
	}

	tracks := globalGeotag.Store.Tracks()
	cleanupOrphanedGeotagMatches(tracks)

	counts, err := imageSource.DB().CountDerivedByTrack()
	if err != nil {
		problem(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	items := make([]openapi.GeotagTrack, 0, len(tracks))
	for _, track := range tracks {
		item := openapi.GeotagTrack{
			Id:              track.ID,
			Filename:        track.Filename,
			PointCount:      track.PointCount,
			TimedPointCount: track.TimedPointCount,
			MatchedCount:    counts[track.ID],
			Bounds: &openapi.GeotagBounds{
				MinLat: track.MinLatitude,
				MinLng: track.MinLongitude,
				MaxLat: track.MaxLatitude,
				MaxLng: track.MaxLongitude,
			},
		}
		if track.Name != "" {
			name := track.Name
			item.Name = &name
		}
		if track.Description != "" {
			description := track.Description
			item.Description = &description
		}
		if !track.Start.IsZero() {
			start := track.Start
			item.Start = &start
		}
		if !track.End.IsZero() {
			end := track.End
			item.End = &end
		}
		items = append(items, item)
	}

	respond(w, r, http.StatusOK, openapi.GeotagTracks{Items: items})
}

func (*Api) PostGeotagTracks(w http.ResponseWriter, r *http.Request) {
	if !geotagAvailable() {
		problem(w, r, http.StatusNotFound, "Geotagging is not enabled")
		return
	}

	data := &openapi.PostGeotagTracksJSONBody{}
	if err := chirender.Decode(r, data); err != nil {
		problem(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(data.Filename) == "" {
		problem(w, r, http.StatusBadRequest, "filename is required")
		return
	}

	var content []byte
	switch {
	case data.ContentBase64 != nil && strings.TrimSpace(*data.ContentBase64) != "":
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(*data.ContentBase64))
		if err != nil {
			problem(w, r, http.StatusBadRequest, "invalid content_base64: "+err.Error())
			return
		}
		content = decoded
	case data.Content != nil && *data.Content != "":
		content = []byte(*data.Content)
	default:
		problem(w, r, http.StatusBadRequest, "content or content_base64 is required")
		return
	}

	track, created, err := globalGeotag.Store.Upload(data.Filename, content)
	if err != nil {
		problem(w, r, http.StatusBadRequest, err.Error())
		return
	}

	if globalGeotag.Config.AutoMatch && pipelineCoordinator != nil {
		if _, isNew := enqueueGeotagMatch(nil, nil, false); !isNew {
			log.Printf("geotag: match task already queued after upload")
		}
	}

	matched := 0
	if counts, err := imageSource.DB().CountDerivedByTrack(); err == nil {
		matched = counts[track.ID]
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	respond(w, r, status, geotagTrackResponse(track, matched))
}

func (*Api) DeleteGeotagTracksId(w http.ResponseWriter, r *http.Request, id openapi.GeotagTrackIdPathParam) {
	if !geotagAvailable() {
		problem(w, r, http.StatusNotFound, "Geotagging is not enabled")
		return
	}
	deleted, err := globalGeotag.Store.Delete(string(id))
	if err != nil {
		problem(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if !deleted {
		problem(w, r, http.StatusNotFound, "Track not found")
		return
	}

	<-imageSource.DB().ClearDerivedGeo(string(id))
	imageSource.DB().WaitForCommit()
	imageSource.ClearInfoCache()
	invalidateAllCollections()
	w.WriteHeader(http.StatusNoContent)
}

func (*Api) PostGeotagTracksIdMatch(w http.ResponseWriter, r *http.Request, id openapi.GeotagTrackIdPathParam) {
	if !geotagAvailable() {
		problem(w, r, http.StatusNotFound, "Geotagging is not enabled")
		return
	}
	if err := globalGeotag.Scan(); err != nil {
		log.Printf("geotag: unable to refresh tracks: %v", err)
	}
	track, ok := globalGeotag.Store.Track(string(id))
	if !ok {
		problem(w, r, http.StatusNotFound, "Track not found")
		return
	}

	data := &openapi.PostGeotagTracksIdMatchJSONBody{}
	if err := decodeOptionalJSON(r, data); err != nil {
		problem(w, r, http.StatusBadRequest, err.Error())
		return
	}
	force := data.Force != nil && *data.Force

	targets, dirs, collectionID, collectionName, err := geotagMatchTargets(data.CollectionId)
	if err != nil {
		problem(w, r, http.StatusBadRequest, err.Error())
		return
	}

	pt, isNew := pipelineCoordinator.AddGeotagMatch(
		collectionID, collectionName, dirs, 0, []string{track.ID}, force,
	)
	invalidateGeotagTargets(pt, targets)
	respondGeotagTask(w, r, pt, collectionID, isNew)
}

func (*Api) PostGeotagMatch(w http.ResponseWriter, r *http.Request) {
	if !geotagAvailable() {
		problem(w, r, http.StatusNotFound, "Geotagging is not enabled")
		return
	}

	data := &openapi.PostGeotagMatchJSONBody{}
	if err := decodeOptionalJSON(r, data); err != nil {
		problem(w, r, http.StatusBadRequest, err.Error())
		return
	}
	force := data.Force != nil && *data.Force

	targets, dirs, collectionID, collectionName, err := geotagMatchTargets(data.CollectionId)
	if err != nil {
		problem(w, r, http.StatusBadRequest, err.Error())
		return
	}

	pt, isNew := pipelineCoordinator.AddGeotagMatch(collectionID, collectionName, dirs, 0, nil, force)
	invalidateGeotagTargets(pt, targets)
	respondGeotagTask(w, r, pt, collectionID, isNew)
}

func (*Api) GetGeotagTracksIdPoints(w http.ResponseWriter, r *http.Request, id openapi.GeotagTrackIdPathParam) {
	if !geotagAvailable() {
		problem(w, r, http.StatusNotFound, "Geotagging is not enabled")
		return
	}
	track, ok := globalGeotag.Store.Track(string(id))
	if !ok {
		problem(w, r, http.StatusNotFound, "Track not found")
		return
	}

	segments := make([]openapi.GeotagSegment, 0, len(track.Segments))
	for _, segment := range track.Segments {
		points := make([]openapi.GeotagPoint, 0, len(segment.Points))
		for _, point := range segment.Points {
			apiPoint := openapi.GeotagPoint{
				Lat: point.Latitude,
				Lng: point.Longitude,
			}
			if point.HasElevation {
				elevation := point.Elevation
				apiPoint.Elevation = &elevation
			}
			if point.HasTime {
				at := point.Time
				apiPoint.Time = &at
			}
			points = append(points, apiPoint)
		}
		segments = append(segments, openapi.GeotagSegment{Points: points})
	}
	respond(w, r, http.StatusOK, openapi.GeotagTrackPoints{
		Id:       track.ID,
		Segments: segments,
	})
}

func (*Api) GetFilesIdDownloadFilename(w http.ResponseWriter, r *http.Request, id openapi.FileIdPathParam, filename openapi.FilenamePathParam) {
	path, err := imageSource.GetImagePath(image.ImageId(id))
	if err == image.ErrNotFound {
		problem(w, r, http.StatusNotFound, "File not found")
		return
	}
	if err != nil {
		problem(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	downloadName := filepath.Base(string(filename))
	if downloadName == "." || downloadName == "" {
		downloadName = filepath.Base(path)
	}
	w.Header().Set("Content-Disposition", contentDisposition(downloadName))
	w.Header().Set("Cache-Control", "private, no-store")

	info, found, err := imageSource.DB().GetGeotagInfo(image.ImageId(id))
	if err != nil {
		log.Printf("geotag: unable to read download info for %d: %v", id, err)
	}
	if found && info.HasDerived && !info.HasEXIFGPS && geotagAvailable() && globalGeotag.ExifWriteAvailable() && imageSource.IsSupportedImage(path) {
		copyPath, err := globalGeotag.Exif.WriteGPSCopy(r.Context(), path, geotag.Match{
			Latitude:     info.Derived.Latitude,
			Longitude:    info.Derived.Longitude,
			Elevation:    info.Derived.Elevation,
			HasElevation: info.Derived.HasElevation,
			AtUnix:       info.Derived.AtUnix,
		})
		if err == nil {
			defer globalGeotag.Exif.Cleanup(copyPath)
			w.Header().Set("X-Photofield-Geotag", "embedded")
			http.ServeFile(w, r, copyPath)
			return
		}
		log.Printf("geotag: unable to embed GPS into download for %d: %v", id, err)
		w.Header().Set("X-Photofield-Geotag", "failed")
	} else if found && info.HasDerived && !info.HasEXIFGPS {
		if !imageSource.IsSupportedImage(path) {
			w.Header().Set("X-Photofield-Geotag", "unsupported")
		} else {
			w.Header().Set("X-Photofield-Geotag", "unavailable")
		}
	} else {
		w.Header().Set("X-Photofield-Geotag", "original")
	}

	http.ServeFile(w, r, path)
}

// cleanupOrphanedGeotagMatches removes derived coordinates whose GPX file no
// longer exists, e.g. after a file was deleted outside the application.
func cleanupOrphanedGeotagMatches(tracks []*geotag.Track) {
	active := make(map[string]struct{}, len(tracks))
	for _, track := range tracks {
		active[track.ID] = struct{}{}
	}
	derivedIDs, err := imageSource.DB().ListDerivedTrackIDs()
	if err != nil {
		log.Printf("geotag: unable to list derived tracks: %v", err)
		return
	}
	cleared := false
	for _, trackID := range derivedIDs {
		if _, ok := active[trackID]; ok {
			continue
		}
		<-imageSource.DB().ClearDerivedGeo(trackID)
		cleared = true
	}
	if cleared {
		imageSource.ClearInfoCache()
		invalidateAllCollections()
	}
}

func geotagMatchTargets(collectionID *openapi.CollectionId) ([]*collection.Collection, []string, string, string, error) {
	if collectionID != nil && *collectionID != "" {
		selected := getCollectionById(string(*collectionID))
		if selected == nil {
			return nil, nil, "", "", errCollectionNotFound
		}
		return []*collection.Collection{selected}, selected.Dirs, selected.Id, selected.Name, nil
	}

	targets := make([]*collection.Collection, 0, len(collections))
	seen := make(map[string]struct{})
	dirs := make([]string, 0, len(collections))
	for i := range collections {
		target := &collections[i]
		targets = append(targets, target)
		for _, dir := range target.Dirs {
			if _, ok := seen[dir]; ok {
				continue
			}
			seen[dir] = struct{}{}
			dirs = append(dirs, dir)
		}
	}
	if len(targets) == 0 {
		return nil, nil, "", "", errNoCollections
	}
	return targets, dirs, "", "", nil
}

func respondGeotagTask(w http.ResponseWriter, r *http.Request, pt *inttask.Task, collectionID string, isNew bool) {
	t := pipelineTaskResponse(pt, inttask.TypeGeotagMatch, collectionID)
	status := http.StatusAccepted
	if !isNew {
		status = http.StatusConflict
	}
	respond(w, r, status, taskItems(t))
}

func invalidateGeotagTargets(pt *inttask.Task, targets []*collection.Collection) {
	go func() {
		<-pt.Completed()
		for _, target := range targets {
			target.Invalidate()
		}
	}()
}

func invalidateAllCollections() {
	for i := range collections {
		collections[i].Invalidate()
	}
}

func enqueueGeotagMatch(collectionID *openapi.CollectionId, trackIDs []string, force bool) (*inttask.Task, bool) {
	targets, dirs, id, name, err := geotagMatchTargets(collectionID)
	if err != nil {
		log.Printf("geotag: unable to enqueue match: %v", err)
		return nil, false
	}
	pt, isNew := pipelineCoordinator.AddGeotagMatch(id, name, dirs, 0, trackIDs, force)
	invalidateGeotagTargets(pt, targets)
	return pt, isNew
}

func geotagTrackResponse(track *geotag.Track, matchedCount int) openapi.GeotagTrack {
	item := openapi.GeotagTrack{
		Id:              track.ID,
		Filename:        track.Filename,
		PointCount:      track.PointCount,
		TimedPointCount: track.TimedPointCount,
		MatchedCount:    matchedCount,
		Bounds: &openapi.GeotagBounds{
			MinLat: track.MinLatitude,
			MinLng: track.MinLongitude,
			MaxLat: track.MaxLatitude,
			MaxLng: track.MaxLongitude,
		},
	}
	if track.Name != "" {
		name := track.Name
		item.Name = &name
	}
	if track.Description != "" {
		description := track.Description
		item.Description = &description
	}
	if !track.Start.IsZero() {
		start := track.Start
		item.Start = &start
	}
	if !track.End.IsZero() {
		end := track.End
		item.End = &end
	}
	return item
}

// decodeOptionalJSON decodes an optional JSON request body. Both an absent
// body and an empty body are accepted.
func decodeOptionalJSON[T any](r *http.Request, target *T) error {
	if r.Body == nil || r.ContentLength == 0 {
		return nil
	}
	if err := chirender.Decode(r, target); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	return nil
}

func contentDisposition(filename string) string {
	value := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	if value == "" {
		return "attachment"
	}
	return value
}

var (
	errCollectionNotFound = errors.New("collection not found")
	errNoCollections      = errors.New("no collections configured")
)
