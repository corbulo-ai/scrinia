package gql

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/textcalls"
)

// What an operation does with a text: how it compares it with another (Op.compares), and what it makes of it (Op.changesText). Both
// are read when they are asked, from the names of what is called (internal/textcalls) and from the operators of the language: an
// index holds neither.

// The cases of a comparison, as CaseMatch names them.
const (
	caseExact   = "Exact"
	caseIgnored = "Ignored"
	caseNotRead = "NotRead"
)

// textLanguage is the language of op n where its methods are known by name alone, "" for every other.
func textLanguage(n *query.Node) string {
	switch path.Ext(n.File) {
	case ".py":
		return "Python"
	case ".rb", ".rake":
		return "Ruby"
	case ".java":
		return "Java"
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts":
		return "JavaScript"
	}
	return ""
}

// textCall is what is known of op n as a call of a library.
func (e *Engine) textCall(ctx context.Context, n *query.Node) (c textcalls.Call, ok bool, err error) {
	switch attr(n, "op") {
	case "Call":
		if names := n.RuleNames(); len(names) > 0 || textLanguage(n) != "JavaScript" {
			c, ok = textcalls.Of(names)
			return c, ok, nil
		}
		// a member of a value whose type is not known: the callee is the read of a field of that name
		callee, _, err := e.operandIn(ctx, n.Handle, "operand", query.Backward, "RoleCallee")
		if err != nil || callee == nil || attr(callee, "op") != "FieldRead" {
			return c, false, err
		}
		field := attr(callee, "field")
		c, ok = textcalls.OfMethod("JavaScript", field[strings.LastIndexAny(field, ". #")+1:])
		return c, ok, nil
	case "OpaqueCall":
		for _, name := range n.CalleeNames() {
			if c, ok = textcalls.OfMethod(textLanguage(n), name[strings.LastIndexByte(name, '.')+1:]); ok {
				return c, true, nil
			}
		}
	}
	return textcalls.Call{}, false, nil
}

// textOperands are the values an operation uses: a call's receiver and arguments by position, any other's operands in order.
type textOperands struct {
	w        *section
	receiver *query.Node
	at       map[int]*query.Node
}

func (t textOperands) of(position int) *query.Node {
	if position == textcalls.Receiver {
		return t.receiver
	}
	return t.at[position]
}

// argumentSlot is the slot of a call's argument 0 among its operands (Operand.slot).
const argumentSlot = 3

func (e *Engine) textOperands(ctx context.Context, h string) (t textOperands, err error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "operand", Dir: query.Backward}})
	if err != nil {
		return t, err
	}
	t.w, t.at = wrap(s), map[int]*query.Node{}
	for _, ed := range s.Edges {
		n, ok := t.w.byID[ed.To]
		switch {
		case !ok || n.Handle == h:
		case ed.Form == "RoleReceiver":
			t.receiver = n
		case ed.Form == "RoleArg" && ed.HasSlot:
			t.at[int(ed.Slot)-argumentSlot] = n
		case ed.Form == "RoleFlow" && ed.HasSlot:
			t.at[int(ed.Slot)] = n
		case ed.Form == "RoleKey":
			t.at[1] = n
		case ed.Form == "RoleBase":
			t.at[0] = n
		}
	}
	return t, nil
}

// holdsText reports whether value n is a text by its type or as a literal.
func holdsText(n *query.Node) bool {
	if n == nil || strings.HasSuffix(attr(n, "opType"), ".Symbol") { // Ruby's :name, a literal like a string
		return false
	}
	return attr(n, "opBasic") == "String" || attr(n, "litKind") == "String" || strings.HasSuffix(attr(n, "opType"), "ruby.String")
}

// mayHoldText reports whether op n, which takes values of every type, compares a text: one of the two is one, or, in a language whose
// index often knows no type (every one but Java, Go and Rust), nothing says what the first is.
func mayHoldText(n, text, with *query.Node) bool {
	if holdsText(text) || holdsText(with) {
		return true
	}
	if op := attr(text, "op"); op == "ConstructCollection" || op == "ConstructObject" || op == "Closure" || op == "FuncRef" {
		return false // it is made here, and is no text
	}
	switch attr(text, "opBasic") {
	case "", "Unknown", "Any":
	default:
		return false
	}
	return attr(text, "opType") == "" && slices.Contains([]string{"JavaScript", "Python", "Ruby"}, textLanguage(n))
}

