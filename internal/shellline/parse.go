package shellline

import (
	"regexp"
	"slices"
	"strings"
)

// deepest is how deep the commands and words of a script may stand in each other: far past what a person writes. Below it
// the text is not read.
const deepest = 200

// parser reads a script from byte i of text on.
type parser struct {
	text  string
	i     int
	bad   int // where the text cannot be read on, -1 as long as it can
	depth int
	blank int     // where blanks or line ends were passed over last,
	end   int     // and where they start
	fixed int     // the byte of the script every place of this text is given as, 0 for its own,
	wide  int     // and how many bytes of the script the text is read from
	heres []*Here // the here-documents whose lines start at the next line end
	aside *[]Aside
	// passes says that an expansion that cannot be read is passed over, where its brackets say where it ends: the shell runs
	// nothing of such a line, but it may be one that another program fills in first (${{ x }}). Whoever asks what a line may run is
	// told of one command that is not known where a substitution stands in it
	passes bool
}

func (p *parser) at(i int) int {
	if p.fixed > 0 {
		return p.fixed
	}
	return i
}

// fail records that the text cannot be read on, and ends every loop over it.
func (p *parser) fail() {
	if p.bad < 0 {
		p.bad = min(p.i, len(p.text))
	}
	p.i = len(p.text)
}

// deeper goes one level into the text; false, and the text is not read, below the deepest. up goes back.
func (p *parser) deeper() bool {
	if p.depth == deepest {
		p.fail()
		return false
	}
	p.depth++
	return true
}

func (p *parser) up() { p.depth-- }

// skip passes over n characters, or what is left of the text.
func (p *parser) skip(n int) { p.i = min(p.i+n, len(p.text)) }

// Parse reads script text into its complete commands. unread is the byte the first one that cannot be read starts at, -1
// when all are read: the shell runs those before it, and nothing from there on.
func Parse(text string) (out []Complete, unread int) {
	out, _, unread = (&parser{text: text, bad: -1, aside: new([]Aside)}).parsed()
	return out, unread
}

// parsed is Parse, with the statements before what cannot be read in its complete command.
func (p *parser) parsed() (out []Complete, part List, unread int) {
	for {
		p.gap()
		if p.i >= len(p.text) {
			return out, nil, -1
		}
		*p.aside = nil
		c := Complete{I: p.i}
		for more := true; more; { // up to the end of its last line
			st, ok := p.statement()
			if !ok {
				p.fail()
			}
			if p.bad >= 0 {
				return out, c.List, c.I
			}
			c.List = append(c.List, st)
			c.J = p.ended()
			p.blanks()
			more = p.bad < 0 && p.i < len(p.text) && p.text[p.i] != '\n'
		}
		if p.i < len(p.text) { // the lines of its here-documents are part of it
			p.newline()
			if p.bad < 0 && len(p.heres) == 0 && p.i > 0 && hasHere(c.List, func(*Here) bool { return true }) {
				c.J = p.i
			}
		}
		if p.bad >= 0 {
			return out, c.List, c.I
		}
		for _, h := range p.heres {
			h.Missing = true
		}
		for _, a := range *p.aside {
			if a.I < c.J {
				c.Asides = append(c.Asides, a)
			}
		}
		out = append(out, c)
	}
}

// hasHere reports a here-document that is one, of the list itself or of anything in it.
func hasHere(l List, is func(*Here) bool) bool {
	found := false
	l.each(func(n *Node) {
		found = found || slices.ContainsFunc(n.Redirects, func(r Redirect) bool { return r.Here != nil && is(r.Here) })
	})
	return found
}

// each calls do for every command of the list and of those within its commands, but not of its substitutions.
func (l List) each(do func(*Node)) {
	for _, st := range l {
		for _, pipe := range st.Pipes {
			for _, n := range pipe.Commands {
				do(n)
				n.Cond.each(do)
				for _, a := range n.Arms {
					a.Cond.each(do)
					a.Body.each(do)
				}
				n.Body.each(do)
			}
		}
	}
}

// whole reads the rest of the text as one list.
func (p *parser) whole() List {
	list := p.list()
	if p.i < len(p.text) {
		p.fail()
	}
	return list
}

