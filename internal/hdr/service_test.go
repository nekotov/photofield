package hdr

import (
	stdimage "image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/tiff"
)

func TestWriteJPEGFromTIFF(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.tif")
	dst := filepath.Join(dir, "mobile.jpg")

	img := stdimage.NewRGBA64(stdimage.Rect(0, 0, 8, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA64(x, y, color.RGBA64{
				R: uint16(x * 8192),
				G: uint16(y * 10922),
				B: 32768,
				A: 65535,
			})
		}
	}

	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := tiff.Encode(f, img, &tiff.Options{Compression: tiff.Deflate}); err != nil {
		_ = f.Close()
		t.Fatalf("encode TIFF: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	if err := writeJPEGFromTIFF(src, dst); err != nil {
		t.Fatalf("writeJPEGFromTIFF: %v", err)
	}

	out, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	decoded, err := jpeg.Decode(out)
	if err != nil {
		t.Fatalf("decode JPEG: %v", err)
	}
	if b := decoded.Bounds(); b.Dx() != 8 || b.Dy() != 6 {
		t.Fatalf("unexpected bounds %v", b)
	}
}
