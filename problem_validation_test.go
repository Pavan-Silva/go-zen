package zen

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidationProblem_Fields(t *testing.T) {
	app := New(":0")
	type payload struct {
		Name  string `json:"name" validate:"required"`
		Email string `json:"email" validate:"required,email"`
	}
	app.POST("/user", func(c *Ctx) error {
		var v payload
		return c.BindJSON(&v)
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("POST", "/user", strings.NewReader(`{"name":"","email":"invalid"}`)))

	if w.Code != 400 || w.Header().Get("Content-Type") != ContentTypeProblem {
		t.Fatalf("status=%d ct=%q body=%s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	var got ProblemDetails
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid problem JSON: %v", err)
	}
	if got.Title != "Validation Failed" || got.Detail != "Request validation failed" {
		t.Fatalf("problem=%+v", got)
	}
	if len(got.Errors) != 2 {
		t.Fatalf("errors=%+v", got.Errors)
	}
	fields := map[string]FieldError{}
	for _, fe := range got.Errors {
		fields[fe.Field] = fe
	}
	if fields["name"].Tag != "required" || fields["name"].Message != "is required" {
		t.Fatalf("name error=%+v", fields["name"])
	}
	if fields["email"].Tag != "email" || fields["email"].Message != "must be a valid email address" {
		t.Fatalf("email error=%+v", fields["email"])
	}
}

func TestValidationProblem_Nested(t *testing.T) {
	app := New(":0")
	app.POST("/nested", func(c *Ctx) error {
		var v struct {
			User struct {
				Name string `json:"name" validate:"required"`
			} `json:"user"`
		}
		return c.BindJSON(&v)
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("POST", "/nested", strings.NewReader(`{"user":{"name":""}}`)))

	var got ProblemDetails
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if len(got.Errors) != 1 || got.Errors[0].Field != "name" || got.Errors[0].Tag != "required" {
		t.Fatalf("errors=%+v", got.Errors)
	}
}

func TestValidationProblem_XML(t *testing.T) {
	app := New(":0")
	app.POST("/xml", func(c *Ctx) error {
		var v struct {
			Name string `validate:"required"`
		}
		return c.BindXML(&v)
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("POST", "/xml", strings.NewReader(`<v></v>`)))

	var got ProblemDetails
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 400 || len(got.Errors) != 1 || got.Errors[0].Tag != "required" {
		t.Fatalf("status=%d errors=%+v", w.Code, got.Errors)
	}
}

func TestValidationProblem_DecodeErrorHasNoErrors(t *testing.T) {
	app := New(":0")
	app.POST("/bad", func(c *Ctx) error {
		var v struct {
			Name string `json:"name"`
		}
		return c.BindJSON(&v)
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("POST", "/bad", strings.NewReader(`{invalid`)))

	var got ProblemDetails
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 400 || got.Detail == "" || len(got.Errors) != 0 {
		t.Fatalf("status=%d problem=%+v", w.Code, got)
	}
}

func TestValidationProblem_CustomValidatorHTTPErrorPassesThrough(t *testing.T) {
	app := New(":0")
	app.SetValidator(ValidatorFunc(func(any) error {
		return &HTTPError{
			Status: 422, Message: "custom rejection",
			Errors: []FieldError{{Field: "age", Tag: "custom", Message: "must be even"}},
		}
	}))
	app.POST("/custom", func(c *Ctx) error {
		var v struct {
			Age int `json:"age"`
		}
		return c.BindJSON(&v)
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("POST", "/custom", strings.NewReader(`{"age":3}`)))

	var got ProblemDetails
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 422 || got.Detail != "custom rejection" || len(got.Errors) != 1 || got.Errors[0].Field != "age" {
		t.Fatalf("status=%d problem=%+v", w.Code, got)
	}
}

func TestValidationProblem_FallbackTagMessage(t *testing.T) {
	app := New(":0")
	app.POST("/tag", func(c *Ctx) error {
		var v struct {
			Name string `json:"name" validate:"startswith=x"`
		}
		return c.BindJSON(&v)
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("POST", "/tag", strings.NewReader(`{"name":"nope"}`)))

	var got ProblemDetails
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if len(got.Errors) != 1 || got.Errors[0].Message != "failed the 'startswith' validation" {
		t.Fatalf("errors=%+v", got.Errors)
	}
}
