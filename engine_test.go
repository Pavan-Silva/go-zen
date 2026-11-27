package zen

import "testing"

func TestNew_PanicsOnMultipleConfigs(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("New with two Configs did not panic")
		}
	}()

	_ = New(":0", DefaultConfig(), DefaultConfig())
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
