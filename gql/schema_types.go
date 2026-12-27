package gql

import (
	"fmt"
	"regexp"
	"strings"
)

var definition = regexp.MustCompile(`^(?:type|enum|input|interface|union|scalar) (\w+)`)

// SchemaTypes is the part of SchemaText that declares the named types, each with its description, in the order asked
// for. A reader whose tools cut long output can take the schema type by type, from Query on. Names are matched
// without regard to case; one that is not in the schema is an error.
func SchemaTypes(names ...string) (string, error) {
	lines := strings.Split(schemaText, "\n")
	declared := map[string]string{}
	name, start := "", 0
	for i, line := range lines {
		m := definition.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		at := descriptionStart(lines, i)
		if name != "" {
			declared[strings.ToLower(name)] = strings.TrimSpace(strings.Join(lines[start:at], "\n"))
		}
		name, start = m[1], at
	}
	declared[strings.ToLower(name)] = strings.TrimSpace(strings.Join(lines[start:], "\n"))
	var out strings.Builder
	for _, n := range names {
		text, ok := declared[strings.ToLower(n)]
		if !ok {
			return "", fmt.Errorf("the schema has no type %q: Query has the questions, and names the types of their answers", n)
		}
		out.WriteString(text + "\n\n")
	}
	return out.String(), nil
}

// descriptionStart is the first line of the description above the definition at line i, or i where it has none.
func descriptionStart(lines []string, i int) int {
	if i == 0 || !strings.HasPrefix(lines[i-1], `"`) {
		return i
	}
	if lines[i-1] != `"""` {
		return i - 1
	}
	for at := i - 2; at >= 0; at-- {
		if strings.HasPrefix(lines[at], `"""`) {
			return at
		}
	}
	return i
}
