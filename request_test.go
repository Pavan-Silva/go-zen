package zen

import (
	"bytes"
	"net/http/httptest"
	"net/url"
	"testing"
)

// FuzzQueryParamMatchesURLQuery guards the hand-rolled query lookup against
// net/url's parsing rules (encoded keys, '+', ';', duplicate keys, bad escapes).
func FuzzQueryParamMatchesURLQuery(f *testing.F) {
	for _, seed := range []struct {
		query string
		key   string
	}{
		{"a=1&a=2", "a"},
		{"msg=hello+world", "msg"},
		{"my%20key=value", "my key"},
		{"a=bad;b=1&a=good", "a"},
		{"a=%zz&a=good", "a"},
		{"=value", ""},
		{"a", "a"},
	} {
		f.Add(seed.query, seed.key)
	}

	f.Fuzz(func(t *testing.T, query, key string) {
		u := &url.URL{RawQuery: query}
		want := u.Query().Get(key)
		got := rawQueryParam(query, key)
		if got != want {
			t.Fatalf("rawQueryParam(%q, %q) = %q, want %q", query, key, got, want)
		}
	})
}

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

func TestQueryParam_MatchesURLQuery(t *testing.T) {
	tests := []struct {
		name  string
		query string
		key   string
	}{
		{"first match", "a=1&a=2", "a"},
		{"plus", "msg=hello+world", "msg"},
		{"escaped value", "msg=hello%20world", "msg"},
		{"escaped key", "my%20key=value", "my key"},
		{"empty value", "a=", "a"},
		{"semicolon skipped", "a=bad;b=1&a=good", "a"},
		{"invalid escape skipped", "a=%zz&a=good", "a"},
		{"missing", "a=1", "b"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/search?"+tt.query, nil)
			c := &Ctx{Request: r}
			want := r.URL.Query().Get(tt.key)
			if got := c.QueryParam(tt.key); got != want {
				t.Fatalf("QueryParam(%q) = %q, want %q", tt.key, got, want)
			}
		})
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

func TestClientIP_IgnoresXForwardedForByDefault(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Forwarded-For", "1.2.3.4, 5.6.7.8")
	r.RemoteAddr = "127.0.0.1:12345"

	c := &Ctx{Request: r}
	if got := c.ClientIP(); got != "127.0.0.1" {
		t.Fatalf("ClientIP = %q, want %q", got, "127.0.0.1")
	}
}

func TestClientIP_IgnoresXRealIPByDefault(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Real-IP", "10.0.0.1")
	r.RemoteAddr = "127.0.0.1:12345"

	c := &Ctx{Request: r}
	if got := c.ClientIP(); got != "127.0.0.1" {
		t.Fatalf("ClientIP = %q, want %q", got, "127.0.0.1")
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

func TestQueryParams_ReturnsFreshMap(t *testing.T) {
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

func TestIsAjax(t *testing.T) {
	app := New(":0")
	var isAjax bool
	app.GET("/check", func(c *Ctx) error {
		isAjax = c.IsAjax()
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/check", nil)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if !isAjax {
		t.Fatal("expected IsAjax to be true")
	}
}

func TestIsAjax_False(t *testing.T) {
	app := New(":0")
	var isAjax bool
	app.GET("/check", func(c *Ctx) error {
		isAjax = c.IsAjax()
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/check", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if isAjax {
		t.Fatal("expected IsAjax to be false")
	}
}

func TestContentType(t *testing.T) {
	app := New(":0")
	var ct string
	app.POST("/check", func(c *Ctx) error {
		ct = c.ContentType()
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("POST", "/check", nil)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if ct != "application/json" {
		t.Fatalf("ContentType = %q, want %q", ct, "application/json")
	}
}

func TestContentType_Empty(t *testing.T) {
	app := New(":0")
	var ct string
	app.GET("/check", func(c *Ctx) error {
		ct = c.ContentType()
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/check", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if ct != "" {
		t.Fatalf("ContentType = %q, want empty", ct)
	}
}

func TestContext_Body(t *testing.T) {
	app := New(":0")
	app.POST("/body", func(c *Ctx) error {
		data, err := c.Body()
		if err != nil {
			c.Error(500, err.Error())
			return nil
		}
		c.String(200, string(data))
		return nil
	})

	req := httptest.NewRequest("POST", "/body", bytes.NewReader([]byte("raw body")))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.String() != "raw body" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "raw body")
	}
}

func TestQueryParam(t *testing.T) {
	app := New(":0")
	var captured string
	app.GET("/search", func(c *Ctx) error {
		captured = c.QueryParam("q")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/search?q=golang&limit=10", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if captured != "golang" {
		t.Fatalf("q = %q, want %q", captured, "golang")
	}
}

func TestQueryParam_Missing(t *testing.T) {
	app := New(":0")
	var captured string
	app.GET("/search", func(c *Ctx) error {
		captured = c.QueryParam("missing")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/search", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if captured != "" {
		t.Fatalf("missing = %q, want empty", captured)
	}
}

func TestQueryParam_FirstValue(t *testing.T) {
	app := New(":0")
	var captured string
	app.GET("/multi", func(c *Ctx) error {
		captured = c.QueryParam("item")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/multi?item=first&item=second", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if captured != "first" {
		t.Fatalf("item = %q, want %q", captured, "first")
	}
}

func TestParam(t *testing.T) {
	app := New(":0")
	var captured string
	app.GET("/users/{id}", func(c *Ctx) error {
		captured = c.Param("id")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/users/42", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if captured != "42" {
		t.Fatalf("id = %q, want %q", captured, "42")
	}
}

func TestParam_Missing(t *testing.T) {
	app := New(":0")
	var captured string
	app.GET("/test", func(c *Ctx) error {
		captured = c.Param("id")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if captured != "" {
		t.Fatalf("id = %q, want empty", captured)
	}
}

func TestContext_BodyRestoresRequest(t *testing.T) {
	app := New(":0")
	var first, second []byte
	var decoded struct {
		Name string `json:"name"`
	}
	var bindErr error
	app.POST("/body", func(c *Ctx) error {
		var err error
		if first, err = c.Body(); err != nil {
			return err
		}
		if second, err = c.Body(); err != nil {
			return err
		}
		if bindErr = c.BindJSON(&decoded); bindErr != nil {
			return bindErr
		}
		return c.String(200, "ok")
	})

	req := httptest.NewRequest("POST", "/body", bytes.NewReader([]byte(`{"name":"zen"}`)))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, body = %q, want 200", w.Code, w.Body.String())
	}
	if got, want := string(first), `{"name":"zen"}`; got != want {
		t.Fatalf("first Body() = %q, want %q", got, want)
	}
	if string(second) != string(first) {
		t.Fatalf("second Body() = %q, want %q", second, first)
	}
	if bindErr != nil || decoded.Name != "zen" {
		t.Fatalf("BindJSON after Body = %q, err = %v; want zen, nil", decoded.Name, bindErr)
	}
}
