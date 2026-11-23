package zen

import (
	"reflect"
	"strings"
)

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
