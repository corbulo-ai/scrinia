package shellrun

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// numbers reads an expression of whole numbers as $((…)) and ((…)) have it: + - * / %, comparisons, ! && || and brackets. Another
// operator, a variable whose value is not a number, and a result past 64 bits are not read.
type numbers struct {
	text string
	i    int
	get  func(name string) (string, bool)
	bad  bool
	zero bool // it divides by nothing
	skip int  // in what && and || do not look at
	deep int
}

func (n *numbers) whole() (int64, bool) {
	v := n.level(0)
	n.blanks()
	return v, !n.bad && n.i == len(n.text)
}

// levels are the operators from the loosest to the tightest; of one level the longer first.
var levels = [][]string{{"||"}, {"&&"}, {"==", "!="}, {"<=", ">=", "<", ">"}, {"+", "-"}, {"*", "/", "%"}}

func (n *numbers) blanks() {
	for n.i < len(n.text) && blank(rune(n.text[n.i])) {
		n.i++
	}
}

func (n *numbers) operator(level int) string {
	n.blanks()
	for _, op := range levels[level] {
		if strings.HasPrefix(n.text[n.i:], op) {
			if next := n.i + len(op); len(op) == 1 && next < len(n.text) && strings.IndexByte("=<>*+-", n.text[next]) >= 0 && (op != "+" && op != "-" || n.text[next] == op[0] || n.text[next] == '=') {
				n.bad = true // x=, <<, **, ++: none of these
			}
			n.i += len(op)
			return op
		}
	}
	return ""
}

func (n *numbers) level(level int) int64 {
	if level == len(levels) {
		return n.one()
	}
	a := n.level(level + 1)
	for !n.bad {
		op := n.operator(level)
		if op == "" {
			break
		}
		skip := op == "&&" && a == 0 || op == "||" && a != 0
		if skip {
			n.skip++
		}
		b := n.level(level + 1)
		if skip {
			n.skip--
		}
		a = n.apply(op, a, b)
	}
	return a
}

func (n *numbers) apply(op string, a, b int64) int64 {
	is := func(b bool) int64 {
		if b {
			return 1
		}
		return 0
	}
	if (op == "+" || op == "-" || op == "*") && (max(a, -a) > math.MaxInt32 || max(b, -b) > math.MaxInt32) || a == math.MinInt64 || b == math.MinInt64 {
		n.bad = true
		return 0
	}
	switch op {
	case "||":
		return is(a != 0 || b != 0)
	case "&&":
		return is(a != 0 && b != 0)
	case "==":
		return is(a == b)
	case "!=":
		return is(a != b)
	case "<=":
		return is(a <= b)
	case ">=":
		return is(a >= b)
	case "<":
		return is(a < b)
	case ">":
		return is(a > b)
	case "+":
		return a + b
	case "-":
		return a - b
	case "*":
		return a * b
	}
	if b == 0 {
		if n.skip == 0 {
			n.zero, n.bad = !n.bad, true
		}
		return 0
	}
	if op == "/" {
		return a / b
	}
	return a % b
}

var word, name = regexp.MustCompile(`^[A-Za-z0-9_]+`), regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*`)

func (n *numbers) one() int64 {
	n.blanks()
	n.deep++
	if n.i >= len(n.text) || n.deep > nested {
		n.bad = true
		return 0
	}
	defer func() { n.deep-- }()
	switch c := n.text[n.i]; c {
	case '(':
		n.i++
		v := n.level(0)
		n.blanks()
		if n.i >= len(n.text) || n.text[n.i] != ')' {
			n.bad = true
			return 0
		}
		n.i++
		return v
	case '-', '+', '!':
		n.i++
		if n.i < len(n.text) && n.text[n.i] == c {
			n.bad = true
			return 0
		}
		v := n.one()
		switch {
		case c == '-':
			return -v
		case c == '!' && v == 0:
			return 1
		case c == '!':
			return 0
		}
		return v
	}
	w := word.FindString(n.text[n.i:])
	n.i += len(w)
	if w == "" {
		n.bad = true
		return 0
	}
	if isName(w) {
		v, ok := n.get(w)
		if !ok {
			n.bad = true
			return 0
		}
		if w = strings.TrimSpace(v); w == "" {
			return 0
		}
	}
	v, err := number(w)
	n.bad = n.bad || err != nil
	return v
}

// number is a whole number as the shells write it: 010 is eight, 0x10 sixteen.
func number(s string) (int64, error) {
	if strings.ContainsAny(s, "_oObB") && !strings.HasPrefix(s, "0x") && !strings.HasPrefix(s, "0X") {
		return 0, strconv.ErrSyntax
	}
	return strconv.ParseInt(s, 0, 64)
}

var sets = regexp.MustCompile(`([A-Za-z_]\w*)\s*(?:(?:[-+*/%&|^]|<<|>>)?=(?:[^=]|$)|\+\+|--)|(?:\+\+|--)\s*([A-Za-z_]\w*)`)

// assigned are the variables an expression sets.
func assigned(s string) []string {
	var out []string
	for _, m := range sets.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1]+m[2])
	}
	return out
}