// blanks passes over blanks, comments and line ends a backslash takes away.
func (p *parser) blanks() {
	if p.i != p.blank {
		p.end = p.i
	}
	defer func() { p.blank = p.i }()
	for p.i < len(p.text) {
		switch c := p.text[p.i]; {
		case c == ' ' || c == '\t' || c == '\r':
			p.skip(1)
		case c == '\\' && strings.HasPrefix(p.text[p.i+1:], "\n"):
			p.skip(2)
		case c == '#':
			n := strings.IndexByte(p.text[p.i:], '\n')
			if n < 0 {
				n = len(p.text) - p.i
			}
			p.note(Aside{I: p.i, J: p.i + n})
			p.skip(n)
		default:
			return
		}
	}
}

// note keeps an aside. One in a text the script does not hold as it stands is the whole of what that text is read from.
func (p *parser) note(a Aside) {
	if p.fixed > 0 {
		a.I, a.J, a.Apart = p.fixed-1, p.fixed-1+p.wide, true
	}
	*p.aside = append(*p.aside, a)
}

// gap passes over blanks and line ends.
func (p *parser) gap() {
	for p.blanks(); p.i < len(p.text) && p.text[p.i] == '\n'; p.blanks() {
		p.newline()
	}
}

// newline passes over a line end and the here-documents that start after it.
func (p *parser) newline() {
	p.skip(1)
	heres := p.heres
	p.heres = nil
	for _, h := range heres {
		p.here(h)
	}
	p.blank = p.i
}

// ended is where what was read last ends, without the blanks and comments after it.
func (p *parser) ended() int {
	if p.i == p.blank {
		return p.end
	}
	return p.i
}

// here reads the lines of here-document h.
func (p *parser) here(h *Here) {
	from := p.i
	var kept strings.Builder
	for p.i < len(p.text) {
		line, _, more := strings.Cut(p.text[p.i:], "\n")
		start, end := p.i, p.i+len(line)
		p.i = end
		if more {
			p.skip(1)
		}
		if h.tabs {
			line = strings.TrimLeft(line, "\t")
		}
		if line == h.ends {
			h.Parts, h.I, h.J = h.read(p, from, start, kept.String()), p.at(from), p.at(start)
			return
		}
		kept.WriteString(line)
		if more {
			kept.WriteByte('\n')
		}
	}
	h.I, h.J, h.Missing = p.at(from), p.at(p.i), true
	h.Parts = h.read(p, from, p.i, kept.String()) // the text ends it
}

// read reads the lines of h: text, which stands at the bytes from to to but for the tabs left out.
func (h *Here) read(p *parser, from, to int, text string) []Part {
	aside := Aside{I: from, J: to, Here: true, Open: h.Missing}
	if h.quoted {
		p.note(aside)
		return []Part{{Kind: PartText, Quoted: true, Text: text, I: p.at(from), J: p.at(to)}}
	}
	sub := p.within(p.text[:to], from)
	if h.tabs {
		sub = p.apart(text, from, to)
	}
	sub.aside = new([]Aside) // the lines are one already
	parts := sub.inside(context{quoted: true, here: true})
	if sub.bad >= 0 {
		p.fail()
	}
	aside.Runs = slices.ContainsFunc(parts, func(x Part) bool { return x.Kind != PartText && x.runs() })
	if sub.fixed == 0 {
		for _, x := range parts {
			if x.Kind == PartCommand {
				aside.Commands = append(aside.Commands, [2]int{x.I, x.J})
			}
		}
	}
	p.note(aside)
	return parts
}

// runs reports a part that runs commands, itself or in what is put in its place.
func (x *Part) runs() bool {
	return len(x.Run) > 0 || slices.ContainsFunc(slices.Concat(x.Index, x.Arg, x.Arg2), func(y Part) bool { return y.runs() })
}

// within reads the script's own text from byte i on; apart reads text, which the script holds another way at the bytes from to to.
func (p *parser) within(text string, i int) *parser {
	return &parser{text: text, i: i, bad: -1, depth: p.depth, fixed: p.fixed, wide: p.wide, aside: p.aside, passes: p.passes}
}

func (p *parser) apart(text string, from, to int) *parser {
	sub := &parser{text: text, bad: -1, depth: p.depth, fixed: p.fixed, wide: p.wide, aside: p.aside, passes: p.passes}
	if p.fixed == 0 {
		sub.fixed, sub.wide = from+1, to-from
	}
	return sub
}

