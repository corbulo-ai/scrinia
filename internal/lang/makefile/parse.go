package makefile

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Parse reads a makefile into a key tree:
//
//	variables: a list of the file's assignments in order, each a map of name, op (=, :=, ?=, +=, !=) and value, and as,
//	           where it is written: override (it counts over the command line) or private (not for what a target needs)
//	targets:   a list of its rules' targets in order, one per target a rule names, each a map of
//	           name:      the target
//	           op:        :: for a rule of two colons
//	           needs:     a list of the targets it needs, the ones after a bar (order only) with them
//	           variables: a list of the assignments that hold for this target only
//	           recipe:    a list of the lines its recipe runs, each one line for the shell; an empty one for a recipe that
//	                      runs nothing
//	exports:   a list of the variables given to the commands make runs, each a map of name (* for all) and op, export or
//	           unexport
//	conditions: a list of the texts make replaces and drops: what its conditionals compare, with their word; the lines
//	           that only print a message ($(info …), $(warning …), $(error …) below a conditional), Key the function; the
//	           variables that name what an export or unexport names, Key that word
//	unread:    a list of the lines that may set or add anything: an include, a call that writes rules ($(eval …)), an undefine,
//	           a vpath, a recipe's line whose rule a conditional decides; one below a conditional without quotes
//	prefix:    a list of the lines that set what a recipe's line starts with
//
// An assignment or a target below a conditional (ifeq, ifdef, …) has the member when, the condition's line: whether it
// holds is not read. Every text is as written, its variables not replaced; in a recipe a line that ends in a backslash
// goes on in the next one, both kept, as the shell gets them. An unterminated conditional or definition, and a line that
// is none of make's, are errors, with the line.
func Parse(content []byte) (*lang.DataNode, error) {
	p := &parser{src: string(content), prefix: '\t'}
	p.root = &lang.DataNode{Kind: lang.DataMap, Site: model.Site{End: uint32(len(content))}}
	for p.pos < len(p.src) {
		if err := p.statement(); err != nil {
			return nil, fmt.Errorf("line %d: %w", p.line, err)
		}
	}
	if len(p.when) > 0 {
		return nil, fmt.Errorf("line %d: a conditional that does not end", p.line)
	}
	return p.root, nil
}

type parser struct {
	src    string
	pos    int  // the byte the next line starts at
	line   int  // the line the statement read last starts at
	next   int  // the lines read
	prefix byte // what starts a recipe's line (.RECIPEPREFIX)
	root   *lang.DataNode
	as     *lang.DataNode   // override or private, before the assignment being read
	when   []*lang.DataNode // the conditions the statement is below, the innermost last
	rule   []*lang.DataNode // the targets of the rule whose recipe goes on
	split  bool             // which rule that is depends on a conditional read before
	forks  []fork           // where each conditional the statement is below started
}

// fork is what goes on where a conditional starts: each side of it goes on from there.
type fork struct {
	rule    []*lang.DataNode
	split   bool
	differs bool // a side read so far ends with another rule
}

// ends is a statement that ends the rule before it: a line after it is none of its recipe.
func (p *parser) ends() { p.rule, p.split = nil, false }

// side ends one side of the innermost conditional.
func (p *parser) side() *fork {
	f := &p.forks[len(p.forks)-1]
	f.differs = f.differs || p.split || !sameRule(p.rule, f.rule)
	return f
}

// sameRule reports that two lists of targets are of one rule: no two rules share a target's node.
func sameRule(a, b []*lang.DataNode) bool {
	return len(a) == len(b) && (len(a) == 0 || a[0] == b[0])
}

// physical reads one line of the file: its text and the bytes it is at, without the line's end.
func (p *parser) physical() (text string, i, j int) {
	i = p.pos
	n := strings.IndexByte(p.src[i:], '\n')
	if n < 0 {
		j, p.pos = len(p.src), len(p.src)
	} else {
		j, p.pos = i+n, i+n+1
	}
	p.next++
	return strings.TrimSuffix(p.src[i:j], "\r"), i, j
}

