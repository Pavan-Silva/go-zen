package zen

import (
	"io/fs"
	"net/http"
	"strings"
)

// File serves a single file at the given path pattern via http.ServeFile.
func (e *Engine) File(pattern, filePath string) {
	e.GET(pattern, FromHTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filePath)
	})))
}

// Static serves static files from the given OS directory under the specified path prefix.
func (e *Engine) Static(prefix, root string) {
	e.staticFS(prefix, http.Dir(root))
}

// StaticFS serves static files from any fs.FS under the specified path prefix.
func (e *Engine) StaticFS(prefix string, filesystem fs.FS) {
	e.staticFS(prefix, http.FS(filesystem))
}

// staticFS maps a filesystem to the given route prefix.
func (e *Engine) staticFS(prefix string, filesystem http.FileSystem) {
	prefix = strings.TrimSuffix(prefix, "/")
	if prefix == "" {
		prefix = "/"
	}

	fsHandler := http.StripPrefix(prefix, http.FileServer(filesystem))

	handler := FromHTTPHandler(fsHandler)
	// The router routes HEAD requests to GET patterns (Go 1.27 ServeMux
	// semantics), so no separate HEAD registration is needed. Omitting them
	// also keeps more specific GET routes registered by the user unambiguous.
	// The router's trailing "{any...}" also matches the bare prefix, so index
	// files at the root are served without a separate "/" registration.
	if prefix == "/" {
		e.GET("/{any...}", handler)
	} else {
		e.GET(prefix, handler)
		e.GET(prefix+"/{any...}", handler)
	}
}
