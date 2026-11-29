package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"photofield/internal/geotag"
	"photofield/internal/image"
	"photofield/internal/image/pipeline"
	inttask "photofield/internal/task"

	"github.com/golang/geo/s2"
)

func TestGeotagDefaults(t *testing.T) {
	initDefaults()
	if defaults.Geotag.Dir != "gpx" {
		t.Errorf("default geotag.dir = %q, want gpx", defaults.Geotag.Dir)
	}
	foundARW := false
	for _, extension := range defaults.Media.Images.Extensions {
		if extension == ".arw" {
			foundARW = true
		}
	}
	if !foundARW {
		t.Error("default images.extensions does not include .arw")
	}
	foundPreview := false
	for _, generator := range defaults.Media.Thumbnail.Generators {
		if generator.Type == image.SourceTypeExifTool {
			foundPreview = true
		}
	}
	if !foundPreview {
		t.Error("default thumbnail generators do not include the ExifTool preview source")
	}
	if defaults.Geotag.MaxTimeGap != "15m" {
		t.Errorf("default geotag.max_time_gap = %q", defaults.Geotag.MaxTimeGap)
	}
	if defaults.Geotag.MaxFileSize != "64Mi" {
		t.Errorf("default geotag.max_file_size = %q", defaults.Geotag.MaxFileSize)
	}
	if defaults.Geotag.PhotoTimezone != "auto" {
		t.Errorf("default geotag.photo_timezone = %q", defaults.Geotag.PhotoTimezone)
	}
}

