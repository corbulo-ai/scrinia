package typescript

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// fields are the field ids a header walk reads, resolved once per grammar.
type fields struct {
	source, name, alias, declaration, value, function, arguments, object, property, key, left, body treesitter.Field
}

func resolveFields(g *treesitter.Grammar) (fields, error) {
	var f fields
	var errs []error
	for name, dst := range map[string]*treesitter.Field{"source": &f.source, "name": &f.name, "alias": &f.alias,
		"declaration": &f.declaration, "value": &f.value, "function": &f.function, "arguments": &f.arguments,
		"object": &f.object, "property": &f.property, "key": &f.key, "left": &f.left, "body": &f.body} {
		id, err := g.Field(name)
		errs = append(errs, err)
		*dst = id
	}
	return f, errors.Join(errs...)
}

// walker reads one tree's header facts.
type walker struct {
	t        *treesitter.Tree
	g        *treesitter.Grammar
	f        fields
	h        *header
	lines    []uint32
	consumed map[uint32]bool // require calls a module-level binding recorded, by start offset
	// makers are the module-level consts a declaration before binds to a made require function:
	// const req = createRequire(import.meta.url | __filename) (whether createRequire is node:module's is stage 2)
	makers  map[string]bool
	gapStmt map[uint32]string
}

// noProgramError is the failure of a file the parser read no program from: caused by the input.
type noProgramError struct {
	language, grammar string
}

func (e *noProgramError) Error() string {
	return fmt.Sprintf("does not parse as %s: the %s grammar reads no program from it (the file is not valid %s, or it uses syntax the grammar does not support)",
		e.language, e.grammar, e.language)
}

// readHeader parses content with the dialect's grammar and reads its header. A parse that fails (the runtime
// refused the input, ctx ended, or the tree's root is an ERROR node) is an error: the unit's recorded failure.
func (l *Language) readHeader(ctx context.Context, dialect model.DialectID, content []byte) (h *header, err error) {
	tr, err := treesitter.Parse(ctx, l.grammars.of(dialect), content)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, tr.Close()) }()
	return l.headerOf(tr, dialect, content)
}

// readBoth is the header and the syntax of content, of one parse (readHeader, parseSyntax).
func (l *Language) readBoth(ctx context.Context, dialect model.DialectID, content []byte) (h *header, s *syntax, err error) {
	tr, err := treesitter.Parse(ctx, l.grammars.of(dialect), content)
	if err != nil {
		return nil, nil, err
	}
	defer func() { err = errors.Join(err, tr.Close()) }()
	if h, err = l.headerOf(tr, dialect, content); err != nil {
		return nil, nil, err
	}
	s, err = l.syntaxOf(tr, dialect, content)
	return h, s, err
}

// headerOf reads the header of tr, the tree of content (readHeader).
func (l *Language) headerOf(tr *treesitter.Tree, dialect model.DialectID, content []byte) (*header, error) {
	g := l.grammars.of(dialect)
	f, err := resolveFields(g)
	if err != nil {
		return nil, fmt.Errorf("grammar %s: %w", g.Name(), err)
	}
	if tr.Root().IsError() {
		// The parser recovered no program: the tree is one ERROR node over loose fragments (a file cut off inside
		// a function, a long XML document), not a program with syntax gaps in it. Nothing binds or declares under
		// an ERROR node, so nothing read from such a tree is a fact of the file: it fails here, alone, as input.
		return nil, &noProgramError{language: languageNames[dialect], grammar: g.Name()}
	}
	h := &header{Dialect: dialect, Rows: map[uint16]int64{}, TreeBytes: tr.Memory().Retained, PeakBytes: tr.Memory().Peak}
	w := &walker{t: tr, g: g, f: f, h: h, lines: lang.LineStarts(content), consumed: map[uint32]bool{}, gapStmt: map[uint32]string{}}
	h.Rows[rProgram]++
	w.top()
	w.all()
	w.ambients()
	w.typeUses()
	for _, gp := range tr.Gaps() {
		missing := ""
		if gp.Missing {
			missing = g.KindName(gp.Kind)
		}
		h.Gaps = append(h.Gaps, gap{Start: gp.Start, End: gp.End, Line: w.line(gp.Start), Missing: missing, Statement: w.gapStmt[gp.Start]})
		h.Rows[rSyntaxGap]++
	}
	sort.SliceStable(h.Facts, func(i, j int) bool { return h.Facts[i].Start < h.Facts[j].Start })
	return h, nil
}

func (w *walker) kind(n treesitter.Node) string { return w.g.KindName(n.Kind()) }
func (w *walker) text(n treesitter.Node) string { return string(w.t.Text(n)) }

// line is the 1-based line of offset off.
func (w *walker) line(off uint32) uint32 {
	return uint32(sort.Search(len(w.lines), func(i int) bool { return w.lines[i] > off }))
}

// hasToken reports an anonymous child token with the given text.
func (w *walker) hasToken(n treesitter.Node, text string) bool {
	for _, c := range n.Children() {
		if !c.IsNamed() && w.text(c) == text {
			return true
		}
	}
	return false
}

// named returns n's named children that are not comments.
func (w *walker) named(n treesitter.Node) []treesitter.Node {
	var out []treesitter.Node
	for _, c := range n.NamedChildren() {
		if !c.IsExtra() {
			out = append(out, c)
		}
	}
	return out
}

