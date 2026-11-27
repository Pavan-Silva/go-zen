package zen

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQueryParams(t *testing.T) {
	r := httptest.NewRequest("GET", "/search?q=golang&page=2&tags=go&tags=zen", nil)
	c := &Ctx{Request: r}

	qp := c.QueryParams()
	if len(qp) != 3 {
		t.Fatalf("QueryParams() len = %d, want 3", len(qp))
	}
	if qp["q"][0] != "golang" {
		t.Fatalf("q = %q, want %q", qp["q"][0], "golang")
	}
	if qp["page"][0] != "2" {
		t.Fatalf("page = %q, want %q", qp["page"][0], "2")
	}
	if len(qp["tags"]) != 2 || qp["tags"][0] != "go" || qp["tags"][1] != "zen" {
		t.Fatalf("tags = %v, want [go zen]", qp["tags"])
	}
}

func TestQueryParams_Empty(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	c := &Ctx{Request: r}

	qp := c.QueryParams()
	if len(qp) != 0 {
		t.Fatalf("QueryParams() len = %d, want 0", len(qp))
	}
}

func TestDefaultQuery_Present(t *testing.T) {
	r := httptest.NewRequest("GET", "/items?page=3", nil)
	c := &Ctx{Request: r}

	if got := c.DefaultQuery("page", "1"); got != "3" {
		t.Fatalf("DefaultQuery = %q, want %q", got, "3")
	}
}

func TestDefaultQuery_Missing(t *testing.T) {
	r := httptest.NewRequest("GET", "/items", nil)
	c := &Ctx{Request: r}

	if got := c.DefaultQuery("page", "1"); got != "1" {
		t.Fatalf("DefaultQuery = %q, want %q", got, "1")
	}
}

func TestDefaultQuery_Empty(t *testing.T) {
	r := httptest.NewRequest("GET", "/items?page=", nil)
	c := &Ctx{Request: r}

	if got := c.DefaultQuery("page", "1"); got != "1" {
		t.Fatalf("DefaultQuery = %q, want %q", got, "1")
	}
}

func TestParams(t *testing.T) {
	r := httptest.NewRequest("GET", "/users/42/hello-world", nil)
	r.Pattern = "GET /users/{id}/{slug}"
	r.SetPathValue("id", "42")
	r.SetPathValue("slug", "hello-world")
	c := &Ctx{Request: r}

	m := c.Params()
	if len(m) != 2 {
		t.Fatalf("Params() len = %d, want 2", len(m))
	}
	if m["id"] != "42" {
		t.Fatalf("id = %q, want %q", m["id"], "42")
	}
	if m["slug"] != "hello-world" {
		t.Fatalf("slug = %q, want %q", m["slug"], "hello-world")
	}
}

func TestParams_Empty(t *testing.T) {
	c := &Ctx{}

	m := c.Params()
	if len(m) != 0 {
		t.Fatalf("Params() len = %d, want 0", len(m))
	}
}

func TestDefaultParam_Present(t *testing.T) {
	r := httptest.NewRequest("GET", "/users/42", nil)
	r.SetPathValue("id", "42")
	c := &Ctx{Request: r}

	if got := c.DefaultParam("id", "default"); got != "42" {
		t.Fatalf("DefaultParam = %q, want %q", got, "42")
	}
}

func TestDefaultParam_Missing(t *testing.T) {
	c := &Ctx{}

	if got := c.DefaultParam("id", "default"); got != "default" {
		t.Fatalf("DefaultParam = %q, want %q", got, "default")
	}
}

func TestDefaultParam_Empty(t *testing.T) {
	r := httptest.NewRequest("GET", "/users/", nil)
	r.SetPathValue("id", "")
	c := &Ctx{Request: r}

	if got := c.DefaultParam("id", "default"); got != "default" {
		t.Fatalf("DefaultParam = %q, want %q", got, "default")
	}
}

func TestClientIP_XForwardedFor(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Forwarded-For", "1.2.3.4, 5.6.7.8")
	r.RemoteAddr = "127.0.0.1:12345"

	c := &Ctx{Request: r}
	if got := c.ClientIP(); got != "1.2.3.4" {
		t.Fatalf("ClientIP = %q, want %q", got, "1.2.3.4")
	}
}

func TestClientIP_XRealIP(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Real-IP", "10.0.0.1")
	r.RemoteAddr = "127.0.0.1:12345"

	c := &Ctx{Request: r}
	if got := c.ClientIP(); got != "10.0.0.1" {
		t.Fatalf("ClientIP = %q, want %q", got, "10.0.0.1")
	}
}