// constantText reports whether value n is always a literal: one itself, or a variable that only literals are written to.
func (e *Engine) constantText(ctx context.Context, n *query.Node) (bool, error) {
	if litOf(n) {
		return true, nil
	}
	if op := attr(n, "op"); op != "GlobalRead" && op != "FieldRead" {
		return false, nil
	}
	s, err := e.originsOf(ctx, n.Handle)
	if err != nil {
		return false, err
	}
	from := s.results()
	return s.Complete && len(from) > 0 && !slices.ContainsFunc(from, func(x *query.Node) bool { return !litOf(x) }), nil
}

func litOf(n *query.Node) bool { return n != nil && attr(n, "op") == "Literal" }

// comparesText is Op.compares of op n: null where n compares no text, as far as is known.
func (e *Engine) comparesText(ctx context.Context, n *query.Node) (any, error) {
	none := (*obj)(nil)
	c, ok, err := e.textCall(ctx, n)
	if err != nil {
		return nil, err
	}
	if ok {
		if c.Compares == nil {
			return none, nil
		}
		t, err := e.textOperands(ctx, n.Handle)
		if err != nil {
			return nil, err
		}
		text, with := t.of(c.Compares.Text), t.of(c.Compares.With)
		if c.ByName && c.Compares.How == textcalls.Pattern {
			switch {
			case c.Compares.With == textcalls.Receiver && !e.isPattern(ctx, with):
				return none, nil // the method of something else: a test, a search
			case c.Compares.With != textcalls.Receiver && e.isPattern(ctx, text): // the pattern's method, not the text's
				text, with = with, text
			}
		}
		if text == nil || c.Compares.Any && !mayHoldText(n, text, with) {
			return none, nil
		}
		if c.Compares.How == textcalls.Equal && with != nil && !litOf(with) { // "/".equals(path), SECURE.equals(name): the path is looked at
			constant, err := e.constantText(ctx, text)
			if err != nil {
				return nil, err
			}
			if constant {
				text, with = with, text
			}
		}
		o := e.textComparison(t.w, string(c.Compares.How), text, with, c.ByName)
		cases, at, err := e.caseOf(ctx, n, c.Compares, with, t)
		if err != nil {
			return nil, err
		}
		o.vals["case"], o.vals["caseFrom"] = cases, (*obj)(nil)
		if at != nil {
			o.vals["caseFrom"] = e.opRow(at, t.w)
		}
		return o, nil
	}
	sub := attr(n, "opSub")
	if attr(n, "op") == "ElemRead" {
		sub = "ElemRead"
	}
	if !slices.Contains([]string{"Eq", "Ne", "LooseEq", "LooseNe", "In", "ElemRead"}, sub) {
		return none, nil
	}
	t, err := e.textOperands(ctx, n.Handle)
	if err != nil {
		return nil, err
	}
	a, b := t.at[0], t.at[1]
	how := textcalls.Equal
	switch {
	case a == nil || b == nil:
		return none, nil
	case sub == "ElemRead":
		if !holdsText(b) || litOf(b) { // a constant key is a field's name
			return none, nil
		}
		how, a, b = textcalls.Member, b, a
	case sub == "In" && holdsText(b):
		how, a, b = textcalls.Contains, b, a
	case sub == "In":
		if !holdsText(a) {
			return none, nil
		}
		how = textcalls.Member
	case !holdsText(a) && !holdsText(b):
		return none, nil
	case litOf(a):
		a, b = b, a
	}
	o := e.textComparison(t.w, string(how), a, b, false)
	o.vals["case"], o.vals["caseFrom"] = []string{caseExact}, (*obj)(nil)
	return o, nil
}

func (e *Engine) textComparison(w *section, how string, text, with *query.Node, byName bool) *obj {
	o := newObj("TextComparison")
	o.vals["how"], o.vals["byName"], o.vals["text"], o.vals["with"] = how, byName, e.opRow(text, w), (*obj)(nil)
	if with != nil {
		o.vals["with"] = e.opRow(with, w)
	}
	h := text.Handle
	o.lazy["changes"] = func(ctx context.Context, _ call) (any, error) { return e.changesOnTheWay(ctx, h) }
	return o
}

