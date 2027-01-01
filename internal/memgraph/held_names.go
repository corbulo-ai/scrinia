package memgraph

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Name predicates (a node predicate's "name" field matches the
// names the held graph holds — exactly, by prefix, by substring or by a Go RE2 regular expression, each optionally
// case-folded. They are allowed in any query. A node a name predicate decided carries basis "name" in the answer
// (Result.ByName, query.BasisName): its place in the answer rests on a name, not on a typed fact.
//
// Each name a predicate reads is one held attribute's keys (the one implementation of that name: held_n1.go,
// held_n7.go), narrowed to the kinds the name belongs to:
//   - decl: a repository declaration's identity key ("pkg.Name": a field or a package variable), or an external
//     declaration's a link row names (its package, receiver and name: a library variable read, py:ssl.CERT_NONE);
//   - field: a field declaration's identity key ("pkg.T.f" as the directory names it); on a value whose op reads,
//     writes or takes the address of a field, the member name its op names (the field attribute: "f");
//   - callable: a callable's identity key ("pkg.T.f"; an external callee's package and name); on a node of a
//     callable's range, its callable's (owner_attrs.go);
//   - local: the name of the local a value's op defines or reads;
//   - literal: the text or number a literal of the source is;
//   - callee: a call value's callees' identity keys (any one matching holds);
//   - path: the repository-relative file path of a file node, a callable or a node of a callable's range.
//
// The key matched is the name the Section shows for a callable, declaration or file node, so what a reader sees is
// what a name predicate tests.

// NamePred is one name predicate: the name it reads (Of), how it matches Text, and whether case is folded. A regular
// expression is compiled once, when the query is decoded.
type NamePred struct {
	Of    string
	Match NameMatch
	Text  string
	Fold  bool
	src   *nameSource
	lower string         // Text lower-cased (Fold, prefix and substring)
	re    *regexp.Regexp // MatchRegex: compiled at decode
	need  []string       // MatchRegex: texts one of which a key it matches holds (requiredTexts); nil: none known
	open  *openCallees   // Of callee: what an open call may run (open_callee.go); nil: anything
}

// NameMatch is how a name predicate compares a held name with its text.
type NameMatch uint8

// The matches. The zero value is no match: a predicate states one.
const (
	MatchInvalid NameMatch = iota
	MatchExact
	MatchPrefix
	MatchSubstring
	MatchRegex
)

var nameMatchVocab = map[string]NameMatch{"exact": MatchExact, "prefix": MatchPrefix, "substring": MatchSubstring, "regex": MatchRegex}

// nameSource is a name a predicate may read: the held attribute whose keys it is, the kinds carrying it, and (Has)
// which nodes of those kinds hold it.
type nameSource struct {
	attr     string
	carriers kindSet
	has      func(gr *Graph, n uint32) bool
	// fromOwner are the kinds that hold the name of their owner callable (owner_attrs.go).
	fromOwner kindSet
	// also is the name read on the kinds this source does not carry: a value's field is the member its op names.
	also *nameSource
}

var nameSources = map[string]*nameSource{
	"decl":     {attr: "decl", carriers: kinds(KindDecl)},
	"field":    {attr: "decl", carriers: kinds(KindDecl), has: isFieldDecl, also: &nameSource{attr: "field", carriers: valueK}},
	"callable": {attr: "decl", carriers: kinds(KindCallable), fromOwner: ownedK},
	"local":    {attr: "local", carriers: kinds(KindValue)},
	"callee":   {attr: "callee", carriers: kinds(KindValue)},
	"literal":  {attr: "lit", carriers: kinds(KindValue, KindPred)},
	// value is the literal value a declaration states (variables.go)
	"value": {attr: "declValue", carriers: kinds(KindDecl)},
	// opType is a value's stored type key (a named type's symbol key, a pointer's "*" and its element's: held_n2.go
	// typeKey); a value whose type has no key has none
	"opType": {attr: "opType", carriers: kinds(KindValue)},
	// variable is a field or a package variable of the repository: a declaration whose stored row is a field's or a
	// variable's and that is no constant
	"variable": {attr: "decl", carriers: kinds(KindDecl), has: isVariableDecl},
	// type is a type declaration of the repository (typedecls.go)
	"type": {attr: "decl", carriers: kinds(KindDecl), has: func(gr *Graph, n uint32) bool { return gr.isTypeDecl(n) }},
	"path": {attr: "path", carriers: kinds(KindFile, KindCallable, KindDecl), fromOwner: ownedK},
	// import is what a file imports, as its attribute imports has it (imports.go)
	"import": {attr: "imports", carriers: kinds(KindFile)},
	// route is a registration's path: its full path where mounts join it, else the path it registers
	"route": {attr: "fullPath", carriers: kinds(KindWiring), has: (*Graph).hasFullPath,
		also: &nameSource{attr: "entryPath", carriers: kinds(KindWiring), also: &nameSource{attr: "instPath", carriers: valueK}}},
	// ownRoute is the path a call registers a route at with a router of the program's own (own_routes.go)
	"ownRoute": {attr: "ownRoutePath", carriers: kinds(KindValue, KindCallable, KindDecl)},
}

// allCarriers are the kinds a predicate on the name may name.
func (s *nameSource) allCarriers() kindSet {
	c := s.carriers | s.fromOwner
	if s.also != nil {
		c |= s.also.allCarriers()
	}
	return c
}

// at is the source whose held attribute holds node n's names and the node they are read at (n, or its owner); ok
// false: n holds no name of s.
func (s *nameSource) at(gr *Graph, n uint32) (src *nameSource, m uint32, ok bool) {
	if m, ok := gr.carrierAt(s.carriers, s.fromOwner, n); ok && (s.has == nil || s.has(gr, m)) {
		return s, m, true
	}
	if s.also != nil {
		return s.also.at(gr, n)
	}
	return nil, 0, false
}

// isFieldDecl reports whether declaration node n is a field: a repository declaration that is no package variable
// and no constant (the Section's "field" kind, nodeid.go).
func isFieldDecl(gr *Graph, n uint32) bool {
	d, ok := gr.Decl(n)
	return ok && gr.Kinds[n] == KindDecl && d.Unit != model.NoIndex && d.Sub == 0 && gr.Flags[n]&(FlagGlobal|FlagConstant) == 0 && !gr.isTypeDecl(n)
}

// isVariableDecl reports whether declaration node n is a field, a package variable or a constant of the repository
// (variables.go's storage declarations).
func isVariableDecl(gr *Graph, n uint32) bool { return isStorageDecl(gr, n) }

type qNamePred struct {
	Of    string          `json:"of"`
	Match string          `json:"match"`
	Text  string          `json:"text"`
	Fold  bool            `json:"fold"`
	Open  json.RawMessage `json:"open,omitempty"`
}

// namePreds decodes a "name" field: one predicate object or a list of them (every one must hold).
func (s scope) namePreds(raw json.RawMessage) ([]NamePred, error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return nil, nil
	}
	var out []NamePred
	one := func(s scope, it json.RawMessage) error {
		it, s, err := s.obj(it)
		if err != nil {
			return err
		}
		p, err := s.namePred(it)
		if err != nil {
			return err
		}
		out = append(out, p)
		return nil
	}
	if t[0] == '{' {
		if err := one(s, t); err != nil {
			return nil, err
		}
		return out, nil
	}
	if err := s.each(t, one); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, s.errf("name: an empty list holds for every node; leave the field out")
	}
	return out, nil
}