// top reads the module's leading comments and directive prologue, then its top-level statements.
func (w *walker) top() {
	root := w.t.Root()
	leading, prologue := true, true
	for _, n := range root.NamedChildren() {
		switch k := w.kind(n); {
		case k == "hash_bang_line":
			w.directive(n, "hashbang", strings.TrimSpace(strings.TrimPrefix(w.text(n), "#!")), rHashBang)
			continue
		case k == "comment":
			if leading {
				w.leadingComment(n)
			}
			continue
		case prologue && k == "expression_statement":
			if s, ok := w.prologueString(n); ok {
				w.directive(n, "prologue", s, rPrologue)
				leading = false
				continue
			}
		}
		leading, prologue = false, false
		if n.HasError() {
			continue
		}
		w.statement(n)
	}
}

// prologueString returns the string of an expression statement that is only a string literal.
func (w *walker) prologueString(n treesitter.Node) (string, bool) {
	ch := w.named(n)
	if len(ch) != 1 || w.kind(ch[0]) != "string" {
		return "", false
	}
	return w.str(ch[0])
}

func (w *walker) directive(n treesitter.Node, name, value string, row uint16) {
	w.h.Directives = append(w.h.Directives, directive{Name: name, Value: value, Start: n.Start(), End: n.End(), Line: w.line(n.Start())})
	w.h.Rows[row]++
}

// pragmas are the @-pragmas TypeScript and the JSX transforms read from a file's leading comments, with their
// directive names; the JSX ones carry a value.
var pragmas = []struct {
	tag, name string
	value     bool
}{{"@ts-nocheck", "ts-nocheck", false}, {"@ts-check", "ts-check", false}, {"@jsxImportSource", "jsx-import-source", true},
	{"@jsxRuntime", "jsx-runtime", true}, {"@jsxFrag", "jsx-frag", true}, {"@jsx", "jsx", true}}

// leadingComment records the directives of a comment before the first statement: triple-slash references,
// pragmas and the generated-code tag.
func (w *walker) leadingComment(n treesitter.Node) {
	txt := w.text(n)
	if strings.HasPrefix(txt, "///") {
		if name, val, ok := referenceOf(txt); ok {
			switch name {
			case "path":
				w.fact(fact{Form: formReferencePath, Spec: val, Start: n.Start(), End: n.End(), Row: rReference})
			case "types":
				w.fact(fact{Form: formReferenceTypes, Spec: val, Start: n.Start(), End: n.End(), Row: rReference})
			default:
				w.directive(n, "reference-"+name, val, rReference)
			}
			return
		}
	}
	for _, p := range pragmas {
		for off := 0; ; {
			i := strings.Index(txt[off:], p.tag)
			if i < 0 {
				break
			}
			at := off + i + len(p.tag)
			off = at
			if !pragmaEnds(txt, at) {
				continue
			}
			v := ""
			if p.value {
				v = pragmaValue(txt[at:])
			}
			w.directive(n, p.name, v, rComment)
			break
		}
	}
	if generatedHeader(w.t.Text(n)) {
		w.directive(n, "generated", "", rComment)
	}
}

// pragmaEnds reports that a pragma name ends at i (so @jsx does not match @jsxImportSource).
func pragmaEnds(s string, i int) bool {
	return i >= len(s) || s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '*'
}

// pragmaValue is the first word after a pragma name.
func pragmaValue(s string) string {
	f := strings.Fields(strings.TrimSuffix(strings.TrimSpace(s), "*/"))
	if len(f) == 0 || f[0] == "*/" {
		return ""
	}
	return f[0]
}

// referenceOf reads a triple-slash directive: <reference path|types|lib|no-default-lib="v" />.
func referenceOf(txt string) (name, value string, ok bool) {
	s := strings.TrimSpace(strings.TrimPrefix(txt, "///"))
	if !strings.HasPrefix(s, "<reference") || !strings.HasSuffix(s, "/>") {
		return "", "", false
	}
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, "<reference"), "/>"))
	k, v, found := strings.Cut(s, "=")
	if !found {
		return "", "", false
	}
	v = strings.TrimSpace(v)
	if len(v) < 2 || (v[0] != '"' && v[0] != '\'') || v[len(v)-1] != v[0] {
		return "", "", false
	}
	return strings.TrimSpace(k), v[1 : len(v)-1], true
}

// fact records a dependency at its line, counting its row.
func (w *walker) fact(f fact) {
	f.Line = w.line(f.Start)
	w.h.Facts = append(w.h.Facts, f)
	w.h.Rows[f.Row]++
}

// all walks the whole tree once: dynamic imports and require calls anywhere, @ts-ignore comments, and the
// innermost statement holding each syntax gap.
func (w *walker) all() {
	pick := func(k string) bool {
		return k == "comment" || k == "call_expression" || k == "jsx_element" || k == "jsx_self_closing_element"
	}
	statement := func(k string) bool { return strings.HasSuffix(k, "_statement") || strings.HasSuffix(k, "_declaration") }
	jsx := false
	for _, n := range w.t.Select(pick, statement) {
		switch k := w.kind(n.Node); {
		case n.IsError() || n.IsMissing():
			w.gapStmt[n.Start()] = "program"
			if n.InScope {
				w.gapStmt[n.Start()] = w.g.KindName(n.Scope)
			}
		case k == "comment":
			for _, d := range []string{"@ts-ignore", "@ts-expect-error"} {
				if strings.Contains(w.text(n.Node), d) {
					w.directive(n.Node, strings.TrimPrefix(d, "@"), "", rComment)
				}
			}
		case k == "call_expression" && !n.HasError():
			w.call(n.Node)
		case (k == "jsx_element" || k == "jsx_self_closing_element") && !jsx:
			jsx = true
			w.jsxRuntimeFact(n.Node)
		}
	}
}