// closers are the words that end a list, where a command may start.
var closers = []string{"then", "elif", "else", "fi", "do", "done", "esac", "}", "]]", "in"}

// reserved is the word at p.i when it is one of the shell's own, "" for any other.
func (p *parser) reserved() string {
	n := strings.IndexAny(p.text[p.i:], meta)
	if n < 0 {
		n = len(p.text) - p.i
	}
	w := p.text[p.i : p.i+n]
	if rest := p.text[p.i+n:]; strings.HasSuffix(w, `\`) && len(rest) > 1 && rest[0] == '\n' && strings.IndexByte(meta, rest[1]) >= 0 {
		w = w[:n-1] // the line goes on after it
	}
	switch w {
	case "if", "then", "elif", "else", "fi", "for", "while", "until", "do", "done", "case", "in", "esac", "{", "}", "!", "[[", "]]", "function", "select", "time":
		return w
	}
	return ""
}

// take passes over the shell's own word w, which has to stand here.
func (p *parser) take(w string) {
	p.gap()
	if p.i >= len(p.text) || p.reserved() != w {
		p.fail()
		return
	}
	p.skip(len(w))
}

// list reads statements up to a word or a character that ends one, which is left.
func (p *parser) list() List {
	if !p.deeper() {
		return nil
	}
	defer p.up()
	var out List
	for p.gap(); p.i < len(p.text) && p.text[p.i] != ')' && !strings.HasPrefix(p.text[p.i:], ";;") && !strings.HasPrefix(p.text[p.i:], ";&") &&
		!slices.Contains(closers, p.reserved()); p.gap() {
		st, ok := p.statement()
		if !ok {
			p.fail()
		}
		out = append(out, st)
	}
	return out
}

// statement reads an and-or list and what ends it. ok is false where none starts here.
func (p *parser) statement() (st Statement, ok bool) {
	for {
		pipe, ok := p.pipeline()
		if !ok {
			return st, false
		}
		st.Pipes = append(st.Pipes, pipe)
		p.blanks()
		rest := p.text[p.i:]
		if !strings.HasPrefix(rest, "&&") && !strings.HasPrefix(rest, "||") {
			break
		}
		st.Ops = append(st.Ops, rest[:2])
		p.skip(2)
		p.gap()
	}
	switch rest := p.text[p.i:]; {
	case strings.HasPrefix(rest, "&"):
		st.Background = true
		p.skip(1)
	case strings.HasPrefix(rest, ";") && !strings.HasPrefix(rest, ";;") && !strings.HasPrefix(rest, ";&"):
		p.skip(1)
	case rest != "" && strings.IndexByte("\n;)", rest[0]) < 0 && !slices.Contains(closers, p.reserved()): // a word right after a compound command
		return st, false
	}
	return st, true
}

func (p *parser) pipeline() (pipe Pipeline, ok bool) {
	p.blanks()
	for w := p.word1(); w == "!" || w == "time"; w = p.word1() {
		if w == "!" {
			pipe.Not = !pipe.Not
		}
		p.skip(len(w))
		p.blanks()
		if w == "time" && strings.HasPrefix(p.text[p.i:], "-p") && (p.i+2 == len(p.text) || strings.IndexByte(meta, p.text[p.i+2]) >= 0) {
			p.skip(2)
			p.blanks()
		}
	}
	for {
		n := p.command()
		if n == nil {
			return pipe, false
		}
		pipe.Commands = append(pipe.Commands, n)
		p.blanks()
		rest := p.text[p.i:]
		if !strings.HasPrefix(rest, "|") || strings.HasPrefix(rest, "||") {
			return pipe, true
		}
		p.skip(1)
		if strings.HasPrefix(rest, "|&") {
			n.Redirects = append(n.Redirects, Redirect{Stream: "2", Op: "|&"})
			p.skip(1)
		}
		p.gap()
	}
}

// word1 is reserved, "" at the end of the text.
func (p *parser) word1() string {
	if p.i >= len(p.text) {
		return ""
	}
	return p.reserved()
}

// command reads one command, nil where none starts here.
func (p *parser) command() *Node {
	p.blanks()
	n := &Node{I: p.at(p.i)}
	if p.i >= len(p.text) {
		return nil
	}
	if !p.deeper() {
		return nil
	}
	defer p.up()
	from := p.i
	word := p.reserved()
	switch {
	case p.text[p.i] == '(':
		if end := p.closing(p.i + 2); strings.HasPrefix(p.text[p.i:], "((") && end > 0 && strings.HasPrefix(p.text[end:], ")") {
			n.Kind = Arith
			n.Words = []Word{p.text1(p.i+2, end-1)}
			p.i = end + 1
			break
		}
		p.skip(1)
		n.Kind, n.Body = Subshell, p.list()
		if p.i >= len(p.text) || p.text[p.i] != ')' || len(n.Body) == 0 {
			p.fail()
			return nil
		}
		p.skip(1)
	case word == "{":
		p.skip(1)
		n.Kind, n.Body = Group, p.body()
		p.take("}")
	case word == "if":
		n.Kind = If
		for w := "if"; ; w = "elif" {
			p.take(w)
			a := Arm{Cond: p.body()}
			p.take("then")
			a.Body = p.body()
			n.Arms = append(n.Arms, a)
			p.gap()
			if p.word1() != "elif" {
				break
			}
		}
		if p.word1() == "else" {
			p.skip(len("else"))
			n.Arms = append(n.Arms, Arm{Else: true, Body: p.body()})
		}
		p.take("fi")
	case word == "while", word == "until":
		p.skip(len(word))
		n.Kind, n.Cond = While, p.body()
		if word == "until" {
			n.Kind = Until
		}
		p.loop(n)
	case word == "for", word == "select":
		p.skip(len(word))
		p.each(n, word)
	case word == "case":
		p.skip(len(word))
		p.choice(n)
	case word == "function":
		p.skip(len(word))
		p.blanks()
		n.Words = []Word{p.word(context{})}
		n.Name = n.Words[0].Text
		p.blanks()
		if strings.HasPrefix(p.text[p.i:], "(") {
			p.skip(1)
			p.blanks()
			if !strings.HasPrefix(p.text[p.i:], ")") {
				p.fail()
				return nil
			}
			p.skip(1)
		}
		p.define(n)
	case word == "[[":
		p.skip(len(word))
		n.Kind, n.Test = Test, p.test()
		p.gap()
		if !strings.HasPrefix(p.text[p.i:], "]]") {
			p.fail()
			return nil
		}
		p.skip(2)
	case word != "" && slices.Contains(closers, word):
		return nil
	default:
		if !p.simple(n) {
			return nil
		}
		n.J = p.at(p.ended())
		return n
	}
	for p.blanks(); p.redirect(n); p.blanks() {
	}
	if p.bad >= 0 || p.i == from {
		return nil
	}
	n.J = p.at(p.ended())
	return n
}

// body reads a list that has to hold a command.
func (p *parser) body() List {
	l := p.list()
	if len(l) == 0 {
		p.fail()
	}
	return l
}

func (p *parser) loop(n *Node) {
	p.take("do")
	n.Body = p.body()
	p.take("done")
}

// text1 is the text from byte i to byte j as one word.
func (p *parser) text1(i, j int) Word {
	return Word{Text: p.text[i:j], I: p.at(i), J: p.at(j), Parts: p.quoted(i, j)}
}

// each reads a for after its word.
func (p *parser) each(n *Node, word string) {
	n.Kind = For
	if word == "select" {
		n.Kind = Select
	}
	p.blanks()
	if strings.HasPrefix(p.text[p.i:], "((") {
		end := p.closing(p.i + 2)
		if end < 0 || !strings.HasPrefix(p.text[end:], ")") {
			p.fail()
			return
		}
		n.Kind, n.Words = ForArith, []Word{p.text1(p.i+2, end-1)}
		p.i = end + 1
	} else {
		w := p.word(context{})
		if n.Name = w.Text; !IsName(n.Name) {
			p.fail()
			return
		}
		p.gap()
		if strings.HasPrefix(p.text[p.i:], "in") && (p.i+2 == len(p.text) || strings.IndexByte(meta, p.text[p.i+2]) >= 0) {
			p.skip(2)
			n.In = true
			for p.blanks(); p.i < len(p.text) && strings.IndexByte("\n;&|()", p.text[p.i]) < 0; p.blanks() {
				at := p.i
				n.Words = append(n.Words, p.word(context{}))
				if p.i == at {
					p.fail()
				}
			}
		}
	}
	p.blanks()
	if strings.HasPrefix(p.text[p.i:], ";") {
		p.skip(1)
	}
	p.gap()
	if p.word1() == "{" { // bash and busybox take one for do … done
		p.skip(1)
		n.Body = p.body()
		p.take("}")
		return
	}
	p.loop(n)
}

// choice reads a case after its word.
func (p *parser) choice(n *Node) {
	n.Kind = Case
	p.blanks()
	n.Words = []Word{p.word(context{})}
	p.gap()
	if n.Words[0].I == n.Words[0].J || !strings.HasPrefix(p.text[p.i:], "in") {
		p.fail()
		return
	}
	p.skip(2)
	for p.gap(); p.i < len(p.text) && p.reserved() != "esac"; p.gap() {
		var a Arm
		if p.text[p.i] == '(' {
			p.skip(1)
		}
		for {
			p.blanks()
			at := p.i
			a.Patterns = append(a.Patterns, p.word(context{}))
			if p.i == at {
				p.fail()
				return
			}
			p.blanks()
			if !strings.HasPrefix(p.text[p.i:], "|") {
				break
			}
			p.skip(1)
		}
		if !strings.HasPrefix(p.text[p.i:], ")") {
			p.fail()
			return
		}
		p.skip(1)
		a.Body = p.list()
		switch rest := p.text[p.i:]; {
		case strings.HasPrefix(rest, ";;&"):
			a.Falls = ";&"
			p.skip(3)
		case strings.HasPrefix(rest, ";;"):
			p.skip(2)
		case strings.HasPrefix(rest, ";&"):
			a.Falls = "&"
			p.skip(2)
		case p.word1() != "esac":
			p.fail()
			return
		}
		n.Arms = append(n.Arms, a)
	}
	p.take("esac")
}

// define reads the command a function is.
func (p *parser) define(n *Node) {
	n.Kind = Function
	p.gap()
	c := p.command()
	if c == nil || c.Kind == Simple || c.Kind == Function || n.Name == "" {
		p.fail()
		return
	}
	n.Body = List{{Pipes: []Pipeline{{Commands: []*Node{c}}}}}
}

// simple reads a simple command, or the definition of a function; false where neither stands here.
func (p *parser) simple(n *Node) bool {
	n.Kind = Simple
	from := p.i
	for p.blanks(); p.i < len(p.text); p.blanks() {
		if p.redirect(n) {
			continue
		}
		if p.bad >= 0 {
			break
		}
		c := p.text[p.i]
		if c == '(' && len(n.Words) == 1 && len(n.Sets)+len(n.Redirects) == 0 && n.Words[0].Text != "" {
			p.skip(1)
			p.blanks()
			if !strings.HasPrefix(p.text[p.i:], ")") {
				p.fail()
				return false
			}
			p.skip(1)
			n.Name = n.Words[0].Text
			p.define(n)
			return p.bad < 0
		}
		process := (c == '<' || c == '>') && strings.HasPrefix(p.text[p.i+1:], "(")
		if strings.IndexByte(meta, c) >= 0 && !process {
			break
		}
		w := p.word(context{})
		if p.i < len(p.text) && (p.text[p.i] == '<' || p.text[p.i] == '>') && digitsOnly(p.text[w.I:w.J]) {
			p.i = w.I
			p.redirect(n)
			continue
		}
		w.I, w.J = p.at(w.I), p.at(w.J)
		if len(n.Words) == 0 && w.Set != nil {
			n.Sets = append(n.Sets, w)
		} else {
			n.Words = append(n.Words, w)
		}
	}
	return p.bad < 0 && p.i > from && (len(n.Words)+len(n.Sets)+len(n.Redirects) > 0)
}

func digitsOnly(text string) bool { return text != "" && strings.Trim(text, digits) == "" }

// redirections are the operators of a redirection, a longer one before its start.
var redirections = []string{"&>>", "&>", "<<<", "<<-", "<<", "<&", "<>", "<", ">>", ">&", ">|", ">"}

// streamName is bash's name for a stream it opens and puts the number of in a variable: {fd}<.
var streamName = regexp.MustCompile(`^\{[A-Za-z_][A-Za-z0-9_]*\}[<>]`)

// longestName is how far such a name is looked for.
const longestName = 64

// redirect reads a redirection into n; false where none starts here.
func (p *parser) redirect(n *Node) bool {
	from := p.i
	for p.i < len(p.text) && strings.IndexByte(digits, p.text[p.i]) >= 0 {
		p.skip(1)
	}
	if m := streamName.FindString(p.text[p.i:min(len(p.text), p.i+longestName)]); m != "" && p.i == from {
		p.skip(len(m) - 1)
	}
	r := Redirect{Stream: p.text[from:p.i]}
	for _, op := range redirections {
		if strings.HasPrefix(p.text[p.i:], op) && (op[0] != '&' || r.Stream == "") {
			r.Op = op
			break
		}
	}
	if r.Op == "" || (r.Op == "<" || r.Op == ">") && strings.HasPrefix(p.text[p.i+1:], "(") {
		p.i = from
		return false
	}
	p.skip(len(r.Op))
	p.blanks()
	at := p.i
	r.Target = p.word(context{})
	if p.i == at {
		p.fail()
		return false
	}
	if r.Op == "<<" || r.Op == "<<-" {
		raw := p.text[r.Target.I:r.Target.J]
		r.Here = &Here{ends: r.Target.Text, quoted: strings.ContainsAny(raw, `'"\`), tabs: r.Op == "<<-"}
		p.heres = append(p.heres, r.Here)
	}
	r.Target.I, r.Target.J = p.at(r.Target.I), p.at(r.Target.J)
	n.Redirects = append(n.Redirects, r)
	return true
}

