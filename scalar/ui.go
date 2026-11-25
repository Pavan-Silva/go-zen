// Package scalar embeds the Scalar documentation UI assets and renders the
// HTML bootstrap for the openapi package. The embed stays here so the UI files
// live next to the //go:embed directive; openapi.Enable wires everything
// together.
package scalar

import (
	"embed"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"io/fs"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/Pavan-Silva/go-zen/v2/internal/log"
	"github.com/Pavan-Silva/go-zen/v2/internal/system"
)

//go:embed assets/dist/*
var uiDist embed.FS

var (
	uiAssets   http.FileSystem
	uiTemplate string
)

func init() {
	sub, err := fs.Sub(uiDist, "assets/dist")
	if err != nil {
		// Embedded at compile time; unreachable unless the build is broken.
		log.Debug("scalar: embedded UI assets unavailable: %v", err)
		return
	}
	uiAssets = http.FS(sub)

	data, err := uiDist.ReadFile("assets/dist/index.html")
	if err != nil {
		log.Debug("scalar: embedded index.html unavailable: %v", err)
		return
	}
	uiTemplate = string(data)
}

// UIHTML renders the documentation bootstrap page for the given spec URL,
// asset URL prefix (which must end in "/"), and UI init options.
func UIHTML(specPath, assetsPath string, opts map[string]any) string {
	// The embedded UI HTML may contain literal '%' characters (CSS, JS), so
	// positional format verbs must be substituted with strings.Replace instead
	// of fmt.Sprintf, which would corrupt them.
	html := strings.Replace(uiTemplate, "%[1]s", specPath, 1)
	html = strings.Replace(html, "%[2]s", system.Version, 1)
	html = strings.ReplaceAll(html, "%[3]s", assetsPath)

	if extraOpts := swaggerUIOptionsString(opts); extraOpts != "" {
		html = strings.Replace(html, "// ui-extra-options", extraOpts, 1)
	} else {
		html = strings.Replace(html, "// ui-extra-options", "", 1)
	}

	return html
}

// Assets returns the embedded documentation UI files.
func Assets() http.FileSystem {
	return uiAssets
}

// swaggerUIOptionsString serializes a map of UI init options (forwarded to
// Scalar.createApiReference) into indented JavaScript object-literal lines.
// Each value is marshaled as a JSON literal so that strings, booleans,
// numbers, arrays, and nested objects are all represented correctly. Returns
// an empty string when the map is empty.
func swaggerUIOptionsString(opts map[string]any) string {
	if len(opts) == 0 {
		return ""
	}
	var b strings.Builder
	first := true
	for _, k := range slices.Sorted(maps.Keys(opts)) {
		v := opts[k]
		j, err := jsonv2.Marshal(v, jsonv1.DefaultOptionsV1())
		if err != nil {
			log.Debug("scalar: skipping UI option %q: %v", k, err)
			continue
		}
		if !first {
			b.WriteString(",\n        ")
		}
		b.WriteString(k)
		b.WriteString(": ")
		b.Write(j)
		first = false
	}
	return b.String()
}
