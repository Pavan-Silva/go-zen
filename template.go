package zen

import (
	"bytes"
	"errors"
	"html/template"
	"io/fs"
	"path/filepath"
)

// ErrNilTemplate is returned by Render when no parsed template is available.
var ErrNilTemplate = errors.New("zen: nil template")

// Templates holds parsed HTML templates for rendering.
type Templates struct {
	tmpl *template.Template
}

// NewTemplates wraps a preconfigured html/template. Use it when templates need
// FuncMap, custom delimiters, options, or definitions beyond LoadTemplates.
func NewTemplates(tmpl *template.Template) *Templates {
	if tmpl == nil {
		return nil
	}
	return &Templates{tmpl: tmpl}
}

// LoadTemplates parses all templates matching the glob patterns from the given
// filesystem. Use os.DirFS for the local filesystem or embed.FS for embedded
// templates.
//
// Example:
//
//	t, err := zen.LoadTemplates(os.DirFS("views"), "*.html", "partials/*.tmpl")
//	if err != nil {
//	    log.Fatal(err)
//	}
//	app.GET("/", func(c *zen.Ctx) error {
//	    return c.Render(200, t, "index.html", map[string]any{"title": "Home"})
//	})
func LoadTemplates(fsys fs.FS, patterns ...string) (*Templates, error) {
	tmpl, err := template.ParseFS(fsys, patterns...)
	if err != nil {
		return nil, err
	}
	return NewTemplates(tmpl), nil
}

// Render executes a named template into a pooled response buffer and writes the
// result only on success, so execution errors cannot produce a partial 200. It
// sets the default Content-Type to "text/html; charset=utf-8" when none is set.
//
// Example:
//
//	return c.Render(http.StatusOK, t, "index.html", map[string]any{"title": "Home"})
func (c *Ctx) Render(status int, tmpl *Templates, name string, data any) error {
	if tmpl == nil || tmpl.tmpl == nil {
		return ErrNilTemplate
	}
	buf := responseBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer putResponseBuffer(buf)

	if err := tmpl.tmpl.ExecuteTemplate(buf, filepath.Base(name), data); err != nil {
		return err
	}
	return c.writeBytes(status, contentTypeHTML, buf.Bytes())
}
