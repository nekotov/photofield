package geotag

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type cachedTrack struct {
	modTime time.Time
	size    int64
	track   *Track
}

// Store manages track files on disk. The files are the source of truth; the
// in-memory track list is just a cache and can always be rebuilt by Scan.
type Store struct {
	config Config
	dir    string

	mu     sync.RWMutex
	tracks []*Track
	byID   map[string]*Track
	cache  map[string]cachedTrack
}

// NewStore creates a track store rooted at the configured directory.
func NewStore(config Config, dataDir string) *Store {
	return &Store{
		config: config,
		dir:    config.DirPath(dataDir),
		byID:   make(map[string]*Track),
		cache:  make(map[string]cachedTrack),
	}
}

// Dir returns the absolute or data-dir-relative track directory.
func (s *Store) Dir() string {
	return s.dir
}

// Scan rescans the track directory and replaces the in-memory track list.
func (s *Store) Scan() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanLocked()
}

func (s *Store) scanLocked() error {
	if !s.config.Enable {
		return nil
	}

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("unable to create track directory %s: %w", s.dir, err)
	}

	limit := s.config.MaxFileSizeBytes()
	if limit < 1<<20 {
		limit = 1 << 20
	}
	if limit > maxTrackFileBytes {
		limit = maxTrackFileBytes
	}

	type fileInfo struct {
		path    string
		name    string
		modTime time.Time
		size    int64
	}
	files := make([]fileInfo, 0)
	err := filepath.WalkDir(s.dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			log.Printf("geotag: unable to read %s: %v", path, err)
			return nil
		}
		if entry.IsDir() {
			// Skip hidden directories such as .git or thumbnails.
			if path != s.dir && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !IsTrackFile(entry.Name()) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			log.Printf("geotag: unable to stat %s: %v", path, err)
			return nil
		}
		if info.Size() > limit {
			log.Printf("geotag: skipping %s, file exceeds maximum size (%d > %d)", path, info.Size(), limit)
			return nil
		}
		files = append(files, fileInfo{
			path:    path,
			name:    entry.Name(),
			modTime: info.ModTime(),
			size:    info.Size(),
		})
		return nil
	})
	if err != nil {
		return err
	}

	tracks := make([]*Track, 0, len(files))
	byID := make(map[string]*Track, len(files))
	nextCache := make(map[string]cachedTrack, len(files))

	for _, file := range files {
		if cached, ok := s.cache[file.path]; ok &&
			cached.size == file.size &&
			cached.modTime.Equal(file.modTime) {
			nextCache[file.path] = cached
			if _, exists := byID[cached.track.ID]; !exists {
				tracks = append(tracks, cached.track)
				byID[cached.track.ID] = cached.track
			}
			continue
		}

		track, err := readTrackFile(file.path, file.name, limit)
		if err != nil {
			log.Printf("geotag: unable to parse %s: %v", file.path, err)
			continue
		}
		track.ModTime = file.modTime
		track.Size = file.size
		nextCache[file.path] = cachedTrack{
			modTime: file.modTime,
			size:    file.size,
			track:   track,
		}
		if _, exists := byID[track.ID]; exists {
			// Identical content can be present under multiple names; keep one.
			continue
		}
		tracks = append(tracks, track)
		byID[track.ID] = track
	}

	sort.SliceStable(tracks, func(i, j int) bool {
		a, b := tracks[i], tracks[j]
		if a.Start.IsZero() != b.Start.IsZero() {
			return !a.Start.IsZero()
		}
		if !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start)
		}
		return a.Filename < b.Filename
	})

	s.tracks = tracks
	s.byID = byID
	s.cache = nextCache
	return nil
}

func readTrackFile(path, filename string, limit int64) (*Track, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return ReadTrack(file, limit, filename, path)
}

// Tracks returns the currently loaded tracks sorted by start time.
func (s *Store) Tracks() []*Track {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tracks := make([]*Track, len(s.tracks))
	copy(tracks, s.tracks)
	return tracks
}

// Track returns a track by content hash.
func (s *Store) Track(id string) (*Track, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	track, ok := s.byID[id]
	return track, ok
}

// TrackIDs returns the IDs of all currently loaded tracks.
func (s *Store) TrackIDs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]string, 0, len(s.byID))
	for id := range s.byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Delete removes all files for a track ID.
func (s *Store) Delete(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	track, ok := s.byID[id]
	if !ok {
		return false, nil
	}

	paths := []string{track.Path}
	// Include duplicate files with the same content that were not chosen as
	// the canonical track during scan.
	for path, cached := range s.cache {
		if cached.track != nil && cached.track.ID == id && path != track.Path {
			paths = append(paths, path)
		}
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return false, fmt.Errorf("unable to delete %s: %w", path, err)
		}
	}
	if err := s.scanLocked(); err != nil {
		return true, err
	}
	return true, nil
}
