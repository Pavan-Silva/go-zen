package system

import (
	"regexp"
	"strings"
	"testing"
)

func TestBanner(t *testing.T) {
	banner := Banner(":8080", false)

	if !strings.Contains(banner, "ZEN") {
		t.Fatal("banner should contain 'ZEN'")
	}
	if !strings.Contains(banner, ":8080") {
		t.Fatal("banner should contain address")
	}
}

func TestBanner_VersionOverride(t *testing.T) {
	origVersion := Version
	Version = "2.1.0"
	defer func() { Version = origVersion }()

	banner := Banner(":8080", false)
	if !strings.Contains(banner, "v2.1.0") {
		t.Fatalf("banner should contain version; got: %s", banner)
	}
}

func TestBanner_NoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if banner := Banner(":8080", false); strings.Contains(banner, "\033[") {
		t.Fatalf("NO_COLOR banner should contain no ANSI escapes: %q", banner)
	}
}

func TestBanner_UsesOnlyGrayscaleColors(t *testing.T) {
	colors := regexp.MustCompile(`38;2;(\d+);(\d+);(\d+)m`).FindAllStringSubmatch(Banner(":8080", false), -1)
	if len(colors) == 0 {
		t.Fatal("banner should contain grayscale color escapes")
	}
	for _, color := range colors {
		if color[1] != color[2] || color[2] != color[3] {
			t.Errorf("banner uses a non-grayscale color: %s", color[0])
		}
	}
}

func TestBanner_DefaultVersion(t *testing.T) {
	if Version != "2.1.0" {
		t.Fatalf("default version = %q, want current release 2.1.0", Version)
	}
	major, _, ok := strings.Cut(Version, ".")
	if !ok {
		t.Fatalf("version %q must be in major.minor.patch form", Version)
	}
	if major != "2" {
		t.Fatalf("default version must have major version 2; got %q", Version)
	}
}

func TestBanner_TLS(t *testing.T) {
	banner := Banner(":8080", true)
	if !strings.Contains(banner, "https://localhost:8080") {
		t.Fatalf("TLS banner should show https URL; got: %s", banner)
	}
	if strings.Contains(Banner(":8080", false), "https://") {
		t.Fatal("plain banner should not show https URL")
	}
}
