package geotag

import (
	"context"
	"crypto/sha256"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWriteGPSCopyDoesNotModifyOriginal(t *testing.T) {
	exifTool, err := exec.LookPath("exiftool")
	if err != nil {
		t.Skip("exiftool not installed")
	}

	dir := t.TempDir()
	source := filepath.Join(dir, "photo.jpg")
	file, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{R: 128, G: 64, B: 32, A: 255})
		}
	}
	if err := jpeg.Encode(file, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	file.Close()

	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	beforeHash := sha256.Sum256(before)

	writer := NewExifWriter(exifTool, filepath.Join(dir, "tmp"), 1)
	if !writer.Available() {
		t.Fatal("expected exiftool writer to be available")
	}
	at := time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC)
	copyPath, err := writer.WriteGPSCopy(context.Background(), source, Match{
		Latitude:     52.5,
		Longitude:    13.4,
		Elevation:    100,
		HasElevation: true,
		AtUnix:       at.Unix(),
	})
	if err != nil {
		t.Fatalf("WriteGPSCopy() error = %v", err)
	}
	defer writer.Cleanup(copyPath)

	after, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	afterHash := sha256.Sum256(after)
	if beforeHash != afterHash {
		t.Error("original file was modified")
	}

	output, err := exec.Command(
		exifTool,
		"-n", "-s3",
		"-GPSLatitude", "-GPSLongitude", "-GPSAltitude",
		copyPath,
	).Output()
	if err != nil {
		t.Fatalf("exiftool read failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) < 3 {
		t.Fatalf("unexpected exiftool output: %q", output)
	}
	lat, _ := strconv.ParseFloat(lines[0], 64)
	lng, _ := strconv.ParseFloat(lines[1], 64)
	elevation, _ := strconv.ParseFloat(lines[2], 64)
	if lat != 52.5 || lng != 13.4 {
		t.Errorf("coordinates = %v,%v, want 52.5,13.4", lat, lng)
	}
	if elevation != 100 {
		t.Errorf("elevation = %v, want 100", elevation)
	}
}