func TestGeotagPipelineMatch(t *testing.T) {
	dir := t.TempDir()
	photosDir := filepath.Join(dir, "photos")
	photoPath := filepath.Join(photosDir, "IMG_0001.jpg")

	db := image.NewDatabase(filepath.Join(dir, "cache.db"), migrations)
	defer db.Close()

	if err := db.Write(photoPath, image.Info{}, image.AppendPath); err != nil {
		t.Fatal(err)
	}
	info := image.Info{
		Width:       100,
		Height:      100,
		Orientation: image.Normal,
		DateTime:    time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC),
		LatLng:      image.NaNLatLng(),
	}
	if err := db.Write(photoPath, info, image.UpdateMeta); err != nil {
		t.Fatal(err)
	}
	<-db.CommitBarrier()

	var id image.ImageId
	for idPath := range db.ListIdPaths([]string{photosDir}, 0) {
		id = idPath.Id
	}

	service, err := geotag.NewService(geotag.Config{
		Enable:        true,
		Dir:           "gpx",
		MaxTimeGap:    "15m",
		MaxSpeedKmh:   250,
		PhotoTimezone: "UTC",
	}, dir, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	gpx := `<?xml version="1.0"?><gpx version="1.1">
		<trk><trkseg>
			<trkpt lat="52.5" lon="13.4"><time>2024-06-15T11:55:00Z</time></trkpt>
			<trkpt lat="52.51" lon="13.41"><time>2024-06-15T12:05:00Z</time></trkpt>
		</trkseg></trk></gpx>`
	trackDir := service.Store.Dir()
	if err := os.MkdirAll(trackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(trackDir, "trip.gpx"), []byte(gpx), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := service.Scan(); err != nil {
		t.Fatal(err)
	}

	task := inttask.NewGeotagMatchTask("test-album", "Test Album", []string{photosDir}, 0, nil, false)
	err = pipeline.RunGeotagMatch(context.Background(), pipeline.Config{
		DB:                  db,
		Geotag:              service,
		InvalidateInfoCache: func() {},
	}, task)
	if err != nil {
		t.Fatalf("RunGeotagMatch() error = %v", err)
	}

	got, ok := db.Get(id)
	if !ok {
		t.Fatal("photo not found")
	}
	if !image.IsValidLatLng(got.LatLng) {
		t.Fatal("expected a derived location")
	}
	if !closeDegrees(got.LatLng.Lat.Degrees(), 52.505) || !closeDegrees(got.LatLng.Lng.Degrees(), 13.405) {
		t.Errorf("LatLng = %v, want 52.505,13.405", got.LatLng)
	}
	done, total := task.Progress()
	if done != 1 || total != 1 {
		t.Errorf("task progress = %d/%d, want 1/1", done, total)
	}
}

func closeDegrees(a, b float64) bool {
	const epsilon = 1e-9
	diff := a - b
	return diff > -epsilon && diff < epsilon
}

func TestDerivedGeoDatabasePrecedence(t *testing.T) {
	dir := t.TempDir()
	db := image.NewDatabase(filepath.Join(dir, "cache.db"), migrations)
	defer db.Close()

	photoPath := filepath.Join(dir, "photos", "IMG_0001.jpg")
	if err := db.Write(photoPath, image.Info{}, image.AppendPath); err != nil {
		t.Fatal(err)
	}
	<-db.CommitBarrier()

	var id image.ImageId
	for idPath := range db.ListIdPaths([]string{dir}, 0) {
		id = idPath.Id
	}
	if id == 0 {
		t.Fatal("photo was not indexed")
	}

	// Metadata without EXIF GPS.
	info := image.Info{
		Width:       100,
		Height:      100,
		Orientation: image.Normal,
		DateTime:    time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC),
		LatLng:      image.NaNLatLng(),
	}
	if err := db.Write(photoPath, info, image.UpdateMeta); err != nil {
		t.Fatal(err)
	}
	<-db.CommitBarrier()

	derived := image.DerivedGeo{
		Latitude:     52.5,
		Longitude:    13.4,
		Elevation:    100,
		HasElevation: true,
		TrackID:      "abc123",
		AtUnix:       info.DateTime.Unix(),
	}
	if err := db.WriteDerivedGeo(id, derived); err != nil {
		t.Fatal(err)
	}
	<-db.CommitBarrier()

	got, ok := db.Get(id)
	if !ok {
		t.Fatal("Get() did not find photo")
	}
	if got.LatLng.Lat.Degrees() != 52.5 || got.LatLng.Lng.Degrees() != 13.4 {
		t.Errorf("derived LatLng = %v, want 52.5,13.4", got.LatLng)
	}

	geotagInfo, found, err := db.GetGeotagInfo(id)
	if err != nil || !found {
		t.Fatalf("GetGeotagInfo() = %v, %v", found, err)
	}
	if geotagInfo.HasEXIFGPS {
		t.Error("expected no EXIF GPS")
	}
	if !geotagInfo.HasDerived || geotagInfo.Derived.TrackID != "abc123" {
		t.Errorf("derived info = %+v", geotagInfo)
	}

	counts, err := db.CountDerivedByTrack()
	if err != nil {
		t.Fatal(err)
	}
	if counts["abc123"] != 1 {
		t.Errorf("CountDerivedByTrack() = %v", counts)
	}

	// EXIF GPS must win over derived coordinates.
	info.LatLng = s2.LatLngFromDegrees(10, 20)
	if err := db.Write(photoPath, info, image.UpdateMeta); err != nil {
		t.Fatal(err)
	}
	<-db.CommitBarrier()
	got, _ = db.Get(id)
	if got.LatLng.Lat.Degrees() != 10 || got.LatLng.Lng.Degrees() != 20 {
		t.Errorf("EXIF LatLng = %v, want 10,20", got.LatLng)
	}

	// Real EXIF GPS clears the derived match, so a later metadata re-index
	// without GPS cannot resurrect stale derived coordinates.
	info.LatLng = image.NaNLatLng()
	if err := db.Write(photoPath, info, image.UpdateMeta); err != nil {
		t.Fatal(err)
	}
	<-db.CommitBarrier()
	got, _ = db.Get(id)
	if image.IsValidLatLng(got.LatLng) {
		t.Errorf("expected no location after EXIF GPS was removed, got %v", got.LatLng)
	}

	// A changed capture time means the file was likely replaced, so the
	// derived match must be cleared.
	if err := db.WriteDerivedGeo(id, derived); err != nil {
		t.Fatal(err)
	}
	<-db.CommitBarrier()
	info.DateTime = info.DateTime.Add(time.Hour)
	if err := db.Write(photoPath, info, image.UpdateMeta); err != nil {
		t.Fatal(err)
	}
	<-db.CommitBarrier()
	got, _ = db.Get(id)
	if image.IsValidLatLng(got.LatLng) {
		t.Errorf("expected derived location to be cleared after time change, got %v", got.LatLng)
	}

	// Clearing derived coordinates leaves the photo unlocated.
	if err := db.WriteDerivedGeo(id, derived); err != nil {
		t.Fatal(err)
	}
	<-db.CommitBarrier()
	<-db.ClearDerivedGeo("abc123")
	got, _ = db.Get(id)
	if image.IsValidLatLng(got.LatLng) {
		t.Errorf("expected no location after clear, got %v", got.LatLng)
	}
}