// changesOnTheWay are the changes that the text of handle h has been through, the last first: of every operation its value comes
// through, as far as that is known. An origin that is not known ends the way and hides none of the changes before it.
func (e *Engine) changesOnTheWay(ctx context.Context, h string) (any, error) {
	s, err := e.originsOf(ctx, h)
	if err != nil {
		return nil, err
	}
	next := map[string][]string{}
	for _, ed := range s.Edges {
		next[ed.From] = append(next[ed.From], ed.To)
	}
	var todo []string
	seen := map[string]bool{}
	for i := range s.Nodes {
		if s.Nodes[i].Handle == h {
			todo, seen[s.Nodes[i].ID] = append(todo, s.Nodes[i].ID), true
		}
	}
	out := []*obj{}
	for len(todo) > 0 {
		id := todo[0]
		todo = todo[1:]
		if n := s.byID[id]; n != nil {
			v, err := e.changesText(ctx, n)
			if err != nil {
				return nil, err
			}
			if c, ok := v.(*obj); ok && c != nil {
				out = append(out, c)
			}
		}
		for _, to := range next[id] {
			if !seen[to] {
				seen[to], todo = true, append(todo, to)
			}
		}
	}
	return out, nil
}

// changesText is Op.changesText of op n: null where n changes no text, as far as is known.
func (e *Engine) changesText(ctx context.Context, n *query.Node) (any, error) {
	none := (*obj)(nil)
	c, ok, err := e.textCall(ctx, n)
	if err != nil {
		return nil, err
	}
	join := !ok && attr(n, "op") == "Operator" && attr(n, "opSub") == "Add"
	slice := !ok && attr(n, "op") == "Slice"
	if !join && !slice && (!ok || c.Changes == nil) {
		return none, nil
	}
	t, err := e.textOperands(ctx, n.Handle)
	if err != nil {
		return nil, err
	}
	var kind textcalls.Kind
	var text, part *query.Node
	switch {
	case join:
		if kind, text, part = textcalls.SuffixAdded, t.at[0], t.at[1]; litOf(text) {
			kind, text, part = textcalls.PrefixAdded, part, text
		}
		if !holdsText(text) && !holdsText(part) {
			return none, nil
		}
	case slice:
		if kind, text = textcalls.Cut, t.at[0]; !holdsText(text) {
			return none, nil
		}
	default:
		kind, text, part = c.Changes.Kind, t.of(c.Changes.Text), t.of(c.Changes.Part)
	}
	if text == nil {
		return none, nil
	}
	o := newObj("TextChange")
	o.vals["at"] = e.opRow(n, t.w)
	o.vals["kind"], o.vals["byName"], o.vals["text"], o.vals["part"] = string(kind), c.ByName, e.opRow(text, t.w), (*obj)(nil)
	if part != nil && !isNil(part) {
		o.vals["part"] = e.opRow(part, t.w)
	}
	return o, nil
}

func isNil(n *query.Node) bool { return litOf(n) && attr(n, "litKind") == "Nil" }

// isPattern reports whether value n is a pattern, as far as its origins say.
func (e *Engine) isPattern(ctx context.Context, n *query.Node) bool {
	if n == nil {
		return false
	}
	s, err := e.originsOf(ctx, n.Handle)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(s.Nodes, func(x query.Node) bool {
		_, made := textcalls.MakesPattern(x.RuleNames())
		return attr(&x, "litKind") == "Regex" || made && attr(&x, "op") == "Call"
	})
}

