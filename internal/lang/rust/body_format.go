package rust

import (
	"bytes"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// fmtVals translates format arguments into a format call's operands: the format string first, then its values.
// The explicit arguments (positional and name = expr) are their expressions and the format string's inline names
// ({name}, name$) uses anchored inside it, translated in that order (explicit first). A literal format string is a
// literal (the EffectFormatBraces operand of the std callee's rule); when its placeholders are plain
// (model.BraceArguments) the values follow it one per placeholder, in the text's order — the value each placeholder
// formats, an argument a placeholder names twice given twice — so value k is the text's part k (model.FormatPieces);
// otherwise in translation order. For std's own macros (std: rustc checks the format against the arguments), a
// literal whose placeholders and arguments do not match does not type-check: it is an opaque value; another crate's
// macro may give its arguments another syntax, so its literal stays, with the values in translation order. A format
// string that is no literal is a value like the rest.
func (x *bx) fmtVals(args []treesitter.Node, std bool) []model.ValIx {
	x.noMove++ // format arguments are borrowed
	defer func() { x.noMove-- }()
	var vals []model.ValIx
	named := map[string]int{} // a named argument's index among the explicit ones
	// A formatted argument is borrowed by a formatting trait every primitive implements: it does not constrain the
	// argument's type (R16), unless the string takes a width or precision from an argument (`1$`, `.*`: a usize).
	plain := len(args) > 0 && (x.w.kind(args[0]) == "string_literal" || x.w.kind(args[0]) == "raw_string_literal") &&
		!strings.Contains(x.w.text(args[0]), "$") && !strings.Contains(x.w.text(args[0]), ".*")
	value := func(a treesitter.Node) {
		e := a
		if x.w.kind(a) == "assignment_expression" {
			if l := x.must(a, "left"); x.w.kind(l) == "identifier" { // name = expr; `..=end` is a range (prefixInclusive)
				named[x.w.text(l)] = len(vals)
				e = x.must(a, "right")
			}
		}
		vals = append(vals, x.unitOperand(e, x.expr(e)))
		if plain {
			x.explainNode(e, nil)
		}
	}
	if len(args) == 0 {
		return nil
	}
	f := args[0]
	if k := x.w.kind(f); k != "string_literal" && k != "raw_string_literal" {
		// not a literal format string: an argument like the rest (tracing's fields need none: trace!(pos = reader.pos()))
		for _, a := range args {
			value(a)
		}
		return vals
	}
	for _, a := range args[1:] {
		value(a)
	}
	var captured []model.ValIx
	for _, c := range fmtCaptures(x.fc.src, int(f.Start()), int(f.End()), x.w.kind(f) == "raw_string_literal") {
		if _, ok := named[c.name]; ok {
			continue
		}
		if v := x.captureUse(c, f); v != model.NoOp {
			captured = append(captured, v)
		}
	}
	text, err := stringLiteral(x.w.text(f))
	if err != nil {
		x.fail("%v", err)
		return append(append([]model.ValIx{x.expr(f)}, vals...), captured...)
	}
	pa, ok := model.BraceArguments(text)
	if !ok {
		return append(append([]model.ValIx{x.expr(f)}, vals...), captured...) // no part's place is stated
	}
	placed, ok := placeholderValues(pa, vals, named, captured)
	switch {
	case !ok && std:
		return append(append([]model.ValIx{x.opaque(f, model.ReasonTypeCheckError, rMacroCall)}, vals...), captured...)
	case !ok:
		return append(append([]model.ValIx{x.expr(f)}, vals...), captured...)
	}
	return append([]model.ValIx{x.expr(f)}, placed...)
}

// placeholderValues are the values a plain format's placeholders format, in order (std::fmt "Positional
// parameters", "Named parameters"): a placeholder naming no argument takes the next of an iterator over the explicit
// arguments that only such placeholders advance; an index names the explicit argument at it (a named argument has
// one, after the positional ones); a name names the named argument of that name, else the next captured variable
// (the captures are the format's inline names in order, fmtCaptures). ok is false when a placeholder names an
// argument the call does not pass, or an argument or a capture is left over (rustc rejects an argument no
// placeholder uses).
func placeholderValues(args []string, vals []model.ValIx, named map[string]int, captured []model.ValIx) ([]model.ValIx, bool) {
	out := make([]model.ValIx, 0, len(args))
	used := make([]bool, len(vals))
	next, c := 0, 0
	for _, a := range args {
		var k int
		switch {
		case a == "":
			k, next = next, next+1
		case model.FormatIndex(a):
			n, err := strconv.Atoi(a)
			if err != nil {
				return nil, false
			}
			k = n
		default:
			if i, ok := named[a]; ok {
				k = i
				break
			}
			if c >= len(captured) {
				return nil, false
			}
			out = append(out, captured[c])
			c++
			continue
		}
		if k >= len(vals) {
			return nil, false
		}
		out, used[k] = append(out, vals[k]), true
	}
	for _, u := range used {
		if !u {
			return nil, false
		}
	}
	return out, c == len(captured)
}

// fmtCapture is a name a format string uses (an inline argument or a width/precision parameter) and its span.
type fmtCapture struct {
	name       string
	start, end int
}

// fmtCaptures are the names a format string literal src[s:e] captures, in order (Reference, std::fmt: `{name}`,
// `{name:…}`, `{:name$}`, `{:.name$}`; `{{` and `}}` are text). The format is the literal's value: an escape is one
// character of it (cookedChars), so "\u{ab}" is the character «, never a placeholder, and "\u{7b}" is a brace.
func fmtCaptures(src []byte, s, e int, raw bool) []fmtCapture {
	cs := cookedChars(src, s, e, raw)
	var out []fmtCapture
	for i := 0; i < len(cs); {
		switch c := cs[i].r; {
		case c == '{' && i+1 < len(cs) && cs[i+1].r == '{':
			i += 2
		case c == '{':
			j := i + 1
			for j < len(cs) && cs[j].r != '}' {
				j++
			}
			out = append(out, placeholderNames(cs[i+1:j])...)
			i = j + 1
		default:
			i++
		}
	}
	return out
}

// cookedChar is one character of a string literal's value and the source span that writes it (an escape's whole
// span).
type cookedChar struct {
	r          rune
	start, end int
}

// cookedChars are the characters of the value of the string literal src[s:e], between its quotes, each with the
// span writing it: a raw string's bytes as written; an escape (rustUnescape) as the one character it writes, a line
// continuation as none. An escape that does not decode is skipped (the literal's own translation reports it).
func cookedChars(src []byte, s, e int, raw bool) []cookedChar {
	i := s
	for i < e && src[i] != '"' {
		i++
	}
	i++
	end := e
	for end > i && src[end-1] != '"' {
		end-- // a raw string's closing hashes
	}
	end-- // the closing quote
	var out []cookedChar
	for i < end {
		if src[i] != '\\' || raw {
			r, n := utf8.DecodeRune(src[i:end])
			out = append(out, cookedChar{r: r, start: i, end: i + n})
			i += n
			continue
		}
		j := min(i+2, end)
		switch {
		case j > i+1 && src[i+1] == 'u':
			if k := bytes.IndexByte(src[j:end], '}'); k >= 0 {
				j += k + 1
			}
		case j > i+1 && src[i+1] == 'x':
			j = min(i+4, end)
		case j > i+1 && (src[i+1] == '\n' || src[i+1] == '\r'):
			for j < end && strings.IndexByte(" \t\r\n", src[j]) >= 0 {
				j++
			}
		}
		if v, err := rustUnescape(string(src[i:j]), false); err == nil {
			for _, r := range v {
				out = append(out, cookedChar{r: r, start: i, end: j})
			}
		}
		i = j
	}
	return out
}

// placeholderNames are the names a placeholder's text cs uses: its argument when an identifier, and identifiers
// followed by $ in its spec; each spans the source writing it.
func placeholderNames(cs []cookedChar) []fmtCapture {
	var out []fmtCapture
	isID := func(r rune, first bool) bool {
		return r == '_' || unicode.IsLetter(r) || !first && unicode.IsDigit(r)
	}
	name := func(a, b int) fmtCapture {
		var sb strings.Builder
		for _, c := range cs[a:b] {
			sb.WriteRune(c.r)
		}
		return fmtCapture{name: sb.String(), start: cs[a].start, end: cs[b-1].end}
	}
	j := 0
	for j < len(cs) && isID(cs[j].r, j == 0) {
		j++
	}
	if j > 0 {
		out = append(out, name(0, j))
	}
	for k := j; k < len(cs); k++ {
		if cs[k].r != '$' {
			continue
		}
		b := k
		for b > j && isID(cs[b-1].r, false) {
			b--
		}
		if b < k && isID(cs[b].r, true) {
			out = append(out, name(b, k))
		}
	}
	return out
}

// captureUse reads a name the format string lit captures, anchored at the name: the value the identifier names
// where the string stands (std::fmt, "Named parameters": an implicit argument is the variable of that name in
// scope). A local is its Use, a const or static its GlobalRead; any other name (a const generic parameter, an item
// declared in the body, a name the unit does not resolve) is an open value with an unresolved record, as the same
// identifier written as an expression is.
func (x *bx) captureUse(c fmtCapture, lit treesitter.Node) model.ValIx {
	site := x.captureSite(c, lit)
	if l, ok := x.lookupLocal(x.hygAt(c.name, lit.Start())); ok {
		return x.typedV(x.b.Ops().Use(model.OpHead{Site: site, Prov: syn, Type: x.tyOf(l.t)}, l.ix), l.t)
	}
	r := x.resolvePath(x.tc, []string{c.name}, nsValue)
	if e, picked := pick(r.entries); picked && (e.kind == eConst || e.kind == eStatic) {
		return x.globalRead(site, e)
	}
	why := r.reason
	if why == model.ReasonInvalid {
		why = model.ReasonTypeCheckError
	}
	v := x.opaqueAt(site, why, x.rowOfNode(lit), nil)
	x.b.Unresolved(model.UnresolvedCallee, c.name, why, site, model.NoSym, v)
	return v
}

// captureSite is the site of a captured name: its span inside the string, or for a string an expansion placed,
// the same span of the caller's string when the caller wrote it, else the string's own site (the invocation).
func (x *bx) captureSite(c fmtCapture, lit treesitter.Node) model.Site {
	if x.fe.segAt(lit.Start()) == nil {
		return x.b.Site(c.start, c.end)
	}
	if o, exp := x.fe.origin(lit.Start(), lit.End()); !exp && o.end-o.start == lit.End()-lit.Start() {
		off := c.start - int(lit.Start())
		return x.b.Site(int(o.start)+off, int(o.start)+off+c.end-c.start)
	}
	return x.site(lit)
}

// fmtCall is a call of the std function at path with the format arguments, typed res, anchored at at (Exact when
// the std shapes declare it; its behaviour is the catalogue's).
func (x *bx) fmtCall(at treesitter.Node, args []treesitter.Node, path string, res *rt) model.ValIx {
	vals := x.fmtVals(args, true)
	if x.diverged() {
		return model.NoOp
	}
	callee, p := x.stdCallee(path)
	f := x.b.Ops().FuncRef(x.headP(at, nil, p), model.FuncRefFunction, x.b.Sym(callee), model.NoOp)
	return x.typedV(x.b.Ops().Call(x.headP(at, res, p), model.CallPlain, f, model.NoOp, vals...), res)
}

// writeMacro is write!(dst, fmt, args) and writeln!: dst.write_fmt(format_args!(fmt, args)), the method found by the
// lookup on dst's type, its result a Result. As format! is a call of alloc's fmt::format with the format arguments
// (fmtCall), the format_args! the method is handed is its own operands: the format string, then the values its
// placeholders format (fmtVals), which the method's rule writes into the destination (catalog rust/stdstring).
func (x *bx) writeMacro(n treesitter.Node, args []treesitter.Node) model.ValIx {
	if len(args) == 0 {
		return x.opaque(n, model.ReasonTypeCheckError, rMacroCall)
	}
	return x.invoke(n, n, args[0], "write_fmt", func([]*rt, *callGen) []model.ValIx { return x.fmtVals(args[1:], true) })
}

// formatArgs is format_args!(fmt, args) as a value: the fmt::Arguments it builds, a call named by the macro (std's
// format_args!, a compiler builtin no std shape declares) with the format arguments (fmtVals), whose rule keeps the
// format string and derives the result from the values (catalog rust/stdstring).
func (x *bx) formatArgs(at treesitter.Node, args []treesitter.Node) model.ValIx {
	vals := x.fmtVals(args, true)
	if x.diverged() {
		return model.NoOp
	}
	res := x.itemType("fmt::Arguments")
	f := x.b.Ops().FuncRef(x.headP(at, nil, typed), model.FuncRefFunction, x.b.Sym(stdFn("format_args!")), model.NoOp)
	return x.typedV(x.b.Ops().Call(x.headP(at, res, typed), model.CallPlain, f, model.NoOp, vals...), res)
}

// panicWith ends the block with a panic carrying the message: a format of the arguments, or the macro's own
// message without them.
func (x *bx) panicWith(n treesitter.Node, name string, args []treesitter.Node) {
	var msg model.ValIx
	if len(args) > 0 {
		msg = x.fmtCall(args[0], args, "fmt::format", x.stringT())
	} else {
		msg = x.strLit(n, panicMessages[name])
	}
	x.b.Ops().Panic(x.site(n), syn, msg)
}

// strLit is a string literal value anchored at n.
func (x *bx) strLit(n treesitter.Node, s string) model.ValIx {
	t := ptrT(basicT(model.BasicString, 0))
	return x.typedV(x.b.Ops().Literal(x.head(n, t), x.b.Lit(model.LitString, 0, s), model.NoSym), t)
}

// assertMacro is assert!(c, …), assert_eq!(a, b, …), assert_ne!(a, b, …): the condition (a == b, a != b) branches;
// the failing side builds its message and panics.
func (x *bx) assertMacro(n treesitter.Node, name string, args []treesitter.Node) {
	var cond model.ValIx
	var rest []treesitter.Node
	at := n
	switch {
	case name == "assert" && len(args) >= 1:
		cond, at, rest = x.exprWant(args[0], basicT(model.BasicBool, 0)), args[0], args[1:]
	case len(args) >= 2:
		k := model.OperatorEq
		if name == "assert_ne" {
			k = model.OperatorNe
		}
		cond, rest = x.compare(n, k, args[0], args[1]), args[2:]
	default:
		x.b.Ops().Panic(x.site(n), syn, x.opaque(n, model.ReasonTypeCheckError, rMacroCall))
		return
	}
	ok, fail := x.b.Block(), x.b.Block()
	x.b.Ops().Branch(x.site(at), syn, cond, ok, fail)
	x.start(fail)
	var msg model.ValIx
	if len(rest) > 0 {
		msg = x.fmtCall(rest[0], rest, "fmt::format", x.stringT())
	} else {
		msg = x.strLit(n, "assertion failed")
	}
	// the failing side is the assertion macro's own: a call named by the macro (std's assert_eq!, as a logger macro
	// is named by its crate's), which the catalogue labels an assertion, then the panic it raises
	var failArgs []model.ValIx
	if msg != model.NoOp {
		failArgs = append(failArgs, msg)
	}
	f := x.b.Ops().FuncRef(x.headP(n, nil, typed), model.FuncRefFunction, x.b.Sym(stdFn(name+"!")), model.NoOp)
	x.b.Ops().Call(x.headP(n, tupleT(), typed), model.CallPlain, f, model.NoOp, failArgs...)
	x.b.Ops().Panic(x.site(n), syn, msg)
	x.start(ok)
}

// mayRun translates body under a branch on an opaque condition (why: what decides it), then joins.
func (x *bx) mayRun(n treesitter.Node, why model.Reason, body func()) {
	cond := x.opaque(n, why, rMacroCall)
	run, after := x.b.Block(), x.b.Block()
	x.b.Ops().Branch(x.site(n), open(why), cond, run, after)
	x.start(run)
	body()
	if x.b.Live() {
		x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, after)
	}
	x.start(after)
}

// loggerCall is a logger macro of another crate that was not expanded (its crate's macros are not read): an opaque
// call named by the macro (its crate and its path there, with the invocation's "!": log's info!) with the format
// arguments, which run only when the level is enabled (a branch on an opaque condition); arguments that do not
// parse leave the macro opaque.
func (x *bx) loggerCall(n treesitter.Node, s, e int, crate, name string) model.ValIx {
	args, ok := x.macroArgs(s, e)
	if !ok {
		return x.opaque(n, model.ReasonUnexpandedMacro, rMacroCall)
	}
	x.mayRun(n, model.ReasonUnexpandedMacro, func() {
		rw, _ := rowByNo(rMacroCall)
		x.b.OpaqueCall(translate.OpaqueSpec{Row: rw.Row, Kind: model.OpaqueCall, Reason: model.ReasonUnexpandedMacro,
			Open: model.LayerControl | model.LayerValue | model.LayerCall, Site: x.site(n), Type: x.tyOf(nil),
			Sym: x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: crate, Name: name + "!"})},
			open(model.ReasonUnexpandedMacro), model.CallPlain, model.NoOp, x.fmtVals(args, false)...)
	})
	return model.NoOp
}
