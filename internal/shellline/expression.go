package shellline

import "strings"

// Expression is an expression of a workflow's file, "${{ Text }}", standing at From to To of a line. The runner puts its value there
// before a shell reads the line.
type Expression struct {
	Text     string
	From, To int
}

// NextExpression is the first expression of text; some says that one begins, and closed that it also ends.
func NextExpression(text string) (e Expression, some, closed bool) {
	const begins, ends = "${{", "}}"
	from := strings.Index(text, begins)
	if from < 0 {
		return e, false, false
	}
	in, _, closed := cutExpression(text[from+len(begins):], ends)
	to := from + len(begins) + len(in)
	if closed {
		to += len(ends)
	}
	return Expression{strings.TrimSpace(in), from, to}, true, closed
}

// cutExpression is s up to the ends that closes the expression it begins with (one inside a text of the expression does not), and
// what follows.
func cutExpression(s, ends string) (expr, after string, closed bool) {
	quoted := false
	for i := range len(s) {
		switch {
		case s[i] == '\'':
			quoted = !quoted
		case !quoted && strings.HasPrefix(s[i:], ends):
			return s[:i], s[i+len(ends):], true
		}
	}
	return s, "", false
}

// ExpressionName is a name an expression reads: secrets.A['b'] is Name A of Context secrets (in lower case), with the names After
// it, .b not among them. Name is empty for the context as a whole, or for a member another expression chooses.
type ExpressionName struct {
	Context, Name string
	After         []string
	From, To      int // where the context and the name stand
	// Asked: what comes of the expression is not its text: it is compared, negated, or decides with && whether another is taken.
	Asked bool
}

// ExpressionNames are the names the expression expr reads, in order. A name in a text of it and a member of something else
// (github.event.env.X) are none; a function's name is one with no Name. known is false where a text of it does not end.
func ExpressionNames(expr string) (names []ExpressionName, known bool) {
	const rest = nameFirst + digits + "-"
	word := func(at int) int { return len(expr) - len(strings.TrimLeft(expr[at:], rest)) } // the end of the name at at
	for i := 0; i < len(expr); {
		if expr[i] == '\'' {
			end := strings.IndexByte(expr[i+1:], '\'')
			if end < 0 {
				return names, false
			}
			i += end + 2
			continue
		}
		end := word(i)
		if end == i {
			i++
			continue
		}
		n := ExpressionName{Context: strings.ToLower(expr[i:end]), From: i}
		member := i > 0 && expr[i-1] == '.'
		switch i = end; {
		case strings.HasPrefix(expr[i:], "."):
			i = word(i + 1)
			n.Name = expr[end+1 : i]
		case strings.HasPrefix(expr[i:], "['"):
			if name, _, ok := strings.Cut(expr[i+2:], "']"); ok {
				n.Name, i = name, i+len(name)+4
			}
		}
		if member {
			continue
		}
		n.To = i
		at := i
		for strings.HasPrefix(expr[at:], ".") {
			to := word(at + 1)
			n.After, at = append(n.After, expr[at+1:to]), to
		}
		n.Asked = asked(expr[:n.From], expr[at:])
		names = append(names, n)
	}
	return names, true
}

// asked reports that a name standing between before and after gives an expression no text: a comparison gives true or false, and
// a && b the text of b, or the empty one of a.
func asked(before, after string) bool {
	before, after = strings.TrimSpace(before), strings.TrimSpace(after)
	for _, op := range []string{"==", "!=", "<", ">", "="} {
		if strings.HasPrefix(after, op) || strings.HasSuffix(before, op) { // = ends <= and >=
			return true
		}
	}
	return strings.HasPrefix(after, "&&") || strings.HasSuffix(before, "!")
}

// HasExpression reports that an expression begins in text.
func HasExpression(text string) bool {
	_, some, _ := NextExpression(text)
	return some
}

// SeveralLines reports that text is more than one line.
func SeveralLines(text string) bool { return strings.Contains(text, "\n") }

// IsName reports that text is a name a variable can have.
func IsName(text string) bool {
	return text != "" && strings.Trim(text, nameFirst+digits) == "" && strings.TrimLeft(text, digits) == text
}

// NextVariable is the first variable of line written $NAME or ${NAME}, and where it stands.
func NextVariable(line string) (name string, from, to int, some bool) {
	for at := 0; ; {
		i := strings.IndexByte(line[at:], '$')
		if i < 0 {
			return "", 0, 0, false
		}
		from = at + i
		after, braces := strings.CutPrefix(line[from+1:], "{")
		name = after[:len(after)-len(strings.TrimLeft(after, nameFirst+digits))]
		to = len(line) - len(after) + len(name)
		if braces && !strings.HasPrefix(line[to:], "}") || !IsName(name) {
			at = from + 1
			continue
		}
		if braces {
			to++
		}
		return name, from, to, true
	}
}