// continued reports a line that goes on in the next one: an odd number of backslashes at its end.
func continued(s string) bool {
	return (len(s)-len(strings.TrimRight(s, `\`)))%2 == 1
}

// logical reads one line with the ones it goes on in, as written.
func (p *parser) logical() (string, model.Site) {
	p.line = p.next + 1
	text, i, j := p.physical()
	if !continued(text) || p.pos >= len(p.src) {
		return text, model.Site{Start: uint32(i), End: uint32(j)}
	}
	lines := []string{text}
	for more := text; continued(more) && p.pos < len(p.src); {
		more, _, j = p.physical()
		lines = append(lines, more)
	}
	return strings.Join(lines, "\n"), model.Site{Start: uint32(i), End: uint32(j)}
}

// shell is a line of a recipe as the shell gets it: what starts a recipe's line is taken off each line it goes on in.
func (p *parser) shell(raw string) string {
	return strings.ReplaceAll(raw, "\\\n"+string(p.prefix), "\\\n")
}

// collapse is a line outside a recipe: each break and the space around it is one space, and two backslashes before a
// break are one.
func collapse(raw string) string {
	lines := strings.Split(raw, "\n")
	if len(lines) == 1 {
		return raw
	}
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte(' ')
			l = strings.TrimLeft(l, " \t")
		}
		if i < len(lines)-1 {
			bare := strings.TrimRight(l, `\`)
			if n := (len(l) - len(bare)) / 2; n > 0 {
				l = bare + strings.Repeat(`\`, n)
			} else {
				l = strings.TrimRight(bare, " \t")
			}
		}
		b.WriteString(l)
	}
	return b.String()
}

// statement reads one line of a recipe, an assignment, a rule, a conditional's line or a directive.
func (p *parser) statement() error {
	if p.src[p.pos] == p.prefix && (len(p.rule) > 0 || p.split) {
		raw, site := p.logical()
		if p.split {
			p.unread(raw[1:], site)
			return nil
		}
		p.recipe(p.shell(raw)[1:], site)
		return nil
	}
	raw, site := p.logical()
	text := strings.TrimLeft(uncommented(collapse(raw)), " \t") // the space after a value is part of it
	if text == "" {
		return nil
	}
	word, rest := cutWord(text)
	if at, op := separator(rest); at == 0 && op != ":" { // a variable named as a directive is
		word = ""
	}
	switch word {
	case "ifeq", "ifneq", "ifdef", "ifndef":
		p.compares(text, site)
		p.when = append(p.when, scalar("when", strings.TrimSpace(text), site))
		p.forks = append(p.forks, fork{rule: p.rule, split: p.split})
		return nil
	case "else", "endif":
		if len(p.when) == 0 {
			return fmt.Errorf("%s with no conditional before it", word)
		}
		f := p.side()
		if p.when = p.when[:len(p.when)-1]; word == "else" {
			p.compares(rest, site)
			p.when = append(p.when, scalar("when", strings.TrimSpace(text), site))
			p.rule, p.split = f.rule, f.split
		} else {
			p.split = f.differs
			p.forks = p.forks[:len(p.forks)-1]
		}
		return nil
	case "include", "-include", "sinclude":
		p.ends()
		p.unread(text, site)
		return nil
	case "define":
		return p.define(rest, site)
	case "undefine", "vpath":
		p.ends()
		p.unread(text, site)
		return nil
	case "unexport":
		p.exports(rest, "unexport", site)
		return nil
	case "export", "override", "private":
		exports := false
		for word == "export" || word == "override" || word == "private" {
			if word == "export" {
				exports = true
			} else {
				p.as = scalar("as", word, site)
			}
			text = rest
			word, rest = cutWord(text)
		}
		defer func() { p.as = nil }()
		at, _ := separator(text)
		if word == "define" {
			at, _ = separator(rest)
			text = rest
		}
		if at < 0 && word != "define" {
			p.exports(text, "export", site) // it names variables, and sets none
			return nil
		}
		if exports {
			name := text
			if at >= 0 {
				name = text[:at]
			}
			p.exports(name, "export", site)
		}
		if word == "define" {
			return p.define(rest, site)
		}
	}
	at, op := separator(text)
	switch {
	case at < 0 && strings.HasPrefix(text, "$"):
		p.ends()
		if function := message(text); function != "" && (function != "error" || len(p.when) > 0) {
			p.add("conditions", scalar(function, strings.TrimSpace(text), site))
			return nil
		}
		p.unread(text, site)
		return nil
	case at < 0:
		return fmt.Errorf("a line that is no rule, assignment or directive")
	case op != ":":
		p.ends()
		v := assignment(text, at, op, site)
		if n, _ := v.Member("name"); n.Text == ".RECIPEPREFIX" {
			if len(p.when) > 0 { // which lines are a recipe's is the condition's to say
				p.unread(text, site)
				return nil
			}
			p.add("prefix", scalar("", strings.TrimSpace(text), site))
			p.prefix = '\t'
			if value, _ := v.Member("value"); value.Text != "" {
				p.prefix = value.Text[0]
			}
			return nil
		}
		p.written(v)
		p.add("variables", v)
		return nil
	}
	p.targets(raw, text, site)
	return nil
}

// unread notes a line that may set or add anything.
func (p *parser) unread(text string, site model.Site) {
	n := scalar("", strings.TrimSpace(text), site)
	if len(p.when) > 0 || p.split {
		n.Quote = lang.QuoteNone
	}
	p.add("unread", n)
}

// exports notes the variables text names, all of them for none, as given to the commands make runs or, by op unexport, not.
func (p *parser) exports(text, op string, site model.Site) {
	p.ends()
	if strings.IndexByte(text, '$') >= 0 { // what gives the names is replaced as the file is read
		p.add("conditions", scalar(op, strings.TrimSpace(text), site))
	}
	names := fields(text)
	if len(names) == 0 {
		names = []string{"*"}
	}
	for _, name := range names {
		n := &lang.DataNode{Kind: lang.DataMap, Site: site, Members: []*lang.DataNode{scalar("name", name, site), scalar("op", op, site)}}
		p.conditional(n)
		p.add("exports", n)
	}
}

// compares notes the text a conditional compares: make replaces its variables, and runs what they hold.
func (p *parser) compares(text string, site model.Site) {
	if word, _ := cutWord(text); word == "ifeq" || word == "ifneq" {
		p.add("conditions", scalar("", strings.TrimSpace(text), site))
	}
}

// targets reads a rule's line: raw as written, text without its comment.
func (p *parser) targets(raw, text string, site model.Site) {
	inline, hasInline := "", false
	head := text
	if i := semicolon(raw); i >= 0 { // the text after it is the shell's
		head, inline, hasInline = strings.TrimLeft(uncommented(collapse(raw[:i])), " \t"), p.shell(raw[i+1:]), true
	}
	at, op := separator(head)
	if at < 0 || op != ":" { // the semicolon stands before the colon
		p.ends()
		p.unread(text, site)
		return
	}
	rest, double := strings.CutPrefix(head[at+1:], ":") // a::  b
	own := (*lang.DataNode)(nil)
	if i, op := separator(rest); i >= 0 && op != ":" {
		all := strings.TrimPrefix(text[at+1:], ":") // a semicolon is part of the value
		own, hasInline = assignment(all, i, op, site), false
	}
	text = head
	p.ends()
	for _, name := range fields(text[:at]) {
		t := &lang.DataNode{Kind: lang.DataMap, Site: site, Members: []*lang.DataNode{scalar("name", name, site)}}
		p.conditional(t)
		if double {
			t.Members = append(t.Members, scalar("op", "::", site))
		}
		if own != nil {
			t.Members = append(t.Members, list("variables", site, own))
		} else {
			var needs []*lang.DataNode
			for _, need := range fields(rest) {
				if need != "|" {
					needs = append(needs, scalar("", need, site))
				}
			}
			if len(needs) > 0 {
				t.Members = append(t.Members, list("needs", site, needs...))
			}
		}
		p.add("targets", t)
		p.rule = append(p.rule, t)
	}
	if hasInline {
		p.recipe(strings.TrimSpace(inline), site)
	}
}

// recipe adds a line to the recipe of the rule read last. An empty first line is kept: it is a recipe that runs nothing,
// and takes the place of the one before.
func (p *parser) recipe(text string, site model.Site) {
	blank := strings.TrimSpace(text) == ""
	if blank {
		text = ""
	}
	for _, t := range p.rule {
		if _, has := t.Member("recipe"); has && blank {
			continue
		}
		line := scalar("", text, site)
		if len(p.when) > 0 { // whether the line is there is the condition's to say
			line.Quote = lang.QuoteNone
		}
		n, ok := t.Member("recipe")
		if !ok {
			n = list("recipe", site)
			t.Members = append(t.Members, n)
		}
		n.Members = append(n.Members, line)
		n.Site.End, t.Site.End = site.End, site.End
	}
}

// define reads a definition of several lines, up to its endef.
func (p *parser) define(head string, site model.Site) error {
	p.ends()
	start, name, op := p.line, strings.TrimSpace(head), "="
	if at, o := separator(head); at >= 0 && o != ":" {
		name, op = strings.TrimSpace(head[:at]), o
	}
	var lines []string
	for depth := 1; ; {
		if p.pos >= len(p.src) {
			p.line = start
			return fmt.Errorf("a definition that does not end")
		}
		raw, line := p.logical()
		site.End = line.End
		text := collapse(raw)
		if text == "" || text[0] != p.prefix { // a recipe's line is text, whatever it says
			switch word, _ := cutWord(strings.TrimSpace(uncommented(text))); word {
			case "define":
				depth++
			case "endef":
				depth--
			}
		}
		if depth == 0 {
			break
		}
		lines = append(lines, text)
	}
	v := variable(name, op, strings.Join(lines, "\n"), site)
	p.written(v)
	p.add("variables", v)
	return nil
}

// written marks assignment v with the word before it and the condition it is below.
func (p *parser) written(v *lang.DataNode) {
	if p.as != nil {
		v.Members = append(v.Members, p.as)
	}
	p.conditional(v)
}

// conditional marks n with the condition it is below.
func (p *parser) conditional(n *lang.DataNode) {
	if len(p.when) > 0 {
		n.Members = append(n.Members, p.when[len(p.when)-1])
	}
}

// add adds n to the file's list named key.
func (p *parser) add(key string, n *lang.DataNode) {
	l, ok := p.root.Member(key)
	if !ok {
		l = list(key, n.Site)
		p.root.Members = append(p.root.Members, l)
	}
	l.Members = append(l.Members, n)
	l.Site.End = n.Site.End
}

func scalar(key, text string, site model.Site) *lang.DataNode {
	return &lang.DataNode{Kind: lang.DataScalar, Key: key, Text: text, Quote: lang.QuoteSingle, Site: site}
}

func list(key string, site model.Site, members ...*lang.DataNode) *lang.DataNode {
	return &lang.DataNode{Kind: lang.DataList, Key: key, Members: members, Site: site}
}

func variable(name, op, value string, site model.Site) *lang.DataNode {
	return &lang.DataNode{Kind: lang.DataMap, Site: site, Members: []*lang.DataNode{
		scalar("name", name, site), scalar("op", op, site), scalar("value", value, site)}}
}

// assignment is the assignment text, whose operator op is at byte at. The space before a value is not part of it.
func assignment(text string, at int, op string, site model.Site) *lang.DataNode {
	name := strings.TrimSpace(text[:at])
	value := strings.TrimLeft(text[at+len(op):], " \t")
	if op == "::=" {
		op = ":="
	}
	return variable(name, op, value, site)
}

// separator is where the first operator of a line that stands in no reference to a variable is, and which one it is: an
// assignment's, or the colon of a rule. at is -1 for none.
func separator(s string) (at int, op string) {
	for i := 0; i < len(s); i++ {
		if n := reference(s[i:]); n > 0 {
			i += n - 1
			continue
		}
		for _, o := range []string{":::=", "::=", ":=", "?=", "+=", "!=", "="} {
			if strings.HasPrefix(s[i:], o) {
				return i, o
			}
		}
		if s[i] == ':' {
			return i, ":"
		}
	}
	return -1, ""
}

// reference is the length of the reference to a variable s starts with ($X, $(…), ${…}, $$); 0 for none. One that does
// not end takes the rest.
func reference(s string) int {
	if len(s) < 2 || s[0] != '$' {
		return 0
	}
	open, end := s[1], byte(')')
	switch open {
	case '(':
	case '{':
		end = '}'
	default:
		return 2
	}
	depth := 0
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case open:
			depth++
		case end:
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(s)
}

// message is the function a line that only prints messages calls first; "" for any other line.
func message(text string) string {
	first := ""
	for text = strings.TrimSpace(text); text != ""; text = strings.TrimLeft(text, " \t") {
		n := reference(text)
		if n < 4 {
			return ""
		}
		function, _ := cutWord(text[2:n])
		if function != "info" && function != "warning" && function != "error" { // without a text it is a variable's name
			return ""
		}
		if first == "" {
			first = function
		}
		text = text[n:]
	}
	return first
}

// uncommented is a line outside a recipe without its comment. A # in a reference to a variable starts none; before one
// that does, two backslashes are one, and an odd one makes it the character.
func uncommented(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if n := reference(s[i:]); n > 0 {
			b.WriteString(s[i : i+n])
			i += n - 1
			continue
		}
		n := 0
		for i+n < len(s) && s[i+n] == '\\' {
			n++
		}
		if i+n == len(s) || s[i+n] != '#' {
			b.WriteString(s[i:min(i+max(n, 1), len(s))])
			i += max(n, 1) - 1
			continue
		}
		b.WriteString(s[i : i+n/2])
		if n%2 == 0 {
			return b.String()
		}
		b.WriteByte('#')
		i += n
	}
	return b.String()
}

// semicolon is where the text of a rule's line ends and its recipe starts: the first semicolon that stands in no
// reference and after no comment's start; -1 for none.
func semicolon(s string) int {
	for i := 0; i < len(s); i++ {
		if n := reference(s[i:]); n > 0 {
			i += n - 1
			continue
		}
		switch s[i] {
		case '\\':
			i++
		case '#':
			return -1
		case ';':
			return i
		}
	}
	return -1
}

// fields are the words of s, a reference to a variable never split.
func fields(s string) []string {
	var out []string
	start := -1
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' || s[i] == '\t' {
			if start >= 0 {
				out, start = append(out, s[start:i]), -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
		if n := reference(s[i:]); n > 0 {
			i += n - 1
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

// cutWord is the first word of s and the rest.
func cutWord(s string) (word, rest string) {
	i := strings.IndexAny(s, " \t")
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimLeft(s[i:], " \t")
}
