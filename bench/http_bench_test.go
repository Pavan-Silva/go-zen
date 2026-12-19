package bench

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/labstack/echo/v5"
)

func init() {
	gin.SetMode(gin.ReleaseMode)
}

var (
	sinkString string
	sinkError  error
	okBytes    = []byte("ok")
	jsonBytes  = []byte(`{"name":"Ada","email":"ada@example.com"}`)
)

func writeOK(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, sinkError = w.Write(okBytes)
}

type benchWriter struct {
	header http.Header
	status int
	bytes  int
}

func newBenchWriter() *benchWriter {
	return &benchWriter{header: make(http.Header, 4)}
}

func (w *benchWriter) Header() http.Header { return w.header }

func (w *benchWriter) Write(p []byte) (int, error) {
	w.bytes += len(p)
	return len(p), nil
}

func (w *benchWriter) WriteString(s string) (int, error) {
	w.bytes += len(s)
	return len(s), nil
}

func (w *benchWriter) WriteHeader(code int) { w.status = code }

func (w *benchWriter) reset() {
	clear(w.header)
	w.status = 0
	w.bytes = 0
}

type resetBody struct{ reader *strings.Reader }

func newResetBody(s string) *resetBody { return &resetBody{reader: strings.NewReader(s)} }
func (b *resetBody) Read(p []byte) (int, error) {
	return b.reader.Read(p)
}
func (b *resetBody) Close() error { return nil }
func (b *resetBody) reset(s string) {
	b.reader.Reset(s)
}

type echoValidator struct{ inst *validator.Validate }

func (v echoValidator) Validate(i any) error { return v.inst.Struct(i) }

type bindPayload struct {
	Name  string `json:"name" validate:"required"`
	Email string `json:"email" validate:"required,email"`
}

const validBody = `{"name":"Ada","email":"ada@example.com"}`

var jsonPayload = bindPayload{Name: "Ada", Email: "ada@example.com"}

func runHTTP(b *testing.B, h http.Handler, req *http.Request, before func()) {
	b.Helper()
	w := newBenchWriter()

	for b.Loop() {
		w.reset()
		if before != nil {
			before()
		}
		h.ServeHTTP(w, req)
	}

	if w.status == 0 {
		b.Fatal("handler did not write a status")
	}
}

func newJSONRequest(method, target string, body string) (*http.Request, *resetBody) {
	rb := newResetBody(body)
	req := httptest.NewRequest(method, target, io.NopCloser(rb))
	if body != "" {
		req.ContentLength = int64(len(body))
		req.Header.Set("Content-Type", "application/json")
	}
	return req, rb
}

