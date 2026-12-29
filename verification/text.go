package verification

import (
	"fmt"
	"slices"
	"strings"
)

// completeness is whether the graph knows of every row of l, and its gaps, those of one kind and reason together.
func completeness(l List) string {
	if l.Complete {
		return "complete"
	}
	var kinds []Count
	for _, g := range l.Gaps {
		name := "a gap of no kind"
		of, _ := g.(map[string]any)
		if is, err := partly[gap](of); err == nil {
			if text := strings.TrimSpace(is.Kind.or("") + " " + is.Reason.or("")); text != "" {
				name = text
			}
		}
		i := slices.IndexFunc(kinds, func(c Count) bool { return c.Name == name })
		if i < 0 {
			i, kinds = len(kinds), append(kinds, Count{Name: name})
		}
		kinds[i].Count++
	}
	if len(kinds) == 0 {
		return "not complete, no gap given"
	}
	names := make([]string, len(kinds))
	for i, k := range kinds {
		names[i] = fmt.Sprintf("%s (%s)", k.Name, grouped(k.Count))
	}
	return "not complete: " + strings.Join(names, ", ")
}

// grouped is n with its thousands set apart: 264,163.
func grouped(n int) string {
	const thousand = 1000
	if n < thousand {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%s,%03d", grouped(n/thousand), n%thousand)
}
