package system

import (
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
	for _, value := range []string{"1", "0"} {
		t.Run("NO_COLOR="+value, func(t *testing.T) {
			t.Setenv("NO_COLOR", value)
			banner := Banner(":8080", false)
			if strings.Contains(banner, "\033[") {
				t.Fatalf("NO_COLOR banner should contain no ANSI escapes: %q", banner)
			}
			want := "\n" +
				"  ▼   ZEN  v" + Version + "\n" +
				"  ▲\n" +
				"      Server listening on\n" +
				"      ➜  http://localhost:8080\n\n"
			if banner != want {
				t.Fatalf("NO_COLOR banner = %q, want %q", banner, want)
			}
		})
	}
}

func TestBanner_BrandClayAccent(t *testing.T) {
	banner := Banner(":8080", false)
	for _, color := range []string{
		"\033[38;2;224;168;128m", // light clay mark and URL
		"\033[38;2;192;120;80m",  // brand clay mark
		"\033[38;2;230;230;230m", // bright wordmark
		"\033[38;2;140;140;140m", // muted secondary text
	} {
		if !strings.Contains(banner, color) {
			t.Errorf("banner missing color %q", color)
		}
	}
}

func TestBanner_WildcardAddress(t *testing.T) {
	for _, addr := range []string{":8080", "0.0.0.0:8080", "[::]:8080"} {
		if got := Banner(addr, false); !strings.Contains(got, "http://localhost:8080") {
			t.Errorf("Banner(%q) should normalize to http://localhost:8080; got: %q", addr, got)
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