func BenchmarkDispatchStatic(b *testing.B) {
	const target = "/ping"

	b.Run("std", func(b *testing.B) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {
			writeOK(w)
		})
		runHTTP(b, mux, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("zen", func(b *testing.B) {
		app := zen.New(":0", zen.Config{DisableBanner: true})
		app.GET("/ping", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })
		runHTTP(b, app, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("gin", func(b *testing.B) {
		engine := gin.New()
		engine.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
		runHTTP(b, engine, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("echo", func(b *testing.B) {
		e := echo.New()
		e.GET("/ping", func(c *echo.Context) error { return c.String(http.StatusOK, "ok") })
		runHTTP(b, e, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})
}

func BenchmarkDispatchParam(b *testing.B) {
	const target = "/users/42"

	b.Run("std", func(b *testing.B) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /users/{id}", func(w http.ResponseWriter, r *http.Request) {
			sinkString = r.PathValue("id")
			writeOK(w)
		})
		runHTTP(b, mux, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("zen", func(b *testing.B) {
		app := zen.New(":0", zen.Config{DisableBanner: true})
		app.GET("/users/{id}", func(c *zen.Ctx) error {
			sinkString = c.Param("id")
			return c.String(http.StatusOK, "ok")
		})
		runHTTP(b, app, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("gin", func(b *testing.B) {
		engine := gin.New()
		engine.GET("/users/:id", func(c *gin.Context) {
			sinkString = c.Param("id")
			c.String(http.StatusOK, "ok")
		})
		runHTTP(b, engine, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("echo", func(b *testing.B) {
		e := echo.New()
		e.GET("/users/:id", func(c *echo.Context) error {
			id, _ := echo.PathParam[string](c, "id")
			sinkString = id
			return c.String(http.StatusOK, "ok")
		})
		runHTTP(b, e, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})
}

func zenMiddleware(c *zen.Ctx) error { return c.Next() }

func ginMiddleware(c *gin.Context) { c.Next() }

func echoMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error { return next(c) }
}

func BenchmarkMiddleware(b *testing.B) {
	const target = "/ping"

	b.Run("std", func(b *testing.B) {
		mw := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) })
		}
		var h http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeOK(w)
		})
		for range 3 {
			h = mw(h)
		}
		mux := http.NewServeMux()
		mux.Handle("GET /ping", h)
		runHTTP(b, mux, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("zen", func(b *testing.B) {
		app := zen.New(":0", zen.Config{DisableBanner: true})
		app.Use(zenMiddleware, zenMiddleware, zenMiddleware)
		app.GET("/ping", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })
		runHTTP(b, app, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("gin", func(b *testing.B) {
		engine := gin.New()
		engine.Use(ginMiddleware, ginMiddleware, ginMiddleware)
		engine.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
		runHTTP(b, engine, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("echo", func(b *testing.B) {
		e := echo.New()
		e.Use(echoMiddleware, echoMiddleware, echoMiddleware)
		e.GET("/ping", func(c *echo.Context) error { return c.String(http.StatusOK, "ok") })
		runHTTP(b, e, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})
}

type storeKey struct{}

func BenchmarkContextStore(b *testing.B) {
	const target = "/store"

	b.Run("std", func(b *testing.B) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /store", func(w http.ResponseWriter, r *http.Request) {
			r = r.WithContext(context.WithValue(r.Context(), storeKey{}, "ada"))
			sinkString, _ = r.Context().Value(storeKey{}).(string)
			writeOK(w)
		})
		runHTTP(b, mux, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("zen", func(b *testing.B) {
		app := zen.New(":0", zen.Config{DisableBanner: true})
		app.GET("/store", func(c *zen.Ctx) error {
			c.Set("user", "ada")
			v, _ := c.Get("user")
			sinkString, _ = v.(string)
			return c.String(http.StatusOK, "ok")
		})
		runHTTP(b, app, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("gin", func(b *testing.B) {
		engine := gin.New()
		engine.GET("/store", func(c *gin.Context) {
			c.Set("user", "ada")
			v, _ := c.Get("user")
			sinkString, _ = v.(string)
			c.String(http.StatusOK, "ok")
		})
		runHTTP(b, engine, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("echo", func(b *testing.B) {
		e := echo.New()
		e.GET("/store", func(c *echo.Context) error {
			c.Set("user", "ada")
			sinkString, _ = c.Get("user").(string)
			return c.String(http.StatusOK, "ok")
		})
		runHTTP(b, e, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})
}

func BenchmarkJSONResponse(b *testing.B) {
	const target = "/json"

	b.Run("std", func(b *testing.B) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /json", func(w http.ResponseWriter, r *http.Request) {
			buf, err := json.Marshal(jsonPayload)
			if err != nil {
				panic(err)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, sinkError = w.Write(buf)
		})
		runHTTP(b, mux, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("std-literal", func(b *testing.B) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /json", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, sinkError = w.Write(jsonBytes)
		})
		runHTTP(b, mux, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("zen", func(b *testing.B) {
		app := zen.New(":0", zen.Config{DisableBanner: true})
		app.GET("/json", func(c *zen.Ctx) error { return c.JSON(http.StatusOK, jsonPayload) })
		runHTTP(b, app, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("gin", func(b *testing.B) {
		engine := gin.New()
		engine.GET("/json", func(c *gin.Context) { c.JSON(http.StatusOK, jsonPayload) })
		runHTTP(b, engine, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("echo", func(b *testing.B) {
		e := echo.New()
		e.GET("/json", func(c *echo.Context) error { return c.JSON(http.StatusOK, jsonPayload) })
		runHTTP(b, e, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})
}

func BenchmarkXMLResponse(b *testing.B) {
	const target = "/xml"

	b.Run("std", func(b *testing.B) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /xml", func(w http.ResponseWriter, r *http.Request) {
			buf, err := xml.Marshal(jsonPayload)
			if err != nil {
				panic(err)
			}
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusOK)
			_, sinkError = w.Write(buf)
		})
		runHTTP(b, mux, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("zen", func(b *testing.B) {
		app := zen.New(":0", zen.Config{DisableBanner: true})
		app.GET("/xml", func(c *zen.Ctx) error { return c.XML(http.StatusOK, jsonPayload) })
		runHTTP(b, app, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("gin", func(b *testing.B) {
		engine := gin.New()
		engine.GET("/xml", func(c *gin.Context) { c.XML(http.StatusOK, jsonPayload) })
		runHTTP(b, engine, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("echo", func(b *testing.B) {
		e := echo.New()
		e.GET("/xml", func(c *echo.Context) error { return c.XML(http.StatusOK, jsonPayload) })
		runHTTP(b, e, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})
}

func BenchmarkQueryParam(b *testing.B) {
	const target = "/search?q=golang"

	b.Run("std", func(b *testing.B) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /search", func(w http.ResponseWriter, r *http.Request) {
			sinkString = r.URL.Query().Get("q")
			writeOK(w)
		})
		runHTTP(b, mux, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("zen", func(b *testing.B) {
		app := zen.New(":0", zen.Config{DisableBanner: true})
		app.GET("/search", func(c *zen.Ctx) error {
			sinkString = c.QueryParam("q")
			return c.String(http.StatusOK, "ok")
		})
		runHTTP(b, app, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("gin", func(b *testing.B) {
		engine := gin.New()
		engine.GET("/search", func(c *gin.Context) {
			sinkString = c.Query("q")
			c.String(http.StatusOK, "ok")
		})
		runHTTP(b, engine, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("echo", func(b *testing.B) {
		e := echo.New()
		e.GET("/search", func(c *echo.Context) error {
			sinkString = c.QueryParam("q")
			return c.String(http.StatusOK, "ok")
		})
		runHTTP(b, e, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})
}

func BenchmarkBindJSONNoValidation(b *testing.B) {
	old := binding.Validator
	binding.Validator = nil
	b.Cleanup(func() { binding.Validator = old })

	const target = "/bind"

	b.Run("std", func(b *testing.B) {
		req, body := newJSONRequest(http.MethodPost, target, validBody)
		mux := http.NewServeMux()
		mux.HandleFunc("POST /bind", func(w http.ResponseWriter, r *http.Request) {
			var in bindPayload
			sinkError = json.NewDecoder(r.Body).Decode(&in)
			writeOK(w)
		})
		runHTTP(b, mux, req, func() { body.reset(validBody) })
	})

	b.Run("zen", func(b *testing.B) {
		req, body := newJSONRequest(http.MethodPost, target, validBody)
		app := zen.New(":0", zen.Config{DisableBanner: true})
		app.SetValidator(nil)
		app.POST("/bind", func(c *zen.Ctx) error {
			var in bindPayload
			if err := c.BindJSON(&in); err != nil {
				return err
			}
			return c.String(http.StatusOK, "ok")
		})
		runHTTP(b, app, req, func() { body.reset(validBody) })
	})

	b.Run("gin", func(b *testing.B) {
		req, body := newJSONRequest(http.MethodPost, target, validBody)
		engine := gin.New()
		engine.POST("/bind", func(c *gin.Context) {
			var in bindPayload
			if err := c.ShouldBindJSON(&in); err != nil {
				c.AbortWithStatus(http.StatusBadRequest)
				return
			}
			c.String(http.StatusOK, "ok")
		})
		runHTTP(b, engine, req, func() { body.reset(validBody) })
	})

	b.Run("echo", func(b *testing.B) {
		req, body := newJSONRequest(http.MethodPost, target, validBody)
		e := echo.New()
		e.POST("/bind", func(c *echo.Context) error {
			var in bindPayload
			if err := c.Bind(&in); err != nil {
				return err
			}
			return c.String(http.StatusOK, "ok")
		})
		runHTTP(b, e, req, func() { body.reset(validBody) })
	})
}

func BenchmarkBindJSONValidation(b *testing.B) {
	const target = "/bind"

	b.Run("std", func(b *testing.B) {
		req, body := newJSONRequest(http.MethodPost, target, validBody)
		validate := validator.New()
		mux := http.NewServeMux()
		mux.HandleFunc("POST /bind", func(w http.ResponseWriter, r *http.Request) {
			var in bindPayload
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if err := validate.Struct(&in); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeOK(w)
		})
		runHTTP(b, mux, req, func() { body.reset(validBody) })
	})

	b.Run("zen", func(b *testing.B) {
		req, body := newJSONRequest(http.MethodPost, target, validBody)
		app := zen.New(":0", zen.Config{DisableBanner: true})
		app.POST("/bind", func(c *zen.Ctx) error {
			var in bindPayload
			if err := c.BindJSON(&in); err != nil {
				return err
			}
			return c.String(http.StatusOK, "ok")
		})
		runHTTP(b, app, req, func() { body.reset(validBody) })
	})

	b.Run("gin", func(b *testing.B) {
		req, body := newJSONRequest(http.MethodPost, target, validBody)
		engine := gin.New()
		engine.POST("/bind", func(c *gin.Context) {
			var in bindPayload
			if err := c.ShouldBindJSON(&in); err != nil {
				c.AbortWithStatus(http.StatusBadRequest)
				return
			}
			c.String(http.StatusOK, "ok")
		})
		runHTTP(b, engine, req, func() { body.reset(validBody) })
	})

	b.Run("echo", func(b *testing.B) {
		req, body := newJSONRequest(http.MethodPost, target, validBody)
		e := echo.New()
		e.Validator = echoValidator{inst: validator.New()}
		e.POST("/bind", func(c *echo.Context) error {
			var in bindPayload
			if err := c.Bind(&in); err != nil {
				return err
			}
			if err := c.Validate(&in); err != nil {
				return err
			}
			return c.String(http.StatusOK, "ok")
		})
		runHTTP(b, e, req, func() { body.reset(validBody) })
	})
}

func BenchmarkErrorResponse(b *testing.B) {
	const target = "/error"

	b.Run("std", func(b *testing.B) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /error", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", zen.ContentTypeProblem)
			w.WriteHeader(http.StatusBadRequest)
			_, sinkError = w.Write([]byte(`{"type":"about:blank","title":"Bad Request","status":400,"detail":"bad input","instance":"/error"}`))
		})
		runHTTP(b, mux, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("zen", func(b *testing.B) {
		app := zen.New(":0", zen.Config{DisableBanner: true})
		app.GET("/error", func(*zen.Ctx) error {
			return zen.NewHTTPError(http.StatusBadRequest, "bad input")
		})
		runHTTP(b, app, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("gin", func(b *testing.B) {
		engine := gin.New()
		engine.GET("/error", func(c *gin.Context) {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"message": "bad input"})
		})
		runHTTP(b, engine, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})

	b.Run("echo", func(b *testing.B) {
		e := echo.New()
		e.GET("/error", func(*echo.Context) error {
			return echo.NewHTTPError(http.StatusBadRequest, "bad input")
		})
		runHTTP(b, e, httptest.NewRequest(http.MethodGet, target, nil), nil)
	})
}
