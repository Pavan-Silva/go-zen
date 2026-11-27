package zen

import (
	"encoding/xml"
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