// test reads the condition of [[ … ]]: && binds more than ||, and ! most.
func (p *parser) test() *Condition {
	if !p.deeper() {
		return nil
	}
	defer p.up()
	x := p.testAnd()
	for p.gap(); strings.HasPrefix(p.text[p.i:], "||"); p.gap() {
		at := p.operator(2)
		x = &Condition{Op: "||", At: at, X: x, Y: p.testAnd()}
	}
	return x
}

func (p *parser) testAnd() *Condition {
	x := p.testOne()
	for p.gap(); strings.HasPrefix(p.text[p.i:], "&&"); p.gap() {
		at := p.operator(2)
		x = &Condition{Op: "&&", At: at, X: x, Y: p.testOne()}
	}
	return x
}

func (p *parser) testOne() *Condition {
	p.gap()
	switch {
	case p.i >= len(p.text):
		p.fail()
		return nil
	case p.word1() == "!":
		at := p.operator(1)
		return &Condition{Op: "!", At: at, X: p.testOne()}
	case p.text[p.i] == '(':
		p.skip(1)
		x := p.test()
		p.gap()
		if !strings.HasPrefix(p.text[p.i:], ")") {
			p.fail()
			return nil
		}
		p.skip(1)
		return x
	}
	at := p.i
	x := p.word(context{})
	if p.i == at || strings.HasPrefix(p.text[at:p.i], "]]") {
		p.fail()
		return nil
	}
	ends := func() bool {
		p.gap()
		rest := p.text[p.i:]
		return rest == "" || strings.HasPrefix(rest, "]]") || strings.HasPrefix(rest, "&&") || strings.HasPrefix(rest, "||") || rest[0] == ')'
	}
	if ends() {
		return &Condition{Op: "-n", Words: []Word{x}}
	}
	at = p.i
	op := p.word(context{})
	if p.i == at { // < and >
		op = p.operator(1)
	}
	if raw := p.text[x.I:x.J]; len(raw) == 2 && raw[0] == '-' && ends() {
		p.i = at
		y := p.word(context{})
		return &Condition{Op: raw, At: x, Words: []Word{y}}
	}
	p.blanks()
	at = p.i
	y := p.word(context{regex: op.Text == "=~"})
	if p.i == at {
		p.fail()
		return nil
	}
	return &Condition{Op: op.Text, At: op, Words: []Word{x, y}}
}

// operator is the operator of n characters at p.i, which it passes over.
func (p *parser) operator(n int) Word {
	from := p.i
	p.skip(n)
	return Word{Text: p.text[from:p.i], Exact: true, I: p.at(from), J: p.at(p.i)}
}
