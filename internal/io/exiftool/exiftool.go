package exiftool

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"log"
	"os/exec"
	"photofield/internal/io"
	"runtime/trace"
	"strings"
	"time"

	"golang.org/x/image/draw"
)

// Exif loads an embedded preview image from raw formats that FFmpeg and the
// native Go decoders cannot handle, such as Sony ARW.
type Exif struct {
	Tag    string            `json:"tag"`
	Width  int               `json:"width"`
	Height int               `json:"height"`
	Fit    io.AspectRatioFit `json:"fit"`

	path string
	sem  chan struct{}
}

// FindPath locates the exiftool binary in the system PATH
func FindPath() string {
	path, err := exec.LookPath("exiftool")
	if err != nil {
		log.Printf("exiftool not found: %s\n", err.Error())
		return ""
	}
	log.Printf("exiftool found at %s\n", path)
	return path
}

// New creates an embedded preview source backed by ExifTool.
func New(tag, exifToolPath string, width, height int, fit io.AspectRatioFit) *Exif {
	e := &Exif{
		Tag:    tag,
		Width:  width,
		Height: height,
		Fit:    fit,
	}

	// Use provided path or fallback to "exiftool"
	path := "exiftool"
	if exifToolPath != "" {
		path = exifToolPath
	}
	e.path = path
	e.sem = make(chan struct{}, 4)
	return e
}

func (e *Exif) Close() error {
	return nil
}

func (e *Exif) Name() string {
	return fmt.Sprintf("exiftool-%s", e.previewTag())
}

func (e *Exif) DisplayName() string {
	return "ExifTool Preview"
}

func (e *Exif) Ext() string {
	return ".jpg"
}

func (e *Exif) Size(original io.Size) io.Size {
	width, height := e.Width, e.Height
	if width <= 0 || height <= 0 {
		width, height = 1920, 1920
	}
	return io.Size{X: width, Y: height}.Fit(original, e.Fit)
}

func (e *Exif) GetDurationEstimate(size io.Size) time.Duration {
	return 100 * time.Millisecond
}

func (e *Exif) Rotate() bool {
	return false
}

func (e *Exif) Exists(ctx context.Context, id io.ImageId, path string) bool {
	return true
}

func (e *Exif) previewTags() []string {
	tags := make([]string, 0, 4)
	if e.Tag != "" {
		tags = append(tags, e.Tag)
	}
	for _, tag := range []string{"PreviewImage", "JpgFromRaw", "ThumbnailImage", "OtherImage"} {
		if tag == e.Tag {
			continue
		}
		tags = append(tags, tag)
	}
	return tags
}

func (e *Exif) previewTag() string {
	if e.Tag != "" {
		return e.Tag
	}
	return "PreviewImage"
}

func (e *Exif) Get(ctx context.Context, id io.ImageId, path string) io.Result {
	defer trace.StartRegion(ctx, "exiftool.Get").End()
	if e == nil || e.path == "" {
		return io.Result{Error: fmt.Errorf("exiftool not available")}
	}

	select {
	case e.sem <- struct{}{}:
		defer func() { <-e.sem }()
	case <-ctx.Done():
		return io.Result{Error: ctx.Err()}
	}

	var lastErr error
	for _, tag := range e.previewTags() {
		if err := ctx.Err(); err != nil {
			return io.Result{Error: err}
		}
		command := exec.CommandContext(ctx, e.path, "-b", "-"+tag, path)
		var stderr bytes.Buffer
		command.Stderr = &stderr
		data, err := command.Output()
		if err != nil {
			message := strings.TrimSpace(stderr.String())
			if message == "" {
				message = err.Error()
			}
			lastErr = fmt.Errorf("%s", message)
			continue
		}
		if len(data) == 0 {
			continue
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			lastErr = err
			continue
		}
		return io.Result{
			Image:       img,
			Orientation: io.SourceInfoOrientation,
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no embedded preview found")
	}
	log.Printf("exiftool preview failed for %s: %v", path, lastErr)
	return io.Result{Error: lastErr}
}

// GetWithSize loads the preview and resizes it for thumbnail generation.
func (e *Exif) GetWithSize(ctx context.Context, id io.ImageId, path string, original io.Size) io.Result {
	result := e.Get(ctx, id, path)
	if result.Image == nil || result.Error != nil {
		return result
	}
	if e.Width <= 0 || e.Height <= 0 {
		return result
	}

	bounds := result.Image.Bounds()
	if bounds.Dx() <= e.Width && bounds.Dy() <= e.Height {
		return result
	}
	target := io.Size{X: e.Width, Y: e.Height}.Fit(
		io.Size{X: bounds.Dx(), Y: bounds.Dy()},
		e.Fit,
	)
	if target.X <= 0 || target.Y <= 0 {
		return result
	}
	resized := image.NewRGBA(image.Rect(0, 0, target.X, target.Y))
	draw.ApproxBiLinear.Scale(resized, resized.Bounds(), result.Image, bounds, draw.Src, nil)
	result.Image = resized
	return result
}
