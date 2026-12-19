package zen

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidation_Required(t *testing.T) {
	e := New(":0")

	type S struct {
		Name string `validate:"required"`
	}

	s := S{Name: ""}
	err := e.Validate(&s)
	if err == nil {
		t.Fatal("expected validation error for empty required field")
	}

	s.Name = "John"
	err = e.Validate(&s)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidation_Email(t *testing.T) {
	e := New(":0")

	type S struct {
		Email string `validate:"email"`
	}

	tests := []struct {
		email string
		valid bool
	}{
		{"user@example.com", true},
		{"test.name@domain.co", true},
		{"invalid", false},
		{"@missing.com", false},
		{"no-at-sign", false},
	}

	for _, tt := range tests {
		s := S{Email: tt.email}
		err := e.Validate(&s)
		if tt.valid && err != nil {
			t.Errorf("email %q should be valid, got error: %v", tt.email, err)
		}
		if !tt.valid && err == nil {
			t.Errorf("email %q should be invalid", tt.email)
		}
	}
}

func TestValidation_GTE(t *testing.T) {
	e := New(":0")

	type S struct {
		Age int `validate:"gte=18"`
	}

	tests := []struct {
		age   int
		valid bool
	}{
		{17, false},
		{18, true},
		{25, true},
	}

	for _, tt := range tests {
		s := S{Age: tt.age}
		err := e.Validate(&s)
		if tt.valid && err != nil {
			t.Errorf("age %d should be valid, got error: %v", tt.age, err)
		}
		if !tt.valid && err == nil {
			t.Errorf("age %d should be invalid", tt.age)
		}
	}
}

func TestValidate_NonStruct(t *testing.T) {
	e := New(":0")

	m := map[string]any{"key": "value"}
	err := e.Validate(&m)
	if err != nil {
		t.Fatalf("non-struct should not error: %v", err)
	}
}

func TestValidate_DirectStruct(t *testing.T) {
	e := New(":0")

	type S struct {
		Name string `validate:"required"`
	}

	err := e.Validate(S{Name: "test"})
	if err != nil {
		t.Fatalf("valid struct should pass: %v", err)
	}
}

func TestSetValidator_Custom(t *testing.T) {
	e := New(":0")

	called := false
	v := Validator(ValidatorFunc(func(i any) error {
		called = true
		return nil
	}))
	e.SetValidator(v)

	type S struct {
		Name string
	}
	err := e.Validate(&S{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Fatal("custom validator was not called")
	}
}

func TestSetValidator_Nil(t *testing.T) {
	e := New(":0")
	e.SetValidator(nil)

	type S struct {
		Name string `validate:"required"`
	}
	err := e.Validate(&S{Name: ""})
	if err != nil {
		t.Fatal("nil validator should not validate")
	}
}

func TestBindJSON_ValidationWithoutOptIn(t *testing.T) {
	e := New(":0")

	e.POST("/test", func(c *Ctx) error {
		var v struct {
			Name string `validate:"required"`
		}
		if err := c.BindJSON(&v); err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.String(200, "ok")
		return nil
	})

	body := strings.NewReader(`{"name":""}`)
	req := httptest.NewRequest("POST", "/test", body)
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("automatic validation: expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestBindJSON_ValidationErrorStatus(t *testing.T) {
	e := New(":0")

	e.POST("/test", func(c *Ctx) error {
		var v struct {
			Name string `json:"name" validate:"required"`
		}
		return c.BindJSON(&v)
	})

	req := httptest.NewRequest("POST", "/test", strings.NewReader(`{"name":""}`))
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
	}
}

func TestBindJSON_MaxBytesErrorStatus(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxRequestBodyBytes = 4
	e := New(":0", cfg)

	e.POST("/test", func(c *Ctx) error {
		var v map[string]string
		return c.BindJSON(&v)
	})

	req := httptest.NewRequest("POST", "/test", strings.NewReader(`{"a":"bbbb"}`))
	req.ContentLength = -1
	req.TransferEncoding = []string{"chunked"}
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413: %s", w.Code, w.Body.String())
	}
}

func TestBindXML_ValidationErrorStatus(t *testing.T) {
	e := New(":0")

	e.POST("/test", func(c *Ctx) error {
		var v struct {
			Name string `xml:"name" validate:"required"`
		}
		return c.BindXML(&v)
	})

	req := httptest.NewRequest("POST", "/test", strings.NewReader(`<v><name></name></v>`))
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
	}
}

func TestBindJSON_NoValidationTagsPasses(t *testing.T) {
	e := New(":0")

	e.POST("/test", func(c *Ctx) error {
		var v struct {
			Name string `json:"name"`
		}
		return c.BindJSON(&v)
	})

	req := httptest.NewRequest("POST", "/test", strings.NewReader(`{"name":"value"}`))
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
}

func TestBindJSON_UsesCustomValidator(t *testing.T) {
	e := New(":0")
	e.SetValidator(ValidatorFunc(func(any) error {
		return errors.New("rejected by validator")
	}))

	e.POST("/test", func(c *Ctx) error {
		var v struct {
			Name string `json:"name"`
		}
		return c.BindJSON(&v)
	})

	req := httptest.NewRequest("POST", "/test", strings.NewReader(`{"name":"value"}`))
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
	}
}

func TestBindJSON_NestedValidationTags(t *testing.T) {
	e := New(":0")
	e.POST("/test", func(c *Ctx) error {
		var v struct {
			User struct {
				Name string `json:"name" validate:"required"`
			} `json:"user"`
		}
		return c.BindJSON(&v)
	})

	req := httptest.NewRequest("POST", "/test", strings.NewReader(`{"user":{"name":""}}`))
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
	}
}

func TestValidation_NoEngine(t *testing.T) {
	var c Ctx
	if err := c.Validate(struct{}{}); err != nil {
		t.Fatalf("Validate without engine = %v, want nil", err)
	}
}

func BenchmarkValidation(b *testing.B) {
	e := New(":0")

	type S struct {
		Name  string `validate:"required"`
		Email string `validate:"email"`
		Age   int    `validate:"gte=0"`
	}

	s := S{Name: "John", Email: "john@example.com", Age: 30}

	b.ReportAllocs()
	for b.Loop() {
		_ = e.Validate(&s)
	}
}

func TestValidate_PointerToPointer(t *testing.T) {
	e := New(":0")

	type S struct {
		Name string `validate:"required"`
	}

	s := S{}
	ptr := &s
	err := e.Validate(&ptr)
	if err == nil {
		t.Fatal("expected validation error for **struct with missing required field")
	}

	s.Name = "John"
	if err := e.Validate(&ptr); err != nil {
		t.Fatalf("valid **struct failed validation: %v", err)
	}

	var nilPtr *S
	if err := e.Validate(&nilPtr); err != nil {
		t.Fatalf("nil **struct = %v, want nil", err)
	}
}
