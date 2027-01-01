package pathlang

import (
	"errors"
	"fmt"
	"strings"
)

// PathPattern is the JavaScript expression that path-to-regexp 6.3 makes of pattern s with its defaults: "/about/:path*",
// "/((?!api).*)", "/:id(\\d+)", "/a{/b}?". The whole path is matched, by letter case, and one slash may follow it.
// (https://github.com/pillarjs/path-to-regexp/tree/v6.3.0: parse and tokensToRegexp.)
func PathPattern(s string) (string, error) {
	p := &pathParser{in: s}
	if err := p.read(); err != nil {
		return "", fmt.Errorf("pathlang: path pattern %q: %w", s, err)
	}
	return "^" + p.out.String() + `[\/#\?]?$`, nil
}

type pathParser struct {
	in      string
	at      int
	out     strings.Builder
	text    string // the plain text right before, not yet written
	named   bool   // what was written last is a parameter
	numbers int
}

const delimiters = "/#?"

func quoted(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`.+*?=^!:${}()[]|/\`, r) || r == '#' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (p *pathParser) write() {
	if p.text != "" {
		p.out.WriteString(quoted(p.text))
		p.text, p.named = "", false
	}
}

// name reads ":name"; ok false where none stands.
func (p *pathParser) name() (ok bool, err error) {
	if p.at >= len(p.in) || p.in[p.at] != ':' {
		return false, nil
	}
	end := p.at + 1
	for end < len(p.in) && (p.in[end] == '_' || p.in[end] >= '0' && p.in[end] <= '9' || p.in[end] >= 'a' && p.in[end] <= 'z' || p.in[end] >= 'A' && p.in[end] <= 'Z') {
		end++
	}
	if end == p.at+1 {
		return false, errors.New("a parameter has no name")
	}
	p.at = end
	return true, nil
}

// pattern reads "(…)".
func (p *pathParser) pattern() (string, error) {
	if p.at >= len(p.in) || p.in[p.at] != '(' {
		return "", nil
	}
	if strings.HasPrefix(p.in[p.at:], "(?") {
		return "", errors.New("a pattern cannot begin with a question mark")
	}
	depth := 1
	for i := p.at + 1; i < len(p.in); i++ {
		switch p.in[i] {
		case '\\':
			i++
		case ')':
			if depth--; depth == 0 {
				s := p.in[p.at+1 : i]
				if s == "" {
					return "", errors.New("a pattern is empty")
				}
				p.at = i + 1
				return s, nil
			}
		case '(':
			depth++
			if i+1 < len(p.in) && p.in[i+1] != '?' {
				return "", errors.New("a group that is captured inside a pattern is not allowed")
			}
		}
	}
	return "", errors.New("a pattern has no end")
}

func (p *pathParser) modifier() string {
	if p.at < len(p.in) && strings.IndexByte("*+?", p.in[p.at]) >= 0 {
		p.at++
		return p.in[p.at-1 : p.at]
	}
	return ""
}

// safe is what a parameter without a pattern stands for, after prefix.
func (p *pathParser) safe(prefix string) (string, error) {
	before := prefix
	if before == "" {
		before = p.text
	}
	if p.named && before == "" {
		return "", errors.New("there must be text between two parameters")
	}
	if before == "" || strings.ContainsAny(before, delimiters) {
		return `[^\/#\?]+?`, nil
	}
	return `(?:(?!` + quoted(before) + `)[^\/#\?])+?`, nil
}

func (p *pathParser) parameter(prefix, pattern, suffix, modifier string) error {
	p.write()
	p.named = true
	before, after := quoted(prefix), quoted(suffix)
	many := modifier == "*" || modifier == "+"
	switch {
	case pattern == "":
		p.out.WriteString("(?:" + before + after + ")" + modifier)
	case before == "" && after == "" && many:
		return errors.New("a parameter that repeats needs text before or after it")
	case before == "" && after == "":
		p.out.WriteString("(" + pattern + ")" + modifier)
	case many:
		p.out.WriteString("(?:" + before + "((?:" + pattern + ")(?:" + after + before + "(?:" + pattern + "))*)" + after + ")")
		if modifier == "*" {
			p.out.WriteByte('?')
		}
	default:
		p.out.WriteString("(?:" + before + "(" + pattern + ")" + after + ")" + modifier)
	}
	return nil
}