func TestClientIP_RemoteAddr(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "192.168.1.1:54321"

	c := &Ctx{Request: r}
	if got := c.ClientIP(); got != "192.168.1.1" {
		t.Fatalf("ClientIP = %q, want %q", got, "192.168.1.1")
	}
}

func TestClientIP_RemoteAddrNoPort(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.1"

	c := &Ctx{Request: r}
	if got := c.ClientIP(); got != "10.0.0.1" {
		t.Fatalf("ClientIP = %q, want %q", got, "10.0.0.1")
	}
}

func TestQueryParam_Caching(t *testing.T) {
	r := httptest.NewRequest("GET", "/test?a=1&b=2&msg=hello%20world", nil)
	c := &Ctx{Request: r}

	if c.queryCache != nil {
		t.Fatal("queryCache should initially be nil")
	}

	a1 := c.QueryParam("a")
	if a1 != "1" {
		t.Fatalf("a = %q, want 1", a1)
	}

	// Single-key lookups scan the raw query without building the full map.
	if c.queryCache != nil {
		t.Fatal("queryCache should not be populated by single-key QueryParam lookups")
	}

	if got := c.QueryParam("msg"); got != "hello world" {
		t.Fatalf("msg = %q, want %q", got, "hello world")
	}

	// Reading all params builds and caches the map; later lookups use it.
	qp := c.QueryParams()
	if len(qp) != 3 {
		t.Fatalf("QueryParams() len = %d, want 3", len(qp))
	}
	if c.queryCache == nil {
		t.Fatal("queryCache should be populated after QueryParams")
	}

	b1 := c.QueryParam("b")
	if b1 != "2" {
		t.Fatalf("b = %q, want 2", b1)
	}
}

func BenchmarkQueryParam_Cached(b *testing.B) {
	r := httptest.NewRequest("GET", "/test?a=1&b=2&c=3&d=4", nil)
	c := &Ctx{Request: r}
	_ = c.QueryParams() // populate queryCache so lookups use the cached map

	b.ReportAllocs()
	for b.Loop() {
		_ = c.QueryParam("a")
		_ = c.QueryParam("b")
		_ = c.QueryParam("c")
		_ = c.QueryParam("d")
	}
}

func TestParams_UsesCachedNames(t *testing.T) {
	app := New(":0")
	app.GET("/users/{id}", func(c Ctx) error {
		first := c.Params()
		c.Request.Pattern = "GET /changed/{other}"
		second := c.Params()
		if first["id"] != "42" || second["id"] != "42" {
			t.Errorf("params first=%v second=%v, want id=42", first, second)
		}
		if _, ok := second["other"]; ok {
			t.Errorf("Params reparsed mutated request Pattern: %v", second)
		}
		return c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/users/42", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestQueryParams_ReturnsCopy(t *testing.T) {
	c := &Ctx{Request: httptest.NewRequest("GET", "/search?q=golang&tags=go", nil)}
	qp := c.QueryParams()
	qp["q"][0] = "mutated"
	qp["extra"] = []string{"x"}

	if got := c.QueryParam("q"); got != "golang" {
		t.Fatalf("QueryParam = %q, want golang", got)
	}
	if got := len(c.QueryParams()); got != 2 {
		t.Fatalf("QueryParams len = %d, want 2", got)
	}
}

func TestNilRequest_RequestAccessors(t *testing.T) {
	c := &Ctx{}
	if got := c.QueryParam("q"); got != "" {
		t.Fatalf("QueryParam = %q, want empty", got)
	}
	if got := c.QueryParams(); len(got) != 0 {
		t.Fatalf("QueryParams = %v, want empty", got)
	}
	if got := c.Header("X-Test"); got != "" {
		t.Fatalf("Header = %q, want empty", got)
	}
	if body, err := c.Body(); body != nil || err != nil {
		t.Fatalf("Body = %v, %v; want nil, nil", body, err)
	}
	if got := c.ContentType(); got != "" {
		t.Fatalf("ContentType = %q, want empty", got)
	}
	if got := c.ClientIP(); got != "" {
		t.Fatalf("ClientIP = %q, want empty", got)
	}
	if got := ClientIP(nil); got != "" {
		t.Fatalf("ClientIP(nil) = %q, want empty", got)
	}
	if err := c.BindJSON(&struct{}{}); err != nil {
		t.Fatalf("BindJSON = %v", err)
	}
	if err := c.BindXML(&struct{}{}); err != nil {
		t.Fatalf("BindXML = %v", err)
	}
}
