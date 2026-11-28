package zen

import (
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testXMLUser struct {
	XMLName xml.Name `xml:"user"`
	Name    string   `xml:"name"`
	Email   string   `xml:"email"`
	Age     int      `xml:"age"`
}

func TestBindXML_Valid(t *testing.T) {
	app := New(":0")
	var captured testXMLUser
	app.POST("/user", func(c Ctx) error {
		if err := c.BindXML(&captured); err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.XML(200, captured)
		return nil
	})

	body := strings.NewReader(`<user><name>John</name><email>john@example.com</email><age>30</age></user>`)
	req := httptest.NewRequest("POST", "/user", body)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if captured.Name != "John" {
		t.Fatalf("name = %q, want %q", captured.Name, "John")
	}
}

func TestBindXML_Malformed(t *testing.T) {
	app := New(":0")
	var captured testXMLUser
	app.POST("/user", func(c Ctx) error {
		if err := c.BindXML(&captured); err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.String(200, "ok")
		return nil
	})

	body := strings.NewReader(`<user><name>John</name`)
	req := httptest.NewRequest("POST", "/user", body)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestBindXML_TrailingData(t *testing.T) {
	app := New(":0")
	var captured testXMLUser
	app.POST("/user", func(c Ctx) error {
		if err := c.BindXML(&captured); err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.String(200, "ok")
		return nil
	})

	body := strings.NewReader(`<user><name>John</name></user><user><name>Jane</name></user>`)
	req := httptest.NewRequest("POST", "/user", body)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	// xml.Decoder doesn't fail on trailing data - it decodes first element
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200 (decoder ignores trailing data)", w.Code)
	}
}

func TestXML_Response(t *testing.T) {
	app := New(":0")
	app.GET("/xml", func(c Ctx) error {
		c.XML(200, testXMLUser{Name: "John", Email: "john@example.com", Age: 30})
		return nil
	})

	req := httptest.NewRequest("GET", "/xml", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/xml" {
		t.Fatalf("Content-Type = %q, want %q", ct, "application/xml")
	}
	if !strings.Contains(w.Body.String(), "<user>") {
		t.Fatalf("body should contain <user> tag; got: %s", w.Body.String())
	}
}

func TestXML_EncodeError(t *testing.T) {
	app := New(":0")
	app.GET("/bad", func(c Ctx) error {
		return c.XML(200, make(chan int))
	})

	req := httptest.NewRequest("GET", "/bad", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 (encode errors propagate)", w.Code)
	}
	if strings.Contains(w.Body.String(), "<") {
		t.Fatalf("body = %q, want clean JSON error", w.Body.String())
	}
}

type headerSettingXMLSerializer struct{}

func (headerSettingXMLSerializer) Serialize(c *Ctx, _ any) error {
	c.Response.Header().Set("Content-Type", "application/vnd.test+xml")
	_, err := c.Response.Write([]byte("<ok/>"))
	return err
}

func (headerSettingXMLSerializer) Deserialize(*Ctx, any) error { return nil }

func TestCustomXMLSerializerHeaders(t *testing.T) {
	app := New(":0")
	app.XMLSerializer = headerSettingXMLSerializer{}
	app.GET("/xml", func(c Ctx) error { return c.XML(http.StatusOK, nil) })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/xml", nil))

	if got := w.Header().Get("Content-Type"); got != "application/vnd.test+xml" {
		t.Fatalf("Content-Type = %q, want %q", got, "application/vnd.test+xml")
	}
	if got := w.Body.String(); got != "<ok/>" {
		t.Fatalf("body = %q, want %q", got, "<ok/>")
	}
}

type failingHeaderXMLSerializer struct{}

func (failingHeaderXMLSerializer) Serialize(c *Ctx, _ any) error {
	c.Response.Header().Set("X-Should-Not-Leak", "1")
	return errors.New("serialize failed")
}

func (failingHeaderXMLSerializer) Deserialize(*Ctx, any) error { return nil }

func TestCustomXMLSerializerErrorDoesNotLeakHeaders(t *testing.T) {
	app := New(":0")
	app.XMLSerializer = failingHeaderXMLSerializer{}
	app.GET("/bad", func(c Ctx) error { return c.XML(http.StatusOK, nil) })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/bad", nil))

	if got := w.Header().Get("X-Should-Not-Leak"); got != "" {
		t.Fatalf("header leaked after serializer error: %q", got)
	}
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func BenchmarkBindXML(b *testing.B) {
	app := New(":0")
	var captured testXMLUser
	app.POST("/user", func(c Ctx) error {
		_ = c.BindXML(&captured)
		c.String(200, "ok")
		return nil
	})

	body := strings.NewReader(`<user><name>John</name><email>john@example.com</email><age>30</age></user>`)

	b.ReportAllocs()

	for b.Loop() {
		req := httptest.NewRequest("POST", "/user", body)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
	}
}

func BenchmarkXML(b *testing.B) {
	app := New(":0")
	app.GET("/xml", func(c Ctx) error {
		c.XML(200, testXMLUser{Name: "John", Email: "john@example.com", Age: 30})
		return nil
	})

	b.ReportAllocs()

	for b.Loop() {
		req := httptest.NewRequest("GET", "/xml", nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
	}
}
