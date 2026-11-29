package image

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestApplyAssumeTimezone(t *testing.T) {
	location, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}

	wall := time.Date(2026, 11, 28, 8, 12, 35, 0, time.UTC)
	got := applyAssumeTimezone(wall, location)
	want := time.Date(2026, 11, 28, 8, 12, 35, 0, location)
	if !got.Equal(want) {
		t.Errorf("applyAssumeTimezone() = %v, want %v", got, want)
	}
	if _, offset := got.Zone(); offset != 3600 {
		t.Errorf("winter offset = %d, want 3600", offset)
	}

	summer := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	if _, offset := applyAssumeTimezone(summer, location).Zone(); offset != 7200 {
		t.Errorf("summer offset = %d, want 7200", offset)
	}

	if got := applyAssumeTimezone(wall, nil); got.Location() != time.UTC {
		t.Errorf("nil location changed timezone to %v", got.Location())
	}
}

func TestExifToolAssumeTimezone(t *testing.T) {
	exifTool, err := exec.LookPath("exiftool")
	if err != nil {
		t.Skip("exiftool not installed")
	}
	location, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "photo.jpg")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 100, G: 120, B: 140, A: 255})
		}
	}
	if err := jpeg.Encode(file, img, nil); err != nil {
		t.Fatal(err)
	}
	file.Close()

	// DateTimeOriginal intentionally has no timezone.
	command := exec.Command(
		exifTool,
		"-overwrite_original",
		"-DateTimeOriginal=2026:11:28 08:12:35",
		"-CreateDate=2026:11:28 08:12:35",
		"-ModifyDate=2026:11:28 08:12:35",
		path,
	)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("exiftool failed: %v\n%s", err, output)
	}

	decoder := NewDecoder(1, exifTool, location)
	defer decoder.Close()
	info := Info{}
	if _, err := decoder.DecodeInfo(path, &info); err != nil {
		t.Fatal(err)
	}
	if got, want := info.DateTime.Format("2006-01-02 15:04:05 -07:00"), "2026-11-28 08:12:35 +01:00"; got != want {
		t.Errorf("assumed DateTime = %q, want %q", got, want)
	}
	if want := time.Date(2026, 11, 28, 7, 12, 35, 0, time.UTC).Unix(); info.DateTime.Unix() != want {
		t.Errorf("assumed Unix = %d, want %d", info.DateTime.Unix(), want)
	}

	plain := NewDecoder(1, exifTool, nil)
	defer plain.Close()
	plainInfo := Info{}
	if _, err := plain.DecodeInfo(path, &plainInfo); err != nil {
		t.Fatal(err)
	}
	if got, want := plainInfo.DateTime.Format("2006-01-02 15:04:05 -07:00"), "2026-11-28 08:12:35 +00:00"; got != want {
		t.Errorf("default DateTime = %q, want %q", got, want)
	}
}
