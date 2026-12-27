package settingedit

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Variable is one a call of jq gives its filter: a text, or with JSON a value written as such. Open says why it is not known.
type Variable struct {
	Text, Open string
	JSON       bool
}

// JQ reads a filter of jq that does nothing but set and remove members of the text it reads. variable is what a $name of it stands for.
// ok is false where the filter does something else.
func JQ(filter string, variable func(name string) (Variable, bool)) (edits []Edit, ok bool) {
	p := &jq{rest: filter, variable: variable}
	for {
		more, ok := p.step()
		if !ok {
			return nil, false
		}
		edits = append(edits, more...)
		p.blank()
		if p.rest == "" {
			return edits, true
		}
		if !p.take("|") {
			return nil, false
		}
	}
}

type jq struct {
	rest     string
	variable func(name string) (Variable, bool)
}

func (p *jq) blank() { p.rest = strings.TrimLeft(p.rest, " \t\r\n") }

func (p *jq) take(s string) bool {
	p.blank()
	rest, is := strings.CutPrefix(p.rest, s)
	if is {
		p.rest = rest
	}
	return is
}

// step is one assignment, or a del.
func (p *jq) step() ([]Edit, bool) {
	if p.take("del(") {
		var out []Edit
		for {
			key, ok := p.path()
			if !ok {
				return nil, false
			}
			out = append(out, Edit{Key: key, Removes: true})
			if p.take(")") {
				return out, true
			}
			if !p.take(",") {
				return nil, false
			}
		}
	}
	key, ok := p.path()
	if !ok {
		return nil, false
	}
	for _, by := range []string{"+=", "-=", "*=", "/=", "%=", "//="} {
		if p.take(by) {
			return []Edit{{Key: key, Open: "what " + by + " makes of it"}}, p.skip()
		}
	}
	if !p.take("|=") {
		p.blank()
		if strings.HasPrefix(p.rest, "==") || !p.take("=") {
			return nil, false
		}
	}
	before := p.rest
	value, open, ok := p.value(true)
	p.blank()
	if ok && (p.rest == "" || p.rest[0] == '|') {
		return []Edit{{Key: key, Value: value, Open: open}}, true
	}
	p.rest = before
	return []Edit{{Key: key, Open: "what the filter works out"}}, p.skip()
}

// reaches are the words of jq after which a | need not end the expression: what they name or ask goes on behind it.
var reaches = map[string]bool{"as": true, "def": true, "label": true, "if": true, "reduce": true, "foreach": true, "try": true}

// skip goes past an expression to the next | that no bracket and no quotes hold; ok is false where a comma makes it several, it is not
// closed, or a word of it reaches past the |.
func (p *jq) skip() bool {
	depth := 0
	for i := 0; i < len(p.rest); i++ {
		if word := (&jq{rest: p.rest[i:]}).name(); word != "" {
			if reaches[word] {
				return false
			}
			i += len(word) - 1
			continue
		}
		switch p.rest[i] {
		case '"':
			end := closing(p.rest[i:])
			if end < 0 {
				return false
			}
			i += end
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return false
			}
		case ',', '#':
			if depth == 0 {
				return false
			}
		case '|':
			if depth == 0 {
				if i+1 < len(p.rest) && p.rest[i+1] == '=' {
					return false
				}
				p.rest = p.rest[i:]
				return true
			}
		}
	}
	p.rest = ""
	return depth == 0
}

// closing is where the string s starts with ends, -1 where it does not.
func closing(s string) int {
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}

// text is the string the filter goes on with, one of nothing put into it.
func (p *jq) text() (string, bool) {
	p.blank()
	if p.rest == "" || p.rest[0] != '"' {
		return "", false
	}
	end := closing(p.rest)
	if end < 0 {
		return "", false
	}
	var s string
	if json.Unmarshal([]byte(p.rest[:end+1]), &s) != nil { // \( is no JSON
		return "", false
	}
	p.rest = p.rest[end+1:]
	return s, true
}

