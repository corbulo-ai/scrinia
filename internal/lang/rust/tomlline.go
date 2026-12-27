package rust

import (
	"bufio"
	"bytes"
	"slices"
	"strings"
)

// keyLine is the 1-based line of a manifest that states the key at path want (a table header [a.b] and a dotted key
// `c.d = …` under it join into a.b.c.d): the first line whose full key path starts with want; 0 when no line does.
// The manifest has already parsed, so its lines are valid TOML; lines inside multi-line strings are skipped.
func keyLine(raw []byte, want []string) uint32 {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(nil, len(raw)+1)
	var table []string
	inString := ""
	for n := uint32(1); sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if inString != "" {
			if strings.Count(line, inString)%2 == 1 {
				inString = ""
			}
			continue
		}
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		case strings.HasPrefix(line, "[[") || strings.HasPrefix(line, "["):
			inner := strings.TrimSuffix(strings.TrimSuffix(strings.TrimLeft(line, "["), "]"), "]")
			table = splitKey(inner)
			if hasPrefix(table, want) {
				return n
			}
			continue
		}
		eq := keyEnd(line)
		if eq < 0 {
			continue
		}
		if hasPrefix(append(slices.Clone(table), splitKey(line[:eq])...), want) {
			return n
		}
		for _, q := range []string{`"""`, `'''`} {
			if strings.Count(line[eq:], q)%2 == 1 {
				inString = q
			}
		}
	}
	return 0
}

// keyEnd is the offset of the = ending a key at the start of line (outside quotes); -1 when the line is no key.
func keyEnd(line string) int {
	quote := byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '=':
			return i
		case !isIdentByte(c) && c != '-' && c != '.' && c != ' ' && c != '\t':
			return -1
		}
	}
	return -1
}

// splitKey splits a dotted key into its parts, unquoting quoted parts.
func splitKey(k string) []string {
	var out []string
	var cur strings.Builder
	quote := byte(0)
	for i := 0; i < len(k); i++ {
		c := k[i]
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
			cur.WriteByte(c)
		case c == '"' || c == '\'':
			quote = c
		case c == '.':
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	return append(out, strings.TrimSpace(cur.String()))
}

func hasPrefix(path, want []string) bool {
	return len(path) >= len(want) && slices.Equal(path[:len(want)], want)
}
