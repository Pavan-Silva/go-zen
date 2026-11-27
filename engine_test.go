package zen

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNew_PanicsOnMultipleConfigs(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("New with two Configs did not panic")
		}
	}()

	_ = New(":0", DefaultConfig(), DefaultConfig())
}

func TestEngine_ServeHTTP_NilRequest(t *testing.T) {
	e := New(":0", Config{DisableBanner: true})
	w := httptest.NewRecorder()

	e.ServeHTTP(w, nil)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	if !strings.Contains(w.Body.String(), "nil request") {
		t.Fatalf("body = %q, want nil request error", w.Body.String())
	}
}

func TestEngine_DefaultValidator(t *testing.T) {
	e := New(":0")
	v := e.DefaultValidator()
	if v == nil {
		t.Fatal("DefaultValidator() = nil for the built-in validator")
	}
	if again := e.DefaultValidator(); again != v {
		t.Fatal("DefaultValidator() returned a different instance on a second call")
	}

	e.SetValidator(ValidatorFunc(func(any) error { return nil }))
	if got := e.DefaultValidator(); got != nil {
		t.Fatalf("DefaultValidator() = %v, want nil with a custom validator", got)
	}

	e.SetValidator(nil)
	if got := e.DefaultValidator(); got != nil {
		t.Fatalf("DefaultValidator() = %v, want nil with validation disabled", got)
	}
}
