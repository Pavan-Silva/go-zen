package zen

import "strings"

// pathParamNames extracts wildcard names from a ServeMux pattern
// (for example, "GET /users/{id}").
func pathParamNames(pattern string) []string {
	if _, after, found := strings.Cut(pattern, " "); found {
		pattern = after
	}
	var names []string
	for {
		start := strings.IndexByte(pattern, '{')
		if start < 0 {
			return names
		}
		end := strings.IndexByte(pattern[start:], '}')
		if end < 0 {
			return names
		}
		name := pattern[start+1 : start+end]
		pattern = pattern[start+end+1:]
		name, _ = strings.CutSuffix(name, "...")
		if name != "" && name != "$" {
			names = append(names, name)
		}
	}
}
