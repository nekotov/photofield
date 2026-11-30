package hdr

import (
	stdimage "image"
	"image/color"
	"testing"
)

func TestFuse(t *testing.T) {
	const w, h = 64, 48
	makeImage := func(rScale, gScale, bScale uint8) *stdimage.RGBA {
		img := stdimage.NewRGBA(stdimage.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				r := uint8((x * 255 / (w - 1)) * int(rScale) / 255)
				g := uint8((y * 255 / (h - 1)) * int(gScale) / 255)
				b := uint8(((x + y) * 255 / (w + h - 2)) * int(bScale) / 255)
				img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
		return img
	}

	result, err := Fuse([]stdimage.Image{
		makeImage(255, 255, 255),
		makeImage(80, 80, 80),
		makeImage(160, 160, 160),
	}, []float64{0, -2, 2})
	if err != nil {
		t.Fatalf("Fuse: %v", err)
	}
	if result == nil {
		t.Fatal("nil result")
	}
	if b := result.Bounds(); b.Dx() != w || b.Dy() != h {
		t.Fatalf("unexpected bounds %v", b)
	}
	var sum, n float64
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, _ := result.At(x, y).RGBA()
			sum += float64(r+g+b) / 3
			n++
		}
	}
	if mean := sum / n / 65535; mean < 0.01 {
		t.Fatalf("fused image is black, mean=%v", mean)
	}
}
