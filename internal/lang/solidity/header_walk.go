package solidity

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// walker reads one tree's header facts and counts every node on its construct row.
type walker struct {
	t     *treesitter.Tree
	g     *treesitter.Grammar
	h     *header
	lines []uint32
	rowOf map[treesitter.Kind]uint16 // the kind row of every named kind
	stage map[uint16]stage           // the stage of every row
	f     struct {
		name, source, alias, importName, keyType, valueType, typ, body, ancestor, value, returnType treesitter.Field
	}
}

// newWalker binds the grammar's fields and the table's kinds for one file.
func (l *Language) newWalker(content []byte) (*walker, error) {
	g := l.grammar
	w := &walker{g: g, h: newHeader(), lines: lang.LineStarts(content), rowOf: map[treesitter.Kind]uint16{},
		stage: map[uint16]stage{}}
	var errs []error
	for name, dst := range map[string]*treesitter.Field{"name": &w.f.name, "source": &w.f.source, "alias": &w.f.alias,
		"import_name": &w.f.importName, "key_type": &w.f.keyType, "value_type": &w.f.valueType, "type": &w.f.typ,
		"body": &w.f.body, "ancestor": &w.f.ancestor, "value": &w.f.value, "return_type": &w.f.returnType} {
		id, err := g.Field(name)
		errs = append(errs, err)
		*dst = id
	}
	for _, r := range table {
		w.stage[r.No] = r.pending
		if r.kind == "" || r.Name != r.kind {
			continue
		}
		k, err := g.Named(r.kind)
		errs = append(errs, err)
		w.rowOf[k] = r.No
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("grammar %s: %w", g.Name(), err)
	}
	return w, nil
}

// readHeader parses content and reads its header. A parse the runtime refuses (or a cancelled ctx) is an error:
// the unit's recorded failure.
func (l *Language) readHeader(ctx context.Context, content []byte) (h *header, err error) {
	g := l.grammar
	w, err := l.newWalker(content)
	if err != nil {
		return nil, err
	}
	tr, err := treesitter.Parse(ctx, g, content)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, tr.Close()) }()
	w.t = tr
	w.h.Rows[rSourceFile]++
	root := tr.Root()
	for i := range root.ChildCount() {
		c, ok := root.Child(i)
		if !ok || !c.IsNamed() || c.IsError() || c.IsMissing() {
			continue
		}
		w.unit(c)
	}
	var ranges []string
	for _, p := range w.h.Pragmas {
		if p.Key == "solidity" {
			ranges = append(ranges, p.Value)
		}
	}
	a, rerr := classify(ranges)
	if rerr != nil {
		w.h.Unread = append(w.h.Unread, fmt.Sprintf("version pragma: %v", rerr))
	}
	w.h.Arith = a
	for _, gp := range tr.Gaps() {
		missing := ""
		if gp.Missing {
			missing = g.KindName(gp.Kind)
		}
		w.h.Gaps = append(w.h.Gaps, gap{Start: gp.Start, End: gp.End, Line: w.line(gp.Start), Missing: missing})
		w.h.Rows[rSyntaxGap]++
	}
	return w.h, nil
}

func (w *walker) kind(n treesitter.Node) string { return w.g.KindName(n.Kind()) }
func (w *walker) text(n treesitter.Node) string { return string(w.t.Text(n)) }

// line is the 1-based line of offset off.
func (w *walker) line(off uint32) uint32 {
	return uint32(sort.Search(len(w.lines), func(i int) bool { return w.lines[i] > off }))
}

// unit reads one source unit element: a directive, or a declaration whose name and resolution facts it records and
// whose constructs it counts (declaration rows translated, bodies pending).
func (w *walker) unit(n treesitter.Node) {
	switch w.kind(n) {
	case "pragma_directive":
		w.pragma(n)
		w.countAll(n, true)
		return
	case "import_directive":
		w.importDirective(n)
		return
	case "comment":
		w.countAll(n, true)
		return
	}
	w.countDecl(n, w.kind(n))
	kinds := map[string]declKind{"contract_declaration": declContract, "interface_declaration": declInterface,
		"library_declaration": declLibrary, "struct_declaration": declStruct, "enum_declaration": declEnum,
		"error_declaration": declError, "event_definition": declEvent, "user_defined_type_definition": declValueType,
		"function_definition": declFunction, "constant_variable_declaration": declConstant}
	switch k := w.kind(n); {
	case k == "using_directive":
		w.using(n)
	case kinds[k] != 0:
		nm, ok := n.Field(w.f.name)
		if !ok {
			return // a syntax gap stands in its place
		}
		d := topDecl{Kind: kinds[k], Name: w.text(nm), Line: w.line(n.Start())}
		if d.Kind == declContract && w.hasToken(n, "abstract") {
			d.Kind = declAbstract
		}
		if d.Kind == declFunction {
			for i := range n.NamedChildCount() {
				if c, ok := n.NamedChild(i); ok && w.kind(c) == "parameter" {
					d.Params++
				}
			}
		}
		w.h.Decls = append(w.h.Decls, d)
		switch d.Kind {
		case declContract, declAbstract, declInterface, declLibrary:
			w.contract(n, d)
		case declStruct, declEnum, declValueType, declError, declEvent:
			w.typeFact(n, "", d)
		case declFunction:
			w.funcFact(n, "")
		case declConstant:
			v := w.stateVar(n)
			v.Space = spaceConstant
			w.h.Consts = append(w.h.Consts, v)
		}
	}
}

