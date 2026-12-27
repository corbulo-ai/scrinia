package translate

import "strings"

// DocText is the text of doc comments as written (model.AttributeDoc), the comments in source order: each comment's
// markers removed — a block's /** or /* and */, a line's ///, //! or //, and the * a block's continuation lines
// start with — its lines trimmed, and blank lines at either end dropped. "" when no text remains.
func DocText(comments ...string) string {
	var lines []string
	for _, c := range comments {
		c = strings.TrimSpace(c)
		block := strings.HasPrefix(c, "/*")
		if block {
			c = strings.TrimSuffix(strings.TrimLeft(strings.TrimPrefix(c, "/*"), "*!"), "*/")
		}
		for _, l := range strings.Split(c, "\n") {
			l = strings.TrimSpace(l)
			switch {
			case block:
				l = strings.TrimSpace(strings.TrimPrefix(l, "*"))
			case strings.HasPrefix(l, "///"), strings.HasPrefix(l, "//!"):
				l = strings.TrimSpace(l[3:])
			case strings.HasPrefix(l, "//"):
				l = strings.TrimSpace(l[2:])
			}
			lines = append(lines, l)
		}
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}
