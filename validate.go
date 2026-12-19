package zen

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

// Validator validates request structs. Implement it to plug in a validation
// library. BindJSON and BindXML call it automatically; the default go-playground
// validator ignores fields without validate tags.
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
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}

	if rv.Kind() != reflect.Struct {
		return nil
	}
	if rv.CanAddr() {
		return v.inst.Struct(rv.Addr().Interface())
	}
	return v.inst.Struct(rv.Interface())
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

// validationMessage returns a short English message for a failed validation
// rule. Unknown tags fall back to a generic message naming the tag.
func validationMessage(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "is required"
	case "email":
		return "must be a valid email address"
	case "url":
		return "must be a valid URL"
	case "uuid":
		return "must be a valid UUID"
	case "min":
		return fmt.Sprintf("must be at least %s", fe.Param())
	case "max":
		return fmt.Sprintf("must be at most %s", fe.Param())
	case "gte":
		return fmt.Sprintf("must be greater than or equal to %s", fe.Param())
	case "lte":
		return fmt.Sprintf("must be less than or equal to %s", fe.Param())
	case "gt":
		return fmt.Sprintf("must be greater than %s", fe.Param())
	case "lt":
		return fmt.Sprintf("must be less than %s", fe.Param())
	case "len":
		return fmt.Sprintf("must have length %s", fe.Param())
	case "oneof":
		return fmt.Sprintf("must be one of: %s", fe.Param())
	default:
		return fmt.Sprintf("failed the '%s' validation", fe.Tag())
	}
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

// Validate runs struct validation on dest using the engine's configured
// validator. Returns nil if no validator is set or the context has no engine.
// Binding already validates using this validator.
func (c *Ctx) Validate(dest any) error {
	if c == nil || c.engine == nil {
		return nil
	}
	return c.engine.Validate(dest)
}

// SetValidator sets a custom validator for request validation on this engine.
// Pass nil to disable validation entirely. Call before serving requests.
func (e *Engine) SetValidator(v Validator) {
	e.validator = v
}

// Validate runs struct validation on dest using the engine's configured validator.
// Returns nil if no validator is set.
func (e *Engine) Validate(dest any) error {
	if e.validator == nil {
		return nil
	}

	return e.validator.Validate(dest)
}

// DefaultValidator returns the underlying go-playground/validator/v10 instance
// when using the default built-in validator, or nil if the validator is custom
// or disabled.
// Use this to register custom validation tags:
//
//	e.DefaultValidator().RegisterValidation("is-even", func(fl validator.FieldLevel) bool {
//	    return fl.Field().Int()%2 == 0
//	})
func (e *Engine) DefaultValidator() *validator.Validate {
	if dv, ok := e.validator.(*defaultValidate); ok {
		return dv.inst
	}

	return nil
}
