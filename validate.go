package zen

import (
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

// Validator validates request structs. Implement it to plug in a validation
// library.
type Validator interface {
	Validate(i any) error
}

// defaultValidate is the built-in validator using go-playground/validator/v10.
type defaultValidate struct {
	inst *validator.Validate
}

// ValidatorFunc is a helper type to turn a plain function into a Validator.
type ValidatorFunc func(i any) error

// Validate implements the Validator interface for ValidatorFunc.
func (f ValidatorFunc) Validate(i any) error {
	return f(i)
}

// Validate implements the Validator interface for defaultValidate.
func (v *defaultValidate) Validate(i any) error {
	rv := reflect.ValueOf(i)
	if rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}

	if rv.Kind() != reflect.Struct {
		return nil
	}

	return v.inst.Struct(i)
}

// jsonTagName extracts the JSON field name from a struct tag. It handles
// comma-separated options (e.g. "name,omitempty" returns "name") and returns
// an empty string when the tag is empty or set to "-".
func jsonTagName(tag reflect.StructTag) string {
	name, _, _ := strings.Cut(tag.Get("json"), ",")
	if name == "" || name == "-" {
		return ""
	}
	return name
}

// newValidator creates and configures the default go-playground/validator instance.
func newValidator() *validator.Validate {
	inst := validator.New()
	inst.SetTagName("validate")

	inst.RegisterTagNameFunc(func(fld reflect.StructField) string {
		return jsonTagName(fld.Tag)
	})

	return inst
}

// --- Ctx validation ---

// validateIfEnabled runs automated struct validation when the engine has
// auto-validation enabled and a validator is configured.
func (e *Engine) validateIfEnabled(dest any) error {
	if !e.autoValidate {
		return nil
	}
	return e.Validate(dest)
}

// Validate runs struct validation on dest using the engine's configured validator.
// Returns nil if no validator is set (validation is opt-in).
func (c *Ctx) Validate(dest any) error {
	return c.engine.Validate(dest)
}
