package exiftool

import (
	"context"
	"os"
	"testing"

	"photofield/internal/io"
)

func TestEmbeddedPreview(t *testing.T) {
	path := os.Getenv("PHOTOFIELD_TEST_ARW")
	if path == "" {
		t.Skip("set PHOTOFIELD_TEST_ARW to an ARW file to test embedded previews")
	}
	exifToolPath := FindPath()
	if exifToolPath == "" {
		t.Skip("exiftool not installed")
	}

	source := New("PreviewImage", exifToolPath, 256, 256, io.FitInside)
	defer source.Close()

	result := source.GetWithSize(
		context.Background(),
		1,
		path,
		io.Size{X: 6048, Y: 4024},
	)
	if result.Error != nil {
		t.Fatalf("GetWithSize() error = %v", result.Error)
	}
	if result.Image == nil {
		t.Fatal("expected a preview image")
	}
	bounds := result.Image.Bounds()
	if bounds.Dx() > 256 || bounds.Dy() > 256 {
		t.Errorf("preview was not resized: %v", bounds)
	}
}