// caseOf is what comparison c of call n makes of upper and lower case, and, where that is not known, the operation that decides it.
func (e *Engine) caseOf(ctx context.Context, n *query.Node, c *textcalls.Comparison, with *query.Node, t textOperands) (cases []string, from *query.Node, err error) {
	switch c.Case {
	case textcalls.Exact:
		return []string{caseExact}, nil, nil
	case textcalls.Ignored:
		return []string{caseIgnored}, nil, nil
	case textcalls.OfPattern:
	}
	if with == nil {
		return []string{caseNotRead}, n, nil
	}
	language := textLanguage(n)
	if f := t.at[c.Flags]; c.Flags != textcalls.None && f != nil && !isNil(f) {
		switch ignores, known := e.flagsIgnoreCase(language, f); {
		case ignores:
			return []string{caseIgnored}, nil, nil
		case !known:
			return []string{caseNotRead}, f, nil
		}
	}
	s, err := e.originsOf(ctx, with.Handle)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	note := func(ignores bool) { seen[map[bool]string{true: caseIgnored, false: caseExact}[ignores]] = true }
	makers := map[string]*query.Node{}
	for i := range s.Nodes {
		x := &s.Nodes[i]
		_, made := textcalls.MakesPattern(x.RuleNames())
		switch {
		case attr(x, "op") == "Call" && made:
			makers[x.Handle] = x
		case attr(x, "op") == "ConstructObject": // new RegExp(…): the call is made on the object
			calls, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{x.Handle}, Family: "operand", Dir: query.Forward}})
			if err != nil {
				return nil, nil, err
			}
			for j := range calls.Nodes {
				m := &calls.Nodes[j]
				if _, ok := textcalls.MakesPattern(m.RuleNames()); ok && attr(m, "op") == "Call" {
					makers[m.Handle] = m
				}
			}
		}
	}
	for _, x := range s.results() {
		switch {
		case attr(x, "litKind") == "Regex":
			if !textcalls.PatternIgnoresCase(attr(x, "lit"), true) && textLanguage(x) == "Ruby" && !e.rn.rd.PatternFlagsRecorded() {
				seen[caseNotRead], from = true, x // it may say i behind it, which this index has not
				continue
			}
			note(textcalls.PatternIgnoresCase(attr(x, "lit"), true))
		case attr(x, "litKind") == "String" && len(makers) == 0:
			note(textcalls.PatternIgnoresCase(attr(x, "lit"), false))
		}
	}
	for _, m := range makers {
		ignores, at, err := e.makerIgnoresCase(ctx, language, m)
		if err != nil {
			return nil, nil, err
		}
		if at != nil {
			seen[caseNotRead], from = true, at
			continue
		}
		note(ignores)
	}
	if len(seen) == 0 || !s.Complete && len(makers) == 0 && !seen[caseIgnored] && !seen[caseExact] {
		seen[caseNotRead], from = true, with
	}
	for _, c := range []string{caseExact, caseIgnored, caseNotRead} {
		if seen[c] {
			cases = append(cases, c)
		}
	}
	return cases, from, nil
}

// makerIgnoresCase reports whether the pattern that call m makes takes upper and lower case as the same; from is the flags that decide
// it where they are not known. A pattern whose own text is not a constant may say (?i) too: no flag of the call says so, and that is
// what is told.
func (e *Engine) makerIgnoresCase(ctx context.Context, language string, m *query.Node) (ignores bool, from *query.Node, err error) {
	maker, _ := textcalls.MakesPattern(m.RuleNames())
	t, err := e.textOperands(ctx, m.Handle)
	if err != nil {
		return false, nil, err
	}
	if f := t.at[maker.Flags]; maker.Flags != textcalls.None && f != nil && !isNil(f) {
		ignores, known := e.flagsIgnoreCase(language, f)
		if !known {
			return false, f, nil
		}
		if ignores {
			return true, nil, nil
		}
	}
	text := t.at[maker.Text]
	return litOf(text) && textcalls.PatternIgnoresCase(attr(text, "lit"), attr(text, "litKind") == "Regex"), nil, nil
}

// flagsIgnoreCase reads value f as the flags of a pattern; known is false where it is no constant.
func (e *Engine) flagsIgnoreCase(language string, f *query.Node) (ignores, known bool) {
	if lit := attr(f, "lit"); lit != "" {
		return textcalls.IgnoresCase(language, lit), true
	}
	if _, name, ok := strings.Cut(attr(f, "globalSymbol"), " "); ok { // re.IGNORECASE
		ignores = textcalls.IgnoresCase(language, name)
		return ignores, ignores || strings.Contains(name, "re.")
	}
	return false, false
}

// textPred is the name predicate of ops(text:): the calls of the libraries' functions that compare a text, or change one. A name of Java's
// has its parameter types behind it. A call of a member so named whose callee is not known is a gap of the list, as in ops(callee:).
func textPred(uses []string, tests bool) map[string]any {
	var names, quoted []string
	for _, use := range uses {
		for _, n := range textcalls.Names(use == "Compares") {
			names, quoted = append(names, n), append(quoted, regexp.QuoteMeta(n))
		}
	}
	p := nameOf("callee", "^("+strings.Join(quoted, "|")+`)(\(.*)?$`)
	p["open"] = openFor(eachWithBases(names), tests)
	return p
}
