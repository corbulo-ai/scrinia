package query

// WithoutParams is a function's full name without the parameter types it may end with.
func WithoutParams(name string) string {
	if name == "" || name[len(name)-1] != ')' {
		return name
	}
	depth := 0
	for at := len(name) - 1; at >= 0; at-- {
		switch name[at] {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 {
				return WithoutParams(name[:at])
			}
		}
	}
	return name
}