func (p *pathParser) read() error {
	for p.at < len(p.in) {
		prefix := ""
		start := p.at
		if c := p.in[p.at]; c == '/' || c == '.' { // the prefix of a parameter that follows it
			p.at++
			prefix = string(c)
		}
		named, err := p.name()
		if err != nil {
			return err
		}
		pattern, err := p.pattern()
		if err != nil {
			return err
		}
		if named || pattern != "" {
			if pattern == "" {
				if pattern, err = p.safe(prefix); err != nil {
					return err
				}
			}
			if err := p.parameter(prefix, pattern, "", p.modifier()); err != nil {
				return err
			}
			continue
		}
		p.at = start
		switch c := p.in[p.at]; c {
		case '\\':
			if p.at+1 >= len(p.in) {
				return errors.New("a backslash is the last character")
			}
			p.text += p.in[p.at+1 : p.at+2]
			p.at += 2
		case '{':
			p.at++
			if err := p.group(); err != nil {
				return err
			}
		case '}', '*', '+', '?':
			return fmt.Errorf("%q is not read here", string(c))
		default:
			p.text += p.in[p.at : p.at+1] // a byte: what is none of the above is text, whatever its letter
			p.at++
		}
	}
	p.write()
	return nil
}

// group reads "{before:name(pattern)after}" and its modifier.
func (p *pathParser) group() error {
	plain := func() string {
		s := ""
		for p.at < len(p.in) && strings.IndexByte(`:({}*+?`, p.in[p.at]) < 0 {
			if p.in[p.at] == '\\' && p.at+1 < len(p.in) {
				p.at++
			}
			s += p.in[p.at : p.at+1]
			p.at++
		}
		return s
	}
	before := plain()
	named, err := p.name()
	if err != nil {
		return err
	}
	pattern, err := p.pattern()
	if err != nil {
		return err
	}
	if named && pattern == "" {
		if pattern, err = p.safe(before); err != nil {
			return err
		}
	}
	after := plain()
	if p.at >= len(p.in) || p.in[p.at] != '}' {
		return errors.New("a group in braces has no end")
	}
	p.at++
	return p.parameter(before, pattern, after, p.modifier())
}

// segment are the texts that one part of a request's path can be: what may stand in an address unescaped, and a percent sign. A part
// "." or ".." is gone before a server sees the path.
var segment = and(cat(class(ordered([]rune{'0', '9', 'A', 'Z', 'a', 'z', '-', '-', '.', '.', '_', '_', '~', '~', '!', '!', '$', '$', '&', '&', '\'', '\'', '(', '(', ')', ')',
	'*', '*', '+', '+', ',', ',', ';', ';', '=', '=', ':', ':', '@', '@', '%', '%'})), star(class(ordered([]rune{'0', '9', 'A', 'Z', 'a', 'z', '-', '-', '.', '.', '_', '_', '~', '~', '!', '!',
	'$', '$', '&', '&', '\'', '\'', '(', '(', ')', ')', '*', '*', '+', '+', ',', ',', ';', ';', '=', '=', ':', ':', '@', '@', '%', '%'})))),
	not(literal(".")), not(literal("..")))

func literal(s string) *Lang {
	out := empty
	for _, r := range reversed(s) {
		out = cat(class([]rune{r, r}), out)
	}
	return out
}

func reversed(s string) []rune {
	r := []rune(s)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return r
}

// Route are the paths of a route as the routes of files are written: "/users/:id", "/docs/*rest" (one part or more), "/docs/*rest?"
// (none too). ok false: a part of it is not known.
func Route(path string) (l *Lang, ok bool) {
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "<") {
		return nil, false
	}
	if path == "/" {
		return literal("/"), true
	}
	slash := literal("/")
	out := empty
	for _, part := range strings.Split(path[1:], "/") {
		switch {
		case strings.HasPrefix(part, ":"):
			out = cat(out, cat(slash, segment))
		case strings.HasPrefix(part, "*") && strings.HasSuffix(part, "?"):
			out = cat(out, star(cat(slash, segment)))
		case strings.HasPrefix(part, "*"):
			out = cat(out, cat(cat(slash, segment), star(cat(slash, segment))))
		default:
			out = cat(out, literal("/"+part))
		}
	}
	if out.null { // of the root alone
		out = or(and(out, not(empty)), slash)
	}
	return out, true
}

// Union are the paths of any of ls.
func Union(ls ...*Lang) *Lang { return or(ls...) }

// Everything are all paths.
func Everything() *Lang { return all }

// Wildcards are the paths under a pattern of stars: "/**" every one, "/a/**" those below /a and /a itself, "/a/*" one part more, "/a/:id"
// too. ok false: it has a form that is not read.
func Wildcards(pattern string) (l *Lang, ok bool) {
	if !strings.HasPrefix(pattern, "/") || strings.ContainsAny(pattern, "(){}?+") {
		return nil, false
	}
	parts := strings.Split(strings.TrimSuffix(pattern[1:], "/"), "/")
	out := empty
	for i, part := range parts {
		switch {
		case part == "**" || strings.HasPrefix(part, "**:"):
			if i != len(parts)-1 {
				return nil, false
			}
			return cat(out, star(class([]rune{0, maxRune}))), true
		case part == "*" || strings.HasPrefix(part, ":"):
			out = cat(out, cat(literal("/"), segment))
		case strings.Contains(part, "*"):
			return nil, false
		default:
			out = cat(out, literal("/"+part))
		}
	}
	return out, true
}
