package geotag

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreUploadScanDelete(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(Config{Enable: true, Dir: "gpx"}, dataDir)

	track, created, err := store.Upload("Trip 2024.gpx", []byte(sampleGPX))
	if err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	if !created {
		t.Error("expected uploaded track to be created")
	}
	if track == nil || track.ID == "" {
		t.Fatal("expected parsed track")
	}
	path := filepath.Join(dataDir, "gpx", "Trip-2024-"+track.ID[:8]+".gpx")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("uploaded file not found: %v", err)
	}

	tracks := store.Tracks()
	if len(tracks) != 1 {
		t.Fatalf("Tracks() = %d, want 1", len(tracks))
	}

	// Uploading identical content deduplicates.
	existing, created, err := store.Upload("copy.gpx", []byte(sampleGPX))
	if err != nil {
		t.Fatalf("duplicate Upload() error = %v", err)
	}
	if created {
		t.Error("expected duplicate upload to be deduplicated")
	}
	if existing.ID != track.ID {
		t.Error("expected same track ID for duplicate content")
	}

	// A fresh store should discover the file from disk.
	fresh := NewStore(Config{Enable: true, Dir: "gpx"}, dataDir)
	if err := fresh.Scan(); err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(fresh.Tracks()) != 1 {
		t.Fatalf("fresh Tracks() = %d, want 1", len(fresh.Tracks()))
	}

	deleted, err := fresh.Delete(track.ID)
	if err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if !deleted {
		t.Error("expected track to be deleted")
	}
	if len(fresh.Tracks()) != 0 {
		t.Errorf("Tracks() after delete = %d, want 0", len(fresh.Tracks()))
	}
}

func TestStoreRejectsInvalidGPX(t *testing.T) {
	store := NewStore(Config{Enable: true, Dir: "gpx"}, t.TempDir())
	if _, _, err := store.Upload("bad.gpx", []byte("<gpx/>")); err == nil {
		t.Error("expected invalid GPX upload to fail")
	}
}

func TestStoreDisabled(t *testing.T) {
	store := NewStore(Config{Enable: false}, t.TempDir())
	if err := store.Scan(); err != nil {
		t.Fatalf("Scan() on disabled store error = %v", err)
	}
	if _, _, err := store.Upload("x.gpx", []byte(sampleGPX)); err == nil {
		t.Error("expected disabled store upload to fail")
	}
}
