package main

import (
	"errors"
	goimage "image"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"photofield/internal/codec"
)

func testEncoder(fn codec.EncodeFunc) codec.Encoder {
	return codec.Encoder{
		ContentType: "image/jpeg",
		Func:        fn,
		Type:        codec.EncoderType{Subtype: "jpeg"},
	}
}

var testMediaRange = codec.MediaRange{Type: "image", Subtype: "*"}

func TestWriteEncodedImageSuccess(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/preview", nil)
	rec.Header().Set("Content-Type", "image/jpeg")
	rec.Header().Set("Vary", "Accept")

	writeEncodedImage(rec, req, testEncoder(func(w io.Writer, _ goimage.Image, _ int) error {
		_, err := w.Write([]byte("image"))
		return err
	}), testMediaRange, goimage.NewRGBA(goimage.Rect(0, 0, 1, 1)), 80)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Body.String(); got != "image" {
		t.Fatalf("body = %q, want %q", got, "image")
	}
	if got := rec.Header().Get("Content-Length"); got != "5" {
		t.Fatalf("Content-Length = %q, want %q", got, "5")
	}
}

func TestWriteEncodedImageEncodingError(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/preview", nil)
	rec.Header().Set("Content-Type", "image/jpeg")
	rec.Header().Set("Vary", "Accept")
	rec.Header().Set("Cache-Control", "max-age=86400")

	writeEncodedImage(rec, req, testEncoder(func(w io.Writer, _ goimage.Image, _ int) error {
		_, _ = w.Write([]byte("partial"))
		return errors.New("encode failed")
	}), testMediaRange, goimage.NewRGBA(goimage.Rect(0, 0, 1, 1)), 80)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want %q", got, "no-store")
	}
	if got := rec.Header().Get("Content-Type"); got == "image/jpeg" {
		t.Fatalf("Content-Type was not reset for the error response")
	}
	if got := rec.Body.String(); got == "partial" {
		t.Fatalf("partial encoded image leaked into the error response")
	}
}