// hasToken reports an anonymous child token of n.
func (w *walker) hasToken(n treesitter.Node, tok string) bool {
	for i := range n.ChildCount() {
		if c, ok := n.Child(i); ok && !c.IsNamed() && w.kind(c) == tok {
			return true
		}
	}
	return false
}

// pragma reads `pragma solidity <range>;` or `pragma <name> <value>;`.
func (w *walker) pragma(n treesitter.Node) {
	p := pragmaFact{Start: n.Start(), End: n.End(), Line: w.line(n.Start())}
	for i := range n.NamedChildCount() {
		c, ok := n.NamedChild(i)
		if !ok {
			continue
		}
		switch w.kind(c) {
		case "solidity_pragma_token":
			p.Key = "solidity"
			p.Value = strings.Join(strings.Fields(strings.TrimPrefix(strings.TrimSpace(w.text(c)), "solidity")), " ")
		case "any_pragma_token":
			for j := range c.NamedChildCount() {
				x, ok := c.NamedChild(j)
				if !ok {
					continue
				}
				switch w.kind(x) {
				case "identifier":
					p.Key = w.text(x)
				case "pragma_value":
					p.Value = strings.TrimSpace(w.text(x))
				}
			}
		}
	}
	if p.Key == "" {
		return // a syntax gap stands in its place
	}
	w.h.Pragmas = append(w.h.Pragmas, p)
}

// importDirective reads an import in one of its four forms; a form solc refuses (`import A from "f"`, `import *
// from "f"`) or a path with an escape is recorded unread and imports nothing.
func (w *walker) importDirective(n treesitter.Node) {
	x := importFact{Start: n.Start(), End: n.End(), Line: w.line(n.Start())}
	star, brace, unread := false, false, ""
	c := w.t.Walk(n)
	defer c.Close()
	for ok := c.FirstChild(); ok; ok = c.NextSibling() {
		ch, field := c.Node(), c.Field()
		if !ch.IsNamed() {
			switch w.kind(ch) {
			case "*":
				star = true
			case "{":
				brace = true
			}
			continue
		}
		w.countAll(ch, true)
		switch field {
		case w.f.source:
			spec, ok := unquote(w.text(ch))
			if !ok {
				unread = "an escape in the import path " + w.text(ch)
			}
			x.Spec = spec
		case w.f.importName:
			x.Members = append(x.Members, memberFact{Name: w.text(ch)})
		case w.f.alias:
			if len(x.Members) > 0 && !star {
				x.Members[len(x.Members)-1].Alias = w.text(ch)
			} else {
				x.Alias = w.text(ch)
			}
		}
	}
	switch {
	case brace:
		x.Form = formMembers
	case len(x.Members) > 0:
		unread = "import " + x.Members[0].Name + " from …: solc refuses a member import without braces"
	case star && x.Alias == "":
		unread = "import * from …: solc refuses a wildcard import without an alias"
	case star || x.Alias != "":
		x.Form = formAlias
	default:
		x.Form = formWhole
	}
	switch {
	case unread != "":
		w.h.Rows[rImport]++
		w.h.Unread = append(w.h.Unread, fmt.Sprintf("line %d: %s", x.Line, unread))
		return
	case x.Spec == "":
		w.h.Rows[rImport]++
		return // a syntax gap stands in its place
	case x.Form == formWhole:
		w.h.Rows[rImportWhole]++
	case x.Form == formAlias:
		w.h.Rows[rImportAliased]++
	default:
		w.h.Rows[rImport]++
	}
	w.h.Imports = append(w.h.Imports, x)
}

// using records a file-level `using … for T global;` (a scoped using at file level binds nothing importers see).
func (w *walker) using(n treesitter.Node) {
	if !w.hasToken(n, "global") {
		return
	}
	t, ok := n.Field(w.f.source)
	if !ok {
		return
	}
	w.h.Usings = append(w.h.Usings, usingGlobal{Type: w.text(t), Text: w.text(n), Line: w.line(n.Start())})
}

// unquote removes a string literal's quotes; a path holding an escape is reported unreadable (import paths are
// plain).
func unquote(s string) (string, bool) {
	if len(s) < 2 || (s[0] != '"' && s[0] != '\'') || s[len(s)-1] != s[0] {
		return "", false
	}
	inner := s[1 : len(s)-1]
	return inner, !strings.Contains(inner, `\`)
}

// countAll counts every named node under n on its kind row: as translated (done) or as pending its row's stage.
func (w *walker) countAll(n treesitter.Node, done bool) {
	c := w.t.Walk(n)
	defer c.Close()
	for {
		x := c.Node()
		descend := true
		switch {
		case x.IsError() || x.IsMissing():
			descend = false
		case x.IsNamed():
			if row, ok := w.rowOf[x.Kind()]; ok {
				if done || row == rComment {
					w.h.Rows[row]++
				} else {
					w.h.Pending[row]++
				}
			}
		}
		if descend && c.FirstChild() {
			continue
		}
		for !c.NextSibling() {
			if !c.Parent() { // a cursor never leaves the node it was made on
				return
			}
		}
	}
}
