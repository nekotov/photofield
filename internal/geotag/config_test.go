package geotag

import (
	"path/filepath"
	"testing"
	"time"
)

func TestConfigDefaults(t *testing.T) {
	config := Config{}
	if got := config.DirPath("/data"); got != filepath.Join("/data", "gpx") {
		t.Errorf("DirPath() = %q", got)
	}
	if got := config.MaxTimeGapDuration(); got != 15*time.Minute {
		t.Errorf("MaxTimeGapDuration() = %v", got)
	}
	if got := config.MaxFileSizeBytes(); got != 64<<20 {
		t.Errorf("MaxFileSizeBytes() = %d", got)
	}
}

func TestConfigMaxFileSizeLegacyUploadKey(t *testing.T) {
	if got := (Config{MaxUploadSize: "10Mi"}).MaxFileSizeBytes(); got != 10_000_000 {
		t.Errorf("legacy MaxUploadSize fallback = %d, want %d", got, 10_000_000)
	}
	if got := (Config{MaxFileSize: "20Mi", MaxUploadSize: "10Mi"}).MaxFileSizeBytes(); got != 20_000_000 {
		t.Errorf("MaxFileSize precedence = %d, want %d", got, 20_000_000)
	}
}

func TestConfigAbsoluteDir(t *testing.T) {
	config := Config{Dir: "/tracks"}
	if got := config.DirPath("/data"); got != "/tracks" {
		t.Errorf("DirPath() = %q, want /tracks", got)
	}
}

func TestParseTimezone(t *testing.T) {
	tests := []struct {
		value      string
		auto       bool
		offsetSecs int
		hasLoc     bool
		wantError  bool
	}{
		{value: "", auto: true},
		{value: "auto", auto: true},
		{value: "UTC", hasLoc: true},
		{value: "+02:00", offsetSecs: 2 * 60 * 60, hasLoc: true},
		{value: "-05:00", offsetSecs: -5 * 60 * 60, hasLoc: true},
		{value: "Europe/Kyiv", hasLoc: true},
		{value: "not/a/zone", wantError: true},
		{value: "+99:99", wantError: true},
	}
	for _, test := range tests {
		t.Run(test.value, func(t *testing.T) {
			timezone, err := ParseTimezone(test.value)
			if test.wantError {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseTimezone() error = %v", err)
			}
			if timezone.Auto != test.auto {
				t.Errorf("Auto = %v, want %v", timezone.Auto, test.auto)
			}
			if test.hasLoc && timezone.Location == nil {
				t.Error("expected a location")
			}
			if test.offsetSecs != 0 {
				_, offset := time.Unix(0, 0).In(timezone.Location).Zone()
				if offset != test.offsetSecs {
					t.Errorf("offset = %d, want %d", offset, test.offsetSecs)
				}
			}
		})
	}
}
