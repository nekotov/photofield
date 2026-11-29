package geotag

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreScanDelete(t *testing.T) {
	dataDir := t.TempDir()
	trackDir := filepath.Join(dataDir, "gpx")
	if err := os.MkdirAll(trackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(trackDir, "Trip 2024.gpx")
	if err := os.WriteFile(path, []byte(sampleGPX), 0o644); err != nil {
		t.Fatal(err)
	}

	store := NewStore(Config{Enable: true, Dir: "gpx"}, dataDir)
	if err := store.Scan(); err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	tracks := store.Tracks()
	if len(tracks) != 1 {
		t.Fatalf("Tracks() = %d, want 1", len(tracks))
	}
	track := tracks[0]
	if track.ID == "" {
		t.Fatal("expected parsed track")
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

func TestStoreSkipsInvalidGPX(t *testing.T) {
	dataDir := t.TempDir()
	trackDir := filepath.Join(dataDir, "gpx")
	if err := os.MkdirAll(trackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(trackDir, "bad.gpx"), []byte("<gpx/>"), 0o644); err != nil {
		t.Fatal(err)
	}

	store := NewStore(Config{Enable: true, Dir: "gpx"}, dataDir)
	if err := store.Scan(); err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(store.Tracks()) != 0 {
		t.Error("expected invalid GPX file to be skipped")
	}
}

func TestStoreDisabled(t *testing.T) {
	store := NewStore(Config{Enable: false}, t.TempDir())
	if err := store.Scan(); err != nil {
		t.Fatalf("Scan() on disabled store error = %v", err)
	}
	if len(store.Tracks()) != 0 {
		t.Error("expected no tracks on disabled store")
	}
}