// names is the name a text begins with (jq 1.7 manual, Object Identifier-Index: letters, digits and _, no digit first).
var names = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*`)

// name is the name the filter goes on with, "" for none.
func (p *jq) name() string {
	name := names.FindString(p.rest)
	p.rest = p.rest[len(name):]
	return name
}

// path is a path of plain members and entries: .a.b["c"][0]."d".
func (p *jq) path() (string, bool) {
	p.blank()
	if p.rest == "" || p.rest[0] != '.' {
		return "", false
	}
	key := ""
	member := func(name string) {
		if key != "" {
			key += "."
		}
		key += name
	}
	for {
		switch {
		case strings.HasPrefix(p.rest, "."):
			p.rest = p.rest[1:]
			if strings.HasPrefix(p.rest, "[") && key == "" {
				continue
			}
			name := p.name()
			if name == "" {
				var ok bool
				if name, ok = p.text(); !ok {
					return "", false
				}
			}
			member(name)
		case strings.HasPrefix(p.rest, "["):
			p.rest = p.rest[1:]
			if name, ok := p.text(); ok {
				member(name)
			} else {
				digits := len(p.rest) - len(strings.TrimLeft(p.rest, "0123456789"))
				if digits == 0 {
					return "", false
				}
				key, p.rest = key+"["+p.rest[:digits]+"]", p.rest[digits:]
			}
			if !p.take("]") {
				return "", false
			}
		default:
			return key, key != ""
		}
	}
}

// value is a plain value: a text without its quotes where it is the whole one (bare), else as JSON writes it.
func (p *jq) value(bare bool) (value, open string, ok bool) {
	p.blank()
	if s, is := p.text(); is {
		if bare {
			return s, "", true
		}
		return quoted(s), "", true
	}
	switch {
	case p.take("$"):
		v, is := p.variable(p.name())
		switch {
		case !is:
			return "", "", false
		case v.Open != "":
			return "", v.Open, true
		case v.JSON:
			var text json.RawMessage
			if json.Unmarshal([]byte(v.Text), &text) != nil {
				return "", "", false
			}
			var s string
			if bare && json.Unmarshal(text, &s) == nil && strings.HasPrefix(strings.TrimSpace(v.Text), `"`) {
				return s, "", true
			}
			return v.Text, "", true
		case bare:
			return v.Text, "", true
		}
		return quoted(v.Text), "", true
	case p.take("["):
		return p.several("[", "]", func() (string, string, bool) { return p.value(false) })
	case p.take("{"):
		return p.several("{", "}", func() (string, string, bool) {
			name, is := p.text()
			if !is {
				p.blank()
				name = p.name()
			}
			if name == "" || !p.take(":") {
				return "", "", false
			}
			v, open, ok := p.value(false)
			return quoted(name) + ":" + v, open, ok
		})
	}
	end := strings.IndexAny(p.rest, " \t\r\n|,]})")
	if end < 0 {
		end = len(p.rest)
	}
	word := p.rest[:end]
	if _, err := strconv.ParseFloat(word, 64); (err != nil || !json.Valid([]byte(word))) && word != "true" && word != "false" && word != "null" {
		return "", "", false
	}
	p.rest = p.rest[end:]
	return word, "", true
}

// several are the values up to end, parted by commas, each read by one.
func (p *jq) several(start, end string, one func() (string, string, bool)) (value, open string, ok bool) {
	var all []string
	for !p.take(end) {
		if len(all) > 0 && !p.take(",") {
			return "", "", false
		}
		v, why, ok := one()
		if !ok {
			return "", "", false
		}
		if open == "" {
			open = why
		}
		all = append(all, v)
	}
	return start + strings.Join(all, ",") + end, open, true
}

// quoted is s as a string of JSON.
func quoted(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(fmt.Sprintf("a text that JSON cannot hold: %v", err)) // it holds every string
	}
	return string(b)
}
