package shellline

import "strings"

const (
	nameFirst  = "_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digits     = "0123456789"
	special    = "@*#?-$!"
	meta       = " \t\r\n;&|<>()"
	unquotable = "$`\"\\" // what a backslash takes its meaning from within double quotes
)

// context is where a word, or a part of one, stands.
type context struct {
	quoted bool   // within double quotes, or a text read as if it were
	here   bool   // a here-document: a double quote is text
	single bool   // a single quote quotes though the context is quoted: a pattern of ${X%…}
	ends   string // the characters that end it, "" for a blank or an operator
	regex  bool   // the right side of =~: brackets and bars are text
}

// reading is a word in the making.
type reading struct {
	parts  []Part
	text   strings.Builder // the word's Text
	exact  bool
	closes byte // what ends the pattern a bracket may have started
	lit    strings.Builder
	quoted bool // lit is quoted
	has    bool // lit is a part, be it empty
	from   int
	value  int // the parts before the value of an assignment, 0 for none
	set    *Assign
}

func (r *reading) flush(at int) {
	if r.has {
		r.parts = append(r.parts, Part{Kind: PartText, Text: r.lit.String(), Quoted: r.quoted, I: r.from, J: at})
	}
	r.lit.Reset()
	r.has = false
}

// put adds text to the literal in the making.
func (r *reading) put(text string, quoted bool, at int) {
	if r.has && r.quoted != quoted {
		r.flush(at)
	}
	if !r.has {
		r.has, r.quoted, r.from = true, quoted, at
	}
	r.lit.WriteString(text)
}

// add adds part x, whose raw text stands in the word's Text.
func (r *reading) add(x Part, raw string) {
	r.flush(x.I)
	r.parts = append(r.parts, x)
	r.text.WriteString(raw)
	r.exact = false
}

// word reads one word at p.i.
func (p *parser) word(in context) Word {
	r := &reading{exact: true}
	from := p.i
	p.read(r, in, from)
	r.flush(p.i)
	w := Word{Text: r.text.String(), Exact: r.exact, I: from, J: p.i, Parts: r.parts}
	if w.Set = r.set; w.Set != nil {
		w.Set.Value = r.parts[min(r.value, len(r.parts)):]
	}
	return w
}

// inside reads the parts up to a character of in.ends, which is left.
func (p *parser) inside(in context) []Part {
	r := &reading{}
	p.read(r, in, -1)
	if in.ends != "" && p.i >= len(p.text) {
		p.fail()
	}
	r.flush(p.i)
	return r.parts
}

