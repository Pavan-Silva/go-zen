package bench

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/labstack/echo/v5"
)

const (
	realWorldPath = "/api/v1/users/42?expand=true"
	tenantHeader  = "X-Tenant"
	apiKeyHeader  = "X-Api-Key"
)

type tenantKey struct{}

type apiResponse struct {
	ID     string `json:"id"`
	Tenant string `json:"tenant"`
	Expand bool   `json:"expand"`
	Name   string `json:"name"`
	Email  string `json:"email"`
}

type handlerCase struct {
	name       string
	newHandler func() http.Handler
}

var realWorldHandlers = []handlerCase{
	{"std", stdRealWorldHandler},
	{"zen", zenRealWorldHandler},
	{"gin", ginRealWorldHandler},
	{"echo", echoRealWorldHandler},
}

func stdTenantMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(context.WithValue(r.Context(), tenantKey{}, r.Header.Get(tenantHeader)))
		next.ServeHTTP(w, r)
	})
}

func stdRequestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", "req-1")
		next.ServeHTTP(w, r)
	})
}

func stdAPIKeyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(apiKeyHeader) == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func stdRealWorldHandler() http.Handler {
	validate := validator.New()

	var handler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in bindPayload
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := validate.Struct(&in); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		tenant, _ := r.Context().Value(tenantKey{}).(string)
		writeAPIResponse(w, apiResponse{
			ID:     r.PathValue("id"),
			Tenant: tenant,
			Expand: r.URL.Query().Get("expand") == "true",
			Name:   in.Name,
			Email:  in.Email,
		})
	})

	handler = stdAPIKeyMiddleware(handler)
	handler = stdRequestIDMiddleware(handler)
	handler = stdTenantMiddleware(handler)

	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/users/{id}", handler)
	return mux
}

func zenTenantMiddleware(c *zen.Ctx) error {
	c.Set("tenant", c.Request.Header.Get(tenantHeader))
	return c.Next()
}

func zenRequestIDMiddleware(c *zen.Ctx) error {
	c.Response.Header().Set("X-Request-Id", "req-1")
	return c.Next()
}

func zenAPIKeyMiddleware(c *zen.Ctx) error {
	if c.Request.Header.Get(apiKeyHeader) == "" {
		return c.String(http.StatusUnauthorized, "unauthorized")
	}
	return c.Next()
}

func zenRealWorldHandler() http.Handler {
	app := zen.New(":0", zen.Config{DisableBanner: true})
	group := app.Group("/api/v1", zenTenantMiddleware, zenRequestIDMiddleware, zenAPIKeyMiddleware)
	group.POST("/users/{id}", func(c *zen.Ctx) error {
		var in bindPayload
		if err := c.BindJSON(&in); err != nil {
			return c.String(http.StatusBadRequest, "bad request")
		}
		tenant, _ := c.Get("tenant")
		tenantString, _ := tenant.(string)
		return c.JSON(http.StatusOK, apiResponse{
			ID:     c.Param("id"),
			Tenant: tenantString,
			Expand: c.QueryParam("expand") == "true",
			Name:   in.Name,
			Email:  in.Email,
		})
	})
	return app
}

func ginTenantMiddleware(c *gin.Context) {
	c.Set("tenant", c.GetHeader(tenantHeader))
	c.Next()
}

func ginRequestIDMiddleware(c *gin.Context) {
	c.Header("X-Request-Id", "req-1")
	c.Next()
}

func ginAPIKeyMiddleware(c *gin.Context) {
	if c.GetHeader(apiKeyHeader) == "" {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

func ginRealWorldHandler() http.Handler {
	engine := gin.New()
	group := engine.Group("/api/v1", ginTenantMiddleware, ginRequestIDMiddleware, ginAPIKeyMiddleware)
	group.POST("/users/:id", func(c *gin.Context) {
		var in bindPayload
		if err := c.ShouldBindJSON(&in); err != nil {
			c.String(http.StatusBadRequest, "bad request")
			return
		}
		tenant, _ := c.Get("tenant")
		tenantString, _ := tenant.(string)
		c.JSON(http.StatusOK, apiResponse{
			ID:     c.Param("id"),
			Tenant: tenantString,
			Expand: c.Query("expand") == "true",
			Name:   in.Name,
			Email:  in.Email,
		})
	})
	return engine
}

func echoTenantMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		c.Set("tenant", c.Request().Header.Get(tenantHeader))
		return next(c)
	}
}

func echoRequestIDMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		c.Response().Header().Set("X-Request-Id", "req-1")
		return next(c)
	}
}

func echoAPIKeyMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if c.Request().Header.Get(apiKeyHeader) == "" {
			return c.String(http.StatusUnauthorized, "unauthorized")
		}
		return next(c)
	}
}

func echoRealWorldHandler() http.Handler {
	e := echo.New()
	e.Validator = echoValidator{inst: validator.New()}
	group := e.Group("/api/v1", echoTenantMiddleware, echoRequestIDMiddleware, echoAPIKeyMiddleware)
	group.POST("/users/:id", func(c *echo.Context) error {
		var in bindPayload
		if err := c.Bind(&in); err != nil {
			return c.String(http.StatusBadRequest, "bad request")
		}
		if err := c.Validate(&in); err != nil {
			return c.String(http.StatusBadRequest, "bad request")
		}
		tenant, _ := c.Get("tenant").(string)
		id, _ := echo.PathParam[string](c, "id")
		return c.JSON(http.StatusOK, apiResponse{
			ID:     id,
			Tenant: tenant,
			Expand: c.QueryParam("expand") == "true",
			Name:   in.Name,
			Email:  in.Email,
		})
	})
	return e
}

func writeAPIResponse(w http.ResponseWriter, res apiResponse) {
	buf, err := json.Marshal(res)
	if err != nil {
		panic(err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf)
}

func TestRealWorldAPIHandlers(t *testing.T) {
	want := apiResponse{
		ID:     "42",
		Tenant: "acme",
		Expand: true,
		Name:   "Ada",
		Email:  "ada@example.com",
	}

	for _, tc := range realWorldHandlers {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, realWorldPath, strings.NewReader(validBody))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set(tenantHeader, "acme")
			req.Header.Set(apiKeyHeader, "secret")

			w := httptest.NewRecorder()
			tc.newHandler().ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
			}
			if got := w.Header().Get("X-Request-Id"); got != "req-1" {
				t.Fatalf("X-Request-Id = %q, want req-1", got)
			}

			var got apiResponse
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode response: %v; body: %s", err, w.Body.String())
			}
			if got != want {
				t.Fatalf("response = %+v, want %+v", got, want)
			}
		})
	}
}

func TestRealWorldAPIHandlers_RejectMissingKey(t *testing.T) {
	for _, tc := range realWorldHandlers {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, realWorldPath, strings.NewReader(validBody))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set(tenantHeader, "acme")

			w := httptest.NewRecorder()
			tc.newHandler().ServeHTTP(w, req)

			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401; body: %s", w.Code, w.Body.String())
			}
		})
	}
}
