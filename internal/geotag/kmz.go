package geotag

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// ParseKMZ parses a KMZ archive and uses the contained KML document.
func ParseKMZ(content []byte, filename, path string) (*Track, error) {
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, fmt.Errorf("unable to parse KMZ: %w", err)
	}

	var selected *zip.File
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if !strings.EqualFold(filepath.Ext(file.Name), ".kml") {
			continue
		}
		if selected == nil || strings.EqualFold(filepath.Base(file.Name), "doc.kml") {
			selected = file
		}
		if strings.EqualFold(filepath.Base(file.Name), "doc.kml") {
			break
		}
	}
	if selected == nil {
		return nil, fmt.Errorf("KMZ contains no KML document")
	}

	stream, err := selected.Open()
	if err != nil {
		return nil, fmt.Errorf("unable to open KML in KMZ: %w", err)
	}
	defer stream.Close()

	kmlContent, err := io.ReadAll(io.LimitReader(stream, maxTrackUploadBytes))
	if err != nil {
		return nil, fmt.Errorf("unable to read KML in KMZ: %w", err)
	}
	track, err := ParseKML(kmlContent, filename, path)
	if err != nil {
		return nil, err
	}

	// Keep the KMZ file itself as the stable source of truth.
	track.ID = TrackID(content)
	track.Filename = filename
	track.Path = path
	return track, nil
}