// read reads parts into r. word is where the word starts, -1 for a part of one.
func (p *parser) read(r *reading, in context, word int) {
	if !p.deeper() {
		return
	}
	defer p.up()
	brackets := 0 // of a regular expression
	for p.i < len(p.text) {
		c := p.text[p.i]
		switch {
		case in.ends != "" && strings.IndexByte(in.ends, c) >= 0:
			return
		case c == '\\':
			if p.i+1 == len(p.text) {
				p.fail()
				return
			}
			next := p.text[p.i+1]
			switch {
			case next == '\n':
			case in.quoted && strings.IndexByte(unquotable, next) < 0 && (in.ends != "}" || next != '}'), in.here && next == '"':
				r.put(p.text[p.i:p.i+2], true, p.i)
				r.text.WriteString(p.text[p.i : p.i+2])
			default:
				r.put(p.text[p.i+1:p.i+2], true, p.i)
				r.text.WriteByte(next)
			}
			p.skip(2)
		case c == '$':
			p.dollar(r, in)
		case c == '`':
			p.backquoted(r, in)
		case c == '\'' && (!in.quoted || in.single):
			end := strings.IndexByte(p.text[p.i+1:], '\'')
			if end < 0 {
				p.fail()
				return
			}
			text := p.text[p.i+1 : p.i+1+end]
			r.put(text, true, p.i)
			r.text.WriteString(text)
			p.skip(end + 2)
		case c == '"' && !in.here:
			p.skip(1)
			parts, length := len(r.parts), r.lit.Len()
			p.read(r, context{quoted: true, ends: `"`}, -1)
			if len(r.parts) == parts && r.lit.Len() == length { // "" is a word, or a part of one, too
				r.put("", true, p.i)
			}
			if p.i >= len(p.text) {
				p.fail()
				return
			}
			p.skip(1)
		case in.quoted:
			p.plain(r, c, true)
		case (c == '<' || c == '>') && in.ends == "" && strings.HasPrefix(p.text[p.i+1:], "("):
			from := p.i
			p.skip(2)
			part := Part{Kind: PartProcess, Op: string(c), I: p.at(from)}
			p.inner(&part)
			part.J = p.at(p.i)
			r.add(part, p.text[from:p.i])
		case c == '(' && in.ends == "" && !in.regex && p.extended(r, word):
		case in.regex && (c == '(' || c == ')' && brackets > 0 || (c == '|' || c == '<' || c == '>') && brackets >= 0):
			switch c {
			case '(':
				brackets++
			case ')':
				brackets--
			}
			p.plain(r, c, false)
		case in.regex && brackets > 0 && c == ' ':
			p.plain(r, c, false)
		case in.ends == "" && strings.IndexByte(meta, c) >= 0:
			return
		default:
			switch {
			case c == '*', c == '?', c == '~' && p.i == word, r.closes != 0 && c == r.closes:
				r.exact = false // the shell replaces it by the names it matches, or makes several words of it
			case c == '[':
				if word >= 0 && r.value == 0 && IsName(p.text[word:p.i]) {
					if end := p.index(); end > 0 { // NAME[…]=: what stands between is no part of a word
						r.put(p.text[p.i:end], false, p.i)
						r.text.WriteString(p.text[p.i:end])
						r.exact = false
						p.i = end
						continue
					}
				}
				r.closes = ']'
			case c == '{':
				r.closes = '}'
			}
			p.plain(r, c, false)
			if c == '=' && word >= 0 && r.value == 0 {
				r.value = -1
				if set := assigned(p.text[word : p.i-1]); set != nil {
					r.flush(p.i)
					r.set, r.value = set, len(r.parts)
				}
			}
		}
	}
}

// longestIndex is how far the end of an index is looked for: a line may hold any number of brackets that never end.
const longestIndex = 256

// index is the byte after the ] that ends the index at p.i, 0 where it is not one of an assignment.
func (p *parser) index() int {
	depth := 0
	for i := p.i; i < min(len(p.text), p.i+longestIndex) && p.text[i] != '\n'; i++ {
		switch p.text[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				if rest := p.text[i+1:]; strings.HasPrefix(rest, "=") || strings.HasPrefix(rest, "+=") {
					return i + 1
				}
				return 0
			}
		}
	}
	return 0
}

// assigned is what a word sets whose text before its = is text, nil when that names no variable.
func assigned(text string) *Assign {
	a := &Assign{}
	a.Name, a.Append = strings.CutSuffix(text, "+")
	if at := strings.IndexByte(a.Name, '['); at > 0 && strings.HasSuffix(a.Name, "]") {
		a.Name, a.Index = a.Name[:at], a.Name[at+1:len(a.Name)-1]
	}
	if !IsName(a.Name) {
		return nil
	}
	return a
}

// plain adds the character c at p.i.
func (p *parser) plain(r *reading, c byte, quoted bool) {
	r.put(p.text[p.i:p.i+1], quoted, p.i)
	r.text.WriteByte(c)
	p.skip(1)
}

// extended reads what a bracket within a word opens: the words of an array after NAME=, or a pattern of bash after one of
// ?*+@!. false for any other bracket, which ends the word.
func (p *parser) extended(r *reading, word int) bool {
	if word < 0 || p.i == word {
		return false
	}
	from := p.i
	if r.set != nil && !r.set.List && r.value == len(r.parts) && !r.has {
		p.skip(1)
		r.set.List = true
		for p.gap(); p.i < len(p.text) && p.text[p.i] != ')'; p.gap() {
			at := p.i
			w := p.word(context{})
			if p.i == at {
				p.fail()
				return true
			}
			r.set.Words = append(r.set.Words, w)
		}
		if p.i >= len(p.text) {
			p.fail()
			return true
		}
		p.skip(1)
		r.text.WriteString(p.text[from:p.i])
		r.exact = false
		return true
	}
	if strings.IndexByte("?*+@!", p.text[p.i-1]) < 0 || !r.has || r.quoted {
		return false
	}
	end := p.closing(p.i + 1)
	if end < 0 {
		return false
	}
	lit := r.lit.String()
	r.lit.Reset()
	r.lit.WriteString(lit[:len(lit)-1])
	r.has = len(lit) > 1
	p.i = end
	r.add(Part{Kind: PartExt, Bash: true, Text: p.text[from-1 : end], I: from - 1, J: end}, p.text[from:end])
	return true
}

