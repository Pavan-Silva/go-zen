package scalar

import (
	"strings"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2/internal/system"
)

func TestUIHTML(t *testing.T) {
	body := UIHTML("/openapi.json", "/openapi/ui/", nil)
	if !strings.Contains(body, "createApiReference") {
		t.Fatal("expected Scalar createApiReference bootstrap in HTML")
	}
	if !strings.Contains(body, `url: "/openapi.json"`) {
		t.Fatal("expected default spec URL in HTML")
	}
	if !strings.Contains(body, `src="/openapi/ui/scalar.js"`) {
		t.Fatal("expected default asset URL in HTML")
	}
}

func TestUIHTML_UIOptions(t *testing.T) {
	body := UIHTML("/spec.json", "/assets/", map[string]any{
		"theme":      "purple",
		"hideModels": true,
	})

	for _, want := range []string{`"theme": "purple"`, `"hideModels": true`} {
		if !strings.Contains(body, want) {
			t.Errorf("HTML missing UI option %q: %s", want, body)
		}
	}
	if strings.Contains(body, "// ui-extra-options") {
		t.Error("options placeholder was not replaced")
	}
}

func TestUIHTML_SkipsUnserializableUIOption(t *testing.T) {
	body := UIHTML("/spec.json", "/assets/", map[string]any{
		"theme":       "purple",
		"unsupported": make(chan int),
	})

	if !strings.Contains(body, `"theme": "purple"`) {
		t.Fatalf("valid UI option was dropped: %s", body)
	}
	if strings.Contains(body, "unsupported") {
		t.Fatalf("unserializable UI option was emitted: %s", body)
	}
	if strings.Contains(body, "// ui-extra-options") {
		t.Error("options placeholder was not replaced")
	}
}

func TestUIHTML_UIOptionKeysAreQuoted(t *testing.T) {
	body := UIHTML("/spec.json", "/assets/", map[string]any{`bad"key`: "safe"})
	if !strings.Contains(body, `"bad\"key": "safe"`) {
		t.Fatalf("UI option key was not escaped: %s", body)
	}
}

// Literal '%' characters in the embedded UI HTML must survive substitution
// untouched (fmt.Sprintf would corrupt them).
func TestUIHTML_DoesNotRescanSubstitutedPaths(t *testing.T) {
	specPath := `/spec-%[2]s-%[3]s.json`
	assetsPath := `/assets-%[1]s/`
	body := UIHTML(specPath, assetsPath, nil)

	if !strings.Contains(body, `url: "`+specPath+`"`) {
		t.Fatalf("spec path was rescanned: %s", body)
	}
	if !strings.Contains(body, `src="`+assetsPath+`scalar.js"`) {
		t.Fatalf("assets path was rescanned: %s", body)
	}
	if !strings.Contains(body, "v"+system.Version) {
		t.Fatalf("version placeholder was not substituted: %s", body)
	}
}

func TestUIHTMLLiteralPercent(t *testing.T) {
	prevTemplate := uiTemplate
	uiTemplate = `<html><div style="width:100%">url="%[1]s" v="%[2]s"</div></html>`
	t.Cleanup(func() { uiTemplate = prevTemplate })

	html := UIHTML("/spec.json", "/assets/", nil)

	if strings.Contains(html, "%!") {
		t.Fatalf("HTML corrupted by format-verb interpretation: %s", html)
	}
	if !strings.Contains(html, `url="/spec.json"`) || !strings.Contains(html, `v="`+system.Version+`"`) {
		t.Fatalf("placeholders not substituted: %s", html)
	}
	if !strings.Contains(html, "width:100%") {
		t.Fatalf("literal %% lost: %s", html)
	}
}

func TestAssets(t *testing.T) {
	if Assets() == nil {
		t.Fatal("expected embedded UI assets")
	}
	if _, err := Assets().Open("index.html"); err != nil {
		t.Fatalf("expected index.html in assets, got %v", err)
	}
}
