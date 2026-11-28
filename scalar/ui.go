// Package scalar embeds the Scalar documentation UI assets used by openapi.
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
		log.Error("scalar: embedded UI assets unavailable: %v", err)
		return
	}
	uiAssets = http.FS(sub)

	data, err := uiDist.ReadFile("assets/dist/index.html")
	if err != nil {
		log.Error("scalar: embedded index.html unavailable: %v", err)
		return
	}
	uiTemplate = string(data)
}

// UIHTML renders the documentation bootstrap page for the given spec URL,
// asset URL prefix (which must end in "/"), and Scalar UI init options.
func UIHTML(specPath, assetsPath string, uiOpts map[string]any) string {
	// The embedded UI HTML may contain literal '%' characters (CSS, JS), so
	// positional format verbs must be substituted with strings.Replace instead
	// of fmt.Sprintf, which would corrupt them.
	html := strings.Replace(uiTemplate, "%[1]s", specPath, 1)
	html = strings.Replace(html, "%[2]s", system.Version, 1)
	html = strings.ReplaceAll(html, "%[3]s", assetsPath)

	// Replacing with "" when there are no options is the same operation, so
	// the extra if/else branch was redundant.
	html = strings.Replace(html, "// ui-extra-options", uiOptionsString(uiOpts), 1)

	return html
}

// Assets returns the embedded documentation UI files.
func Assets() http.FileSystem {
	return uiAssets
}

// uiOptionsString serializes a map of Scalar UI init options (forwarded to
// Scalar.createApiReference) into indented JavaScript object-literal lines.
// Keys and values are marshaled as JSON literals so that strings, booleans,
// numbers, arrays, and nested objects are all represented correctly. Returns
// an empty string when the map is empty.
func uiOptionsString(uiOpts map[string]any) string {
	if len(uiOpts) == 0 {
		return ""
	}
	var b strings.Builder
	first := true
	for _, k := range slices.Sorted(maps.Keys(uiOpts)) {
		v := uiOpts[k]
		j, err := jsonv2.Marshal(v, jsonv1.DefaultOptionsV1())
		if err != nil {
			log.Debug("scalar: skipping UI option %q: %v", k, err)
			continue
		}
		if !first {
			b.WriteString(",\n        ")
		}
		key, err := jsonv2.Marshal(k, jsonv1.DefaultOptionsV1())
		if err != nil {
			log.Debug("scalar: skipping UI option %q: %v", k, err)
			continue
		}
		b.Write(key)
		b.WriteString(": ")
		b.Write(j)
		first = false
	}
	return b.String()
}