// closing is the byte after the ) that ends what a ( before from opens, -1 for none.
func (p *parser) closing(from int) int {
	depth := 1
	for i := from; i < len(p.text); i++ {
		switch p.text[i] {
		case '\\':
			i++
		case '\'':
			n := strings.IndexByte(p.text[i+1:], '\'')
			if n < 0 {
				return -1
			}
			i += n + 1
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

// inner reads the commands of a substitution after its (, up to and with its ), into x.
func (p *parser) inner(x *Part) {
	from, before := p.i, *p
	list := p.list()
	if p.i < len(p.text) && p.text[p.i] == ')' {
		p.skip(1)
		x.Run, x.Apart = []Complete{{I: p.at(from), J: p.at(p.i - 1), List: list}}, p.fixed > 0
		return
	}
	p.fail()
	if !p.passes {
		return
	}
	if n := enclosed(p.text[from-2:]); n > 0 {
		*p = before
		p.i, x.Unread = from-2+n, true
	}
}

// backquoted reads `…`: a backslash before one of $`\ is taken off, and the rest is a script.
func (p *parser) backquoted(r *reading, in context) {
	from := p.i
	var b strings.Builder
	plain := true
	i := p.i + 1
	for ; i < len(p.text) && p.text[i] != '`'; i++ {
		if p.text[i] == '\\' && i+1 < len(p.text) && (strings.IndexByte("$`\\", p.text[i+1]) >= 0 || in.quoted && p.text[i+1] == '"') {
			i++
			plain = false
		}
		b.WriteByte(p.text[i])
	}
	if i >= len(p.text) {
		p.fail()
		return
	}
	sub := p.within(p.text[:i], from+1)
	if !plain {
		sub = p.apart(b.String(), from, i+1)
	}
	list := sub.whole()
	if sub.bad >= 0 && !p.passes {
		p.fail()
		return
	}
	p.i = i + 1
	part := Part{Kind: PartCommand, Quoted: in.quoted, Apart: !plain, I: p.at(from), J: p.at(p.i)}
	if part.Unread = sub.bad >= 0; !part.Unread {
		part.Run = []Complete{{I: p.at(from) + 1, J: p.at(i), List: list}}
	}
	r.add(part, p.text[from:p.i])
}

// dollar reads what a dollar starts.
func (p *parser) dollar(r *reading, in context) {
	from := p.i
	rest := p.text[p.i+1:]
	part := Part{Kind: PartParam, Quoted: in.quoted}
	switch {
	case strings.HasPrefix(rest, "{"):
		before := *p
		p.skip(2)
		p.parameter(&part, in)
		if n := enclosed(before.text[from:]); p.bad >= 0 && p.passes && n > 0 {
			*p = before
			p.i = from + n
			part = Part{Kind: PartParam, Quoted: in.quoted, Unread: substitutes(p.text[from:p.i])}
		}
	case strings.HasPrefix(rest, "(("):
		if end := p.closing(from + 3); end > 0 && strings.HasPrefix(p.text[end:], ")") {
			part.Kind, part.Arg = PartArith, p.quoted(from+3, end-1)
			p.i = end + 1
			break
		}
		fallthrough
	case strings.HasPrefix(rest, "("):
		p.skip(2)
		part.Kind = PartCommand
		p.inner(&part)
	case rest != "" && strings.IndexByte(nameFirst, rest[0]) >= 0:
		n := len(rest) - len(strings.TrimLeft(rest, nameFirst+digits))
		part.Name = rest[:n]
		p.skip(1 + n)
	case rest != "" && strings.IndexByte(special+digits, rest[0]) >= 0:
		part.Name = rest[:1]
		p.skip(2)
	case strings.HasPrefix(rest, "'") && !in.quoted:
		text, n, ok := ansi(rest[1:])
		if !ok {
			p.fail()
			return
		}
		p.skip(2 + n)
		r.add(Part{Kind: PartText, Quoted: true, Bash: true, Text: text, I: p.at(from), J: p.at(p.i)}, "$"+rest[1:n])
		return
	case strings.HasPrefix(rest, `"`) && !in.quoted:
		p.skip(1)
		r.add(Part{Kind: PartText, Quoted: true, Bash: true, I: p.at(from), J: p.at(p.i)}, "$")
		return
	default:
		r.exact = false // as the line alone may be read: a dollar at its end
		p.plain(r, '$', in.quoted)
		return
	}
	part.I, part.J = p.at(from), p.at(p.i)
	r.add(part, p.text[from:min(p.i, len(p.text))])
}

// quoted are the parts of the text from byte i to byte j, read as if it were quoted.
func (p *parser) quoted(i, j int) []Part {
	sub := p.within(p.text[:j], i)
	parts := sub.inside(context{quoted: true, here: true})
	if sub.bad >= 0 {
		p.fail()
	}
	return parts
}

// operators are the operators of a parameter, a longer one before its start.
var operators = []string{":-", ":=", ":?", ":+", "-", "=", "?", "+", "##", "#", "%%", "%", "//", "/#", "/%", "/", "^^", "^", ",,", ",", ":", "@"}

// parameter reads ${…} after its brace, into x.
func (p *parser) parameter(x *Part, in context) {
	at := func(set string) bool { return p.i < len(p.text) && strings.IndexByte(set, p.text[p.i]) >= 0 }
	peek := func(set string) bool { return p.i+1 < len(p.text) && strings.IndexByte(set, p.text[p.i+1]) >= 0 }
	switch {
	case at("#") && peek(nameFirst+digits+"@*?$!-") && !strings.HasPrefix(p.text[p.i+1:], "-") && !strings.HasPrefix(p.text[p.i+1:], "?"):
		x.Length = true
		p.skip(1)
	case at("!") && peek(nameFirst+digits):
		x.Indirect = true
		p.skip(1)
	}
	from := p.i
	switch {
	case at(nameFirst):
		for at(nameFirst + digits) {
			p.skip(1)
		}
	case at(digits):
		for at(digits) {
			p.skip(1)
		}
	case at(special):
		p.skip(1)
	default:
		p.fail()
		return
	}
	x.Name = p.text[from:p.i]
	if at("[") {
		p.skip(1)
		x.Indexed, x.Index = true, p.inside(context{ends: "]"})
		p.skip(1)
	}
	if at("}") {
		p.skip(1)
		return
	}
	if p.i >= len(p.text) {
		p.fail()
		return
	}
	for _, op := range operators {
		if !strings.HasPrefix(p.text[p.i:], op) {
			continue
		}
		x.Op = op
		p.skip(len(op))
		pattern := strings.IndexByte("#%/^,", op[0]) >= 0
		arg := context{quoted: in.quoted, here: in.here, single: in.quoted && pattern, ends: "}"}
		first := arg
		if pattern { // it has quotes of its own: those around ${…} say nothing of it
			first = context{ends: arg.ends}
		}
		if op[0] == '/' || op == ":" {
			first.ends = "}" + op[:1]
			x.Arg = p.inside(first)
			if at(op[:1]) {
				p.skip(1)
				x.Two, x.Arg2 = true, p.inside(arg)
			}
		} else {
			x.Arg = p.inside(first)
		}
		p.skip(1)
		return
	}
	if x.Indirect && at("*") { // ${!X*}: the names that start so
		x.Op = "*"
		p.skip(1)
		if at("}") {
			p.skip(1)
			return
		}
	}
	p.fail()
}

// ansi is the text of $'…' after its first quote, and the length up to its last one.
func ansi(text string) (out string, n int, ok bool) {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\'':
			return b.String(), i + 1, true
		case c == '\\' && i+1 < len(text):
			i++
			if at := strings.IndexByte("abefnrtv", text[i]); at >= 0 {
				b.WriteByte("\a\b\x1b\f\n\r\t\v"[at])
				continue
			}
			if e := text[i]; e == 'E' {
				b.WriteByte('\x1b')
			} else if strings.IndexByte(`\'"?`, e) >= 0 {
				b.WriteByte(e)
			} else { // a number, or none: as written, for whoever reads it to say so
				b.WriteByte('\\')
				b.WriteByte(e)
			}
		default:
			b.WriteByte(c)
		}
	}
	return "", 0, false
}
