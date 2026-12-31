package value

// SetOf returns a fresh string set containing each value in values.
func SetOf(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, entry := range values {
		set[entry] = true
	}
	return set
}

// StringValues returns an ordered, non-nil slice of JSON-compatible string values.
func StringValues(items []string) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}