func (s scope) namePred(raw json.RawMessage) (NamePred, error) {
	var q qNamePred
	if err := strict(raw, &q); err != nil {
		return NamePred{}, s.errf("name: {of, match, text, fold} expected: %v", err)
	}
	src, ok := nameSources[q.Of]
	if !ok {
		return NamePred{}, s.errf("name.of: %q is no held name (decl, field, callable, local, callee, path, route)", q.Of)
	}
	m, ok := nameMatchVocab[q.Match]
	if !ok {
		return NamePred{}, s.errf("name.match: %q is not exact, prefix, substring or regex", q.Match)
	}
	if q.Text == "" {
		return NamePred{}, s.errf("name.text: an empty text; leave the field out")
	}
	open, err := s.openCallees(q.Open)
	if err != nil {
		return NamePred{}, err
	}
	if open != nil && q.Of != "callee" {
		return NamePred{}, s.errf("name.open: %s is not the name of a call's callee", q.Of)
	}
	p := NamePred{Of: q.Of, Match: m, Text: q.Text, Fold: q.Fold, src: src, lower: strings.ToLower(q.Text), open: open}
	if m == MatchRegex {
		pat := q.Text
		if q.Fold {
			pat = "(?i)" + pat
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return NamePred{}, s.errf("name.text: %q is no RE2 regular expression: %v", q.Text, err)
		}
		p.re = re
		if tree, err := syntax.Parse(pat, syntax.Perl); err == nil {
			p.need = requiredTexts(tree)
		}
	}
	return p, nil
}

// mayMatch reports whether held name k holds a text every match of p holds.
func (p *NamePred) mayMatch(k string) bool {
	return p.need == nil || slices.ContainsFunc(p.need, func(t string) bool { return strings.Contains(k, t) })
}

