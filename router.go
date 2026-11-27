package zen

import "strings"

// pathParamNames extracts wildcard names from a ServeMux pattern
// (for example, "GET /users/{id}"). Escaped braces such as "\{" and "\}"
// are literal characters, not wildcards.
func pathParamNames(pattern string) []string {
	if _, after, found := strings.Cut(pattern, " "); found {
		pattern = after
	}

	var names []string
	for i := 0; i < len(pattern); {
		switch pattern[i] {
		case '\\':
			// Skip the escaped byte so \{ and \} are not treated as wildcards;
			// a doubled backslash is itself an escaped literal backslash.
			if i+1 < len(pattern) {
				i += 2
			} else {
				i++
			}
		case '{':
			end := i + 1
			for end < len(pattern) {
				if pattern[end] == '\\' {
					if end+1 < len(pattern) {
						end += 2
					} else {
						end++
					}
					continue
				}
				if pattern[end] == '}' {
					break
				}
				end++
			}
			if end >= len(pattern) {
				return names
			}

			name, _ := strings.CutSuffix(pattern[i+1:end], "...")
			if name != "" && name != "$" {
				names = append(names, name)
			}
			i = end + 1
		default:
			i++
		}
	}
	return names
}
