package zen

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGroup_Handle(t *testing.T) {
	app := New(":0")
	api := app.Group("/api")

	var captured string
	api.GET("/users/{id}", func(c *Ctx) error {
		captured = c.Param("id")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/api/users/42", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if captured != "42" {
		t.Fatalf("id = %q, want %q", captured, "42")
	}
}

func TestGroup_Prefix(t *testing.T) {
	app := New(":0")
	if g := app.Group("/api/v1"); g.Prefix() != "/api/v1" {
		t.Fatalf("prefix = %q, want %q", g.Prefix(), "/api/v1")
	}
	if g := app.Group("api"); g.Prefix() != "/api" {
		t.Fatalf("prefix = %q, want %q", g.Prefix(), "/api")
	}
}

func TestGroup_RootSlashPrefix(t *testing.T) {
	app := New(":0")

	// Group("/") must not panic and must inherit the parent prefix unchanged.
	same := app.Group("/")
	if same.prefix != "" {
		t.Fatalf("prefix = %q, want empty", same.prefix)
	}
	nested := app.Group("/api").Group("/")
	if nested.prefix != "/api" {
		t.Fatalf("prefix = %q, want %q", nested.prefix, "/api")
	}

	var called bool
	nested.GET("/users", func(c *Ctx) error {
		called = true
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api/users", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if !called {
		t.Fatal("handler not called for route registered via Group(\"/\")")
	}
}

func TestGroup_Middleware(t *testing.T) {
	app := New(":0")
	var mwCalled bool
	api := app.Group("/api", func(c *Ctx) error {
		mwCalled = true
		c.Next()
		return nil
	})

	var handlerCalled bool
	api.GET("/test", func(c *Ctx) error {
		handlerCalled = true
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api/test", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if !mwCalled {
		t.Fatal("group middleware not called")
	}
	if !handlerCalled {
		t.Fatal("handler not called")
	}
}

func TestGroup_GlobalMiddlewareOrder(t *testing.T) {
	app := New(":0")
	var order []string
	app.Use(func(c *Ctx) error {
		order = append(order, "app-before")
		if err := c.Next(); err != nil {
			return err
		}
		order = append(order, "app-after")
		return nil
	})
	api := app.Group("/api", func(c *Ctx) error {
		order = append(order, "group-before")
		if err := c.Next(); err != nil {
			return err
		}
		order = append(order, "group-after")
		return nil
	})
	api.GET("/test", func(c *Ctx) error {
		order = append(order, "handler")
		return c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/test", nil))

	want := []string{"app-before", "group-before", "handler", "group-after", "app-after"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order[%d] = %q, want %q", i, order[i], want[i])
		}
	}
}

func TestGroup_Middleware_ShortCircuit(t *testing.T) {
	app := New(":0")
	api := app.Group("/api", func(c *Ctx) error {
		c.Error(403, "forbidden")
		return nil
	})

	var handlerCalled bool
	api.GET("/test", func(c *Ctx) error {
		handlerCalled = true
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api/test", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 403 {
		t.Fatalf("status = %d, want 403", w.Code)
	}
	if handlerCalled {
		t.Fatal("handler should not be called")
	}
}

func TestGroup_Use(t *testing.T) {
	app := New(":0")
	api := app.Group("/api")
	api.Use(func(c *Ctx) error {
		c.Set("auth", "token")
		c.Next()
		return nil
	})

	var token string
	api.GET("/test", func(c *Ctx) error {
		if val, ok := c.Get("auth"); ok {
			token = val.(string)
		}
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api/test", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if token != "token" {
		t.Fatalf("token = %q, want %q", token, "token")
	}
}

type testInstaller struct {
	path      string
	prefix    string
	installed int
}

func (i *testInstaller) Install(g *RouterGroup) {
	i.installed++
	i.prefix = g.Prefix()
	g.GET(i.path, func(c *Ctx) error { return c.String(200, i.path) })
}

func TestGroup_Install(t *testing.T) {
	app := New(":0")
	first := &testInstaller{path: "/one"}
	second := &testInstaller{path: "/two"}
	app.Install(first, nil, second)

	if first.installed != 1 || second.installed != 1 {
		t.Fatalf("install counts = %d, %d, want 1, 1", first.installed, second.installed)
	}
	for _, path := range []string{"/one", "/two"} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Body.String() != path {
			t.Errorf("GET %s = %d %q, want 200 %q", path, w.Code, w.Body.String(), path)
		}
	}
}

func TestGroup_InstallSubgroup(t *testing.T) {
	app := New(":0")
	feature := &testInstaller{path: "/feature"}
	app.Group("/api").Install(feature)

	if feature.prefix != "/api" {
		t.Fatalf("installed on %q, want /api", feature.prefix)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/api/feature", nil))
	if w.Code != 200 {
		t.Fatalf("GET /api/feature = %d, want 200", w.Code)
	}

	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/feature", nil))
	if w.Code != 404 {
		t.Fatalf("GET /feature = %d, want 404", w.Code)
	}
}

func TestGroup(t *testing.T) {
	app := New(":0")
	api := app.Group("/api")
	admin := api.Group("/admin")

	if admin.prefix != "/api/admin" {
		t.Fatalf("prefix = %q, want %q", admin.prefix, "/api/admin")
	}

	var captured string
	admin.GET("/users", func(c *Ctx) error {
		captured = "admin"
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api/admin/users", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if captured != "admin" {
		t.Fatal("handler not called")
	}
}

func TestGroup_MiddlewareInheritance(t *testing.T) {
	app := New(":0")
	var order []string
	api := app.Group("/api", func(c *Ctx) error {
		order = append(order, "api-mw")
		c.Next()
		return nil
	})
	users := api.Group("/users", func(c *Ctx) error {
		order = append(order, "users-mw")
		c.Next()
		return nil
	})

	users.GET("/list", func(c *Ctx) error {
		order = append(order, "handler")
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api/users/list", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	want := []string{"api-mw", "users-mw", "handler"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order[%d] = %q, want %q", i, order[i], want[i])
		}
	}
}

func TestGroup_HandleArbitraryMethod(t *testing.T) {
	app := New(":0")
	api := app.Group("/api", func(c *Ctx) error {
		c.Response.Header().Set("X-Middleware", "ran")
		return c.Next()
	})
	api.Handle("TRACE", "/echo", func(c *Ctx) error { return c.String(http.StatusOK, "traced") })
	app.Handle("PROPFIND", "/webdav", func(c *Ctx) error { return c.String(http.StatusOK, "propfind") })

	for _, tc := range []struct {
		method, path, wantBody string
	}{
		{"TRACE", "/api/echo", "traced"},
		{"PROPFIND", "/webdav", "propfind"},
	} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != http.StatusOK || w.Body.String() != tc.wantBody {
			t.Errorf("%s %s = %d %q, want 200 %q", tc.method, tc.path, w.Code, w.Body.String(), tc.wantBody)
		}
	}

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("TRACE", "/api/echo", nil))
	if got := w.Header().Get("X-Middleware"); got != "ran" {
		t.Fatalf("X-Middleware = %q, want ran", got)
	}

	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/echo", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/echo = %d, want 405", w.Code)
	}
}

func BenchmarkGroup(b *testing.B) {
	app := New(":0")
	api := app.Group("/api")
	users := api.Group("/users")
	users.GET("/list", func(c *Ctx) error {
		c.String(200, "ok")
		return nil
	})

	b.ReportAllocs()

	for b.Loop() {
		req := httptest.NewRequest("GET", "/api/users/list", nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
	}
}

func TestGroup_JoinsSlashlessRoutes(t *testing.T) {
	app := New(":0")
	api := app.Group("api")
	api.GET("users", func(c *Ctx) error { return c.String(http.StatusOK, "users") })
	api.Group("v1").POST("items", func(c *Ctx) error { return c.String(http.StatusCreated, "items") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	if w.Code != http.StatusOK || w.Body.String() != "users" {
		t.Fatalf("GET /api/users = %d %q, want 200 %q", w.Code, w.Body.String(), "users")
	}

	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/items", nil))
	if w.Code != http.StatusCreated || w.Body.String() != "items" {
		t.Fatalf("POST /api/v1/items = %d %q, want 201 %q", w.Code, w.Body.String(), "items")
	}
}

func TestFromHTTPHandler_MarksCommitted(t *testing.T) {
	app := New(":0")
	app.Use(func(c *Ctx) error {
		if err := c.Next(); err != nil {
			return err
		}
		return errors.New("late middleware error")
	})
	app.GET("/raw", FromHTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("raw"))
	})))

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/raw", nil))
	if w.Code != http.StatusCreated || w.Body.String() != "raw" {
		t.Fatalf("response = %d %q, want 201 %q", w.Code, w.Body.String(), "raw")
	}
}