// matches reports whether held name k satisfies p.
func (p *NamePred) matches(k string) bool {
	switch p.Match {
	case MatchExact:
		if p.Fold {
			return strings.EqualFold(k, p.Text)
		}
		return k == p.Text
	case MatchPrefix:
		if p.Fold {
			return strings.HasPrefix(strings.ToLower(k), p.lower)
		}
		return strings.HasPrefix(k, p.Text)
	case MatchSubstring:
		if p.Fold {
			return strings.Contains(strings.ToLower(k), p.lower)
		}
		return strings.Contains(k, p.Text)
	case MatchRegex:
		return p.mayMatch(k) && p.re.MatchString(k)
	case MatchInvalid:
	}
	panic(fmt.Sprintf("memgraph: name predicate with match %d", p.Match)) // decoding admits none other
}

// holdsName reports whether node n holds a name of p's source that p matches.
func (gr *Graph) holdsName(p *NamePred, n uint32) bool {
	src, m, ok := p.src.at(gr, n)
	if !ok {
		return false
	}
	h := heldAttrs[src.attr]
	found := p.heldBy(gr, h, m)
	if f, body := gr.inlineOwner[m]; body && !found && m != n && src == nameSources["callable"] {
		// a node a modifier's body owns is inside the callable whose body it is (cflow_inline.go)
		found = p.heldBy(gr, h, f)
	}
	return found
}

// heldBy reports whether a key attribute h holds at node m matches p: its one key read directly when it holds one
// (Key), never through a visit closure allocated per node.
func (p *NamePred) heldBy(gr *Graph, h *heldAttr, m uint32) bool {
	if h.Key != nil {
		k, ok := h.Key(gr, m)
		return ok && p.matches(k)
	}
	found := false
	h.names(gr, m, func(k string) {
		found = found || p.matches(k)
	})
	return found
}

// evalName is whether node n holds a name p matches, or why that is not decided: the names its attribute shows are an
// open set there (a call's callees not all stored: the callee it calls may match), as evalAttr reads an open set.
func (gr *Graph) evalName(p *NamePred, n uint32) (bool, *undecided) {
	var open *undecided
	hides := false
	if src, m, ok := p.src.at(gr, n); ok {
		if h := heldAttrs[src.attr]; h.Open != nil {
			open, hides = h.Open(gr, m, nil), h.OpenHides
		}
	}
	if open != nil && hides {
		return false, open
	}
	if gr.holdsName(p, n) {
		return true, nil
	}
	if open != nil && p.open != nil {
		open = p.open.decide(n, open)
	}
	return false, open
}

// namesKinds narrows kinds ks to those carrying every name p reads (predKinds), adding to bad each name no kind of ks
// carries.
func namesKinds(p *NodePred, ks kindSet, bad []string) (narrowed kindSet, why []string) {
	for i := range p.Names {
		c := p.Names[i].src.allCarriers()
		if ks&c == 0 {
			bad = append(bad, fmt.Sprintf("name of %s (carried by %s) on %s", p.Names[i].Of, c, ks))
			continue
		}
		ks &= c
	}
	return ks, bad
}

// predByName reports whether p decides a node by a name anywhere inside it: its own name fields, an edge shape's
// target, its negation, its sub-query, or an in predicate joining on a name.
func predByName(p *NodePred) bool {
	if len(p.Names) > 0 || (p.Not != nil && p.Not.ByName) || (p.Sub != nil && p.Sub.Query.ByName) || (p.In != nil && p.In.byName()) {
		return true
	}
	for _, l := range [][]HasEdge{p.Has, p.HasNot, p.DefHasNot, p.DefHas} {
		for i := range l {
			if l[i].To.ByName {
				return true
			}
		}
	}
	return false
}

// descByName reports whether any node predicate of d (or a sub-query it narrows by) reads a name.
func descByName(d *Desc) bool {
	preds := []*NodePred{&d.StartWhen, &d.OtherwiseWhen}
	for i := range d.Rules {
		ru := &d.Rules[i]
		preds = append(preds, &ru.From, &ru.To)
		if ru.Edge.Narrow != nil && ru.Edge.Narrow.ByName {
			return true
		}
	}
	for i := range d.Ends {
		preds = append(preds, &d.Ends[i].When)
	}
	for i := range d.Breaks {
		preds = append(preds, &d.Breaks[i].When)
		for j := range d.Breaks[i].Candidates {
			preds = append(preds, &d.Breaks[i].Candidates[j].To)
		}
	}
	for _, p := range preds {
		if p.ByName {
			return true
		}
	}
	return false
}

// hasFullPath reports whether wiring node n holds a full path: mounts join it and the join states one.
func (gr *Graph) hasFullPath(n uint32) bool {
	if x, ok := gr.wiringItem(n); ok && gr.wiringJoins(n) {
		return len(gr.wiring.full[x].texts) > 0
	}
	return false
}
