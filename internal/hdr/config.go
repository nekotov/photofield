package hdr

// Config controls HDR preview generation.
type Config struct {
	// Generator is "auto", "lightcraft", or "builtin". Auto prefers Lightcraft
	// when the CLI is available and falls back to the built-in fusion.
	Generator string `json:"generator"`

	// LightcraftPath overrides the lightcraft-cli binary path.
	LightcraftPath string `json:"lightcraft_path"`

	// PreviewSize is the long edge of the generated preview.
	PreviewSize int `json:"preview_size"`

	// MobileSize is the long edge of the JPEG and 16-bit TIFF exports
	// generated for phones and Lightroom mobile.
	MobileSize int `json:"mobile_size"`

	// Sharpen is passed to Lightcraft's detail.sharpenAmount control.
	Sharpen float64 `json:"sharpen"`

	// KeepDNG keeps the merged DNG next to the preview cache for download.
	KeepDNG bool `json:"keep_dng"`

	// Deghost is Lightcraft's deghost mode: none, low, medium, or high.
	Deghost string `json:"deghost"`
}
