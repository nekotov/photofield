package geotag

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ExifWriter creates temporary copies of images with GPS EXIF metadata added.
// It never writes to the original file.
type ExifWriter struct {
	exifToolPath string
	tempDir      string
	sem          chan struct{}
}

// NewExifWriter creates an ExifTool based GPS writer. An empty path means the
// writer is unavailable.
func NewExifWriter(exifToolPath, tempDir string, concurrency int) *ExifWriter {
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	}
	writer := &ExifWriter{
		exifToolPath: exifToolPath,
		tempDir:      tempDir,
		sem:          make(chan struct{}, concurrency),
	}
	if exifToolPath == "" {
		return writer
	}
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		// Keep the writer but make Available() false.
		writer.tempDir = ""
	}
	return writer
}

// Available reports whether ExifTool can be used.
func (w *ExifWriter) Available() bool {
	return w != nil && w.exifToolPath != "" && w.tempDir != ""
}

// WriteGPSCopy creates a copy of sourcePath with GPS tags derived from match.
// The returned path lives in a temporary directory and must be removed with
// Cleanup after it has been served.
func (w *ExifWriter) WriteGPSCopy(ctx context.Context, sourcePath string, match Match) (string, error) {
	if !w.Available() {
		return "", fmt.Errorf("exiftool is not available")
	}
	if mathIsInvalidCoordinate(match.Latitude, match.Longitude) {
		return "", fmt.Errorf("invalid coordinates %f,%f", match.Latitude, match.Longitude)
	}

	select {
	case w.sem <- struct{}{}:
		defer func() { <-w.sem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}

	extension := filepath.Ext(sourcePath)
	if extension == "" {
		extension = ".img"
	}
	tempDir, err := os.MkdirTemp(w.tempDir, "geotag-")
	if err != nil {
		return "", fmt.Errorf("unable to create temporary directory: %w", err)
	}
	outputPath := filepath.Join(tempDir, "geotagged"+extension)

	args := []string{
		"-q",
		"-o", outputPath,
		"-GPSLatitude=" + formatFloat(absFloat(match.Latitude)),
		"-GPSLatitudeRef=" + latitudeRef(match.Latitude),
		"-GPSLongitude=" + formatFloat(absFloat(match.Longitude)),
		"-GPSLongitudeRef=" + longitudeRef(match.Longitude),
		"-GPSMapDatum=WGS-84",
		"-GPSProcessingMethod=GPS",
	}
	if match.HasElevation {
		args = append(args,
			"-GPSAltitude="+formatFloat(absFloat(match.Elevation)),
			"-GPSAltitudeRef="+altitudeRef(match.Elevation),
		)
	}
	if match.AtUnix != 0 {
		at := time.Unix(match.AtUnix, 0).UTC()
		args = append(args,
			"-GPSDateStamp="+at.Format("2006:01:02"),
			"-GPSTimeStamp="+at.Format("15:04:05")+"Z",
		)
	}
	args = append(args, sourcePath)

	command := exec.CommandContext(ctx, w.exifToolPath, args...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		os.RemoveAll(tempDir)
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return "", fmt.Errorf("exiftool failed: %s", message)
	}

	info, err := os.Stat(outputPath)
	if err != nil || info.Size() == 0 {
		os.RemoveAll(tempDir)
		if err == nil {
			err = fmt.Errorf("exiftool produced an empty file")
		}
		return "", err
	}
	return outputPath, nil
}

// Cleanup removes a file returned by WriteGPSCopy and its temporary directory.
func (w *ExifWriter) Cleanup(path string) {
	if path == "" {
		return
	}
	os.RemoveAll(filepath.Dir(path))
}

func formatFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func absFloat(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
}

func latitudeRef(latitude float64) string {
	if latitude < 0 {
		return "S"
	}
	return "N"
}

func longitudeRef(longitude float64) string {
	if longitude < 0 {
		return "W"
	}
	return "E"
}

func altitudeRef(elevation float64) string {
	if elevation < 0 {
		return "1"
	}
	return "0"
}

func mathIsInvalidCoordinate(lat, lng float64) bool {
	return math.IsNaN(lat) || math.IsNaN(lng) ||
		lat < -90 || lat > 90 || lng < -180 || lng > 180 ||
		(lat == 0 && lng == 0)
}
