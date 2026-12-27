package datadoc

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// ErrTwoRules is the failure of a file where two document-kind rules claim one key.
var ErrTwoRules = errors.New("two document-kind rules claim one key")

// Apply turns the documents of one file into data entries: the rules of its format matching its path (and each
// document's declared kind) give their keys roles and cells; every scalar no rule claims is a data
// key (KeyData). Two rules claiming one key fail the file.
func (b *Builder) Apply(docs []lang.DataDoc, rules []*catalog.DocRule) error {
	var applying []*catalog.DocRule
	for _, r := range rules {
		if r.MatchesPath(b.path) {
			applying = append(applying, r)
		}
	}
	for di, d := range docs {
		scope := uint32(0)
		if len(docs) > 1 {
			scope = b.Scope(model.DataScopeDocument, 0, strconv.Itoa(di), 0, d.Site)
		}
		a := &applier{b: b, claimed: map[*lang.DataNode]bool{}, scopes: map[scopeKey]uint32{}}
		if err := a.document(d.Root, "", scope, applying); err != nil {
			return err
		}
		a.settle()
		a.defaults()
		a.flush()
	}
	return nil
}

type scopeKey struct {
	n    *lang.DataNode
	kind model.ScopeKind
}

// applier applies the rules to one document: entries are gathered, then added in file order.
type applier struct {
	b       *Builder
	claimed map[*lang.DataNode]bool
	scopes  map[scopeKey]uint32
	out     []entry
	unsaid  []entry         // the documented default of each property a scope may leave out (defaults)
	set     map[string]bool // the keys of a document whose values are not stored (kept)
}

// document applies the rules to the document root, at path at of its file ("" for a whole document), and adds the
// data keys left. The elements of a rule's Items list are documents of their own.
func (a *applier) document(root *lang.DataNode, at string, scope uint32, rules []*catalog.DocRule) error {
	member := func(name string) (string, bool) {
		m, ok := root.Member(name)
		if !ok || m.Kind != lang.DataScalar {
			return "", false
		}
		return m.Text, true
	}
	record := false                  // a tool's record of deployed contracts: only what its rule reads is stored
	var read map[*lang.DataNode]bool // of a withheld document, the scalars its rules read
	for _, r := range rules {
		if !r.MatchesDoc(member) || !states(root, r.Match.States) {
			continue
		}
		if r.Interp == catalog.InterpActions {
			asValues(root)
		}
		if r.Withheld {
			if read == nil {
				read = map[*lang.DataNode]bool{}
			}
			a.set = map[string]bool{}
			for _, m := range root.Members {
				a.set[m.Key] = true
			}
			for _, p := range r.Reads() {
				if m, ok := memberAt(root, p); ok {
					read[m] = true
				}
			}
		}
		if r.Deployed != nil {
			record = true
			if err := a.deployed(r, root, scope); err != nil {
				return err
			}
		}
		for ei := range r.Entries {
			if err := a.entry(r, &r.Entries[ei], root, scope); err != nil {
				return err
			}
		}
		if len(r.Items) == 0 {
			continue
		}
		list, ok := memberAt(root, r.Items)
		if !ok || list.Kind != lang.DataList {
			continue
		}
		for i, m := range list.Members {
			if m.Kind != lang.DataMap {
				continue
			}
			if err := a.claim(m); err != nil {
				return err
			}
			p := join(at, strings.Join(r.Items, ".")) + "[" + strconv.Itoa(i) + "]"
			if err := a.document(m, p, a.b.Scope(model.DataScopeDocument, scope, strconv.Itoa(i), 0, m.Site), rules); err != nil {
				return err
			}
		}
	}
	if !record {
		a.dataKeys(root, at, scope, read)
	}
	return nil
}

// asValues gives each plain scalar at or below n the text its value has for the tool.
func asValues(n *lang.DataNode) {
	if n.Kind == lang.DataScalar && n.Plain {
		n.Text = catalog.PlainValue(n.Text)
	}
	for _, m := range n.Members {
		asValues(m)
	}
}

// join is the path of member key of the map at path at.
func join(at, key string) string {
	if at == "" {
		return key
	}
	return at + "." + key
}

func (a *applier) claim(n *lang.DataNode) error {
	if a.claimed[n] {
		return fmt.Errorf("%w: %s at byte %d", ErrTwoRules, n.Key, n.Site.Start)
	}
	a.claimed[n] = true
	return nil
}

// entry applies one entry form of rule r below root.
func (a *applier) entry(r *catalog.DocRule, e *catalog.DocEntry, root *lang.DataNode, docScope uint32) error {
	var walk func(n *lang.DataNode, depth int, scope uint32, last bool) error // last: n is the last its segment reaches
	object := ""
	if len(e.ObjectField) > 0 {
		m, ok := memberAt(root, e.ObjectField)
		if !ok || m.Kind != lang.DataScalar {
			return nil // an object with no name of its own (generateName): nothing can refer to its keys
		}
		object = e.Prefix + m.Text + "/"
	}
	opened := catalog.DocRoot // the depth of the innermost scope the path opens
	for _, s := range e.Scopes {
		opened = max(opened, s.Depth)
	}
	walk = func(n *lang.DataNode, depth int, scope uint32, last bool) error {
		for _, s := range e.Scopes {
			if s.Depth == depth-1 {
				scope = a.scope(n, s, scope, last)
			}
		}
		if e.Default != "" && depth-1 == opened {
			key := cmp.Or(e.DefaultKey, e.At[len(e.At)-1])
			a.unsaid = append(a.unsaid, entry{Scope: scope, Path: key, Key: key, Role: e.Role, Value: model.ValueDefault,
				Lit: a.b.Lit(e.Default), Site: n.Site, Rule: r.RuleRef()})
		}
		if depth == len(e.At) {
			return a.keys(r, e, n, object, scope)
		}
		seg := e.At[depth]
		switch {
		case seg == "*" && n.Kind == lang.DataMap, seg == "[]" && n.Kind == lang.DataList:
			for i, m := range n.Members {
				if err := walk(m, depth+1, scope, i == len(n.Members)-1); err != nil {
					return err
				}
			}
		case n.Kind == lang.DataMap:
			if m, ok := n.Member(seg); ok {
				return walk(m, depth+1, scope, true)
			}
		}
		return nil
	}
	return walk(root, 0, docScope, true)
}

// scope returns the scope node n opens under parent; last says that n is the last node of its path segment.
func (a *applier) scope(n *lang.DataNode, s catalog.DocScope, parent uint32, last bool) uint32 {
	k := scopeKey{n, s.Kind}
	if ix, ok := a.scopes[k]; ok {
		return ix
	}
	name := n.Key
	if len(s.NameField) > 0 {
		name = ""
		if m, ok := memberAt(n, s.NameField); ok && m.Kind == lang.DataScalar {
			name = m.Text
		}
	}
	flags := model.ScopeFlags(0)
	if s.Last && last {
		flags = model.ScopeLast
	}
	if s.Changes {
		flags |= model.ScopeChanges
	}
	ix := a.b.Scope(s.Kind, parent, name, flags, n.Site)
	a.scopes[k] = ix
	return ix
}

// states reports whether the document root states one of texts; every document does when there are none.
func states(root *lang.DataNode, texts []catalog.DocText) bool {
	for _, t := range texts {
		if holds(root, t.At, t.Words) {
			return true
		}
	}
	return len(texts) == 0
}

// holds reports whether a text at path at below n has one of words.
func holds(n *lang.DataNode, at, words []string) bool {
	if n.Kind == lang.DataScalar {
		return len(at) == 0 && slices.ContainsFunc(strings.Fields(n.Text), func(w string) bool { return slices.Contains(words, w) })
	}
	if n.Kind == lang.DataMap && len(at) == 0 {
		return false
	}
	return slices.ContainsFunc(n.Members, func(m *lang.DataNode) bool {
		if n.Kind == lang.DataList {
			return holds(m, at, words)
		}
		return (at[0] == "*" || at[0] == m.Key) && holds(m, at[1:], words)
	})
}

// memberAt is the node at a member path below n.
func memberAt(n *lang.DataNode, at []string) (*lang.DataNode, bool) {
	for _, seg := range at {
		m, ok := n.Member(seg)
		if !ok {
			return nil, false
		}
		n = m
	}
	return n, true
}

// keys turns the keys of node n (reached by entry form e) into entries; object is put before the key of a named
// object's own key ("" for any other).
func (a *applier) keys(r *catalog.DocRule, e *catalog.DocEntry, n *lang.DataNode, object string, scope uint32) error {
	example := r.IsExample(a.b.path)
	role := func(rl model.KeyRole, commented bool) model.KeyRole {
		if (example || commented) && rl == model.KeySets {
			return model.KeyDocuments
		}
		return rl
	}
	switch e.Form {
	case catalog.FormMember:
		if n.Kind != lang.DataMap {
			return nil
		}
		for _, m := range n.Members {
			if (m.Kind == lang.DataBare || m.Kind == lang.DataNull) && e.Bare != model.KeyInvalid {
				if err := a.claim(m); err != nil {
					return err
				}
				a.out = append(a.out, entry{Scope: scope, Path: m.Key, Key: m.Key, Role: role(e.Bare, m.Commented), Cell: e.Cell,
					Value: model.ValueNone, Lit: model.NoLit, Site: m.Site, Rule: r.RuleRef(), stated: n.Site.Start})
				continue
			}
			if m.Kind != lang.DataScalar && m.Kind != lang.DataNull {
				continue
			}
			if err := a.claim(m); err != nil {
				return err
			}
			if err := a.valued(r, e, object+m.Key, m, role(e.Role, m.Commented), m.Site, scope); err != nil {
				return err
			}
			a.out[len(a.out)-1].stated = n.Site.Start
		}
	case catalog.FormElement:
		if n.Kind != lang.DataList {
			return nil
		}
		for _, m := range n.Members {
			if m.Kind != lang.DataScalar {
				continue
			}
			if err := a.claim(m); err != nil {
				return err
			}
			k, v, set := strings.Cut(m.Text, "=")
			if !set {
				a.out = append(a.out, entry{Scope: scope, Path: k, Key: k, Role: role(e.Bare, m.Commented), Cell: e.Cell,
					Value: model.ValueNone, Lit: model.NoLit, Site: m.Site, Rule: r.RuleRef()})
				continue
			}
			if err := a.valued(r, e, k, &lang.DataNode{Kind: lang.DataScalar, Text: v, Quote: m.Quote, Site: m.Site}, role(e.Role, m.Commented), m.Site, scope); err != nil {
				return err
			}
		}
	case catalog.FormItem:
		if n.Kind != lang.DataList {
			return nil
		}
		for _, item := range n.Members {
			if err := a.item(r, e, item, scope); err != nil {
				return err
			}
		}
	case catalog.FormScalar:
		names := []*lang.DataNode{n}
		if n.Kind == lang.DataList {
			names = n.Members
		}
		for _, m := range names {
			if m.Kind != lang.DataScalar {
				continue
			}
			if err := a.claim(m); err != nil {
				return err
			}
			a.out = append(a.out, entry{Scope: scope, Path: m.Text, Role: e.Role, Value: model.ValueNone, Lit: model.NoLit,
				Refs: []ref{{Cell: e.Cell, Name: e.Prefix + m.Text, Scope: scope}}, Site: m.Site, Rule: r.RuleRef()})
		}
	case catalog.FormValue:
		if e.ScalarOnly && n.Kind != lang.DataScalar {
			return nil
		}
		return a.property(r, e, n, n.Key, scope)
	case catalog.FormNames:
		return a.names(r, e, n, scope)
	case catalog.FormEvents:
		return a.events(r, e, n, scope)
	case catalog.FormCommand:
		return a.makes(r, e, n, scope)
	case catalog.FormBrings:
		return a.brings(r, e, n, scope)
	case catalog.FormMakefile:
		return a.makefile(r, n, scope)
	case catalog.FormScript:
		return a.script(r, n, scope)
	case catalog.DocFormInvalid:
	}
	return nil
}

// property adds the scalars at and below n, each a value of the property entry form e reads, with the path from the
// property on (at).
func (a *applier) property(r *catalog.DocRule, e *catalog.DocEntry, n *lang.DataNode, at string, scope uint32) error {
	switch n.Kind {
	case lang.DataMap, lang.DataList:
		if e.None && n.Kind == lang.DataMap && len(n.Members) == 0 {
			a.out = append(a.out, entry{Scope: scope, Path: at, Key: at, Role: e.Role, Value: model.ValueLiteral, Lit: a.b.Lit("{}"), Site: n.Site, Rule: r.RuleRef(), stated: n.Site.Start})
		}
		for i, m := range n.Members {
			p := at + "[" + strconv.Itoa(i) + "]"
			if n.Kind == lang.DataMap {
				p = join(at, m.Key)
			}
			if err := a.property(r, e, m, p, scope); err != nil {
				return err
			}
		}
	case lang.DataScalar:
		if err := a.claim(n); err != nil {
			return err
		}
		if at == "" { // an element the path itself reaches: the property is the last member it names
			for _, seg := range e.At {
				if seg != "[]" && seg != "*" {
					at = seg
				}
			}
		}
		if e.Expression {
			spec := entry{Scope: scope, Path: at, Key: at, Role: e.Role, Site: n.Site, Rule: r.RuleRef(), interp: r.Interp}
			var text string
			text, spec.Value, spec.Refs = condition(n.Text, scope)
			spec.Lit = a.b.Lit(text)
			a.out = append(a.out, spec)
		} else if err := a.valued(r, e, at, n, e.Role, n.Site, scope); err != nil {
			return err
		}
		a.out[len(a.out)-1].stated = n.Site.Start
	case lang.DataNull, lang.DataBare, lang.DataInvalid: // written with no value: the property is not stated
	}
	return nil
}

// names adds the names at n: the scalars of a list (or n itself), with no value, or the members of a map, each with the
// value its item states in the form's ValueField.
func (a *applier) names(r *catalog.DocRule, e *catalog.DocEntry, n *lang.DataNode, scope uint32) error {
	named := func(at *lang.DataNode, name string) entry {
		return entry{Scope: scope, Path: name, Key: name, Role: e.Role, Value: model.ValueNone, Lit: model.NoLit, Site: at.Site, Rule: r.RuleRef()}
	}
	switch n.Kind {
	case lang.DataScalar:
		if err := a.claim(n); err != nil {
			return err
		}
		if n.Text != "" {
			a.out = append(a.out, named(n, n.Text))
		}
	case lang.DataList:
		for _, m := range n.Members {
			if m.Kind != lang.DataScalar {
				continue
			}
			if err := a.names(r, e, m, scope); err != nil {
				return err
			}
		}
	case lang.DataMap:
		for _, m := range n.Members {
			if v, ok := m.Member(e.ValueField); ok && v.Kind == lang.DataScalar {
				if err := a.claim(v); err != nil {
					return err
				}
				if err := a.valued(r, e, m.Key, v, e.Role, m.Site, scope); err != nil {
					return err
				}
				continue
			}
			a.out = append(a.out, named(m, m.Key))
		}
	case lang.DataNull, lang.DataBare, lang.DataInvalid:
	}
	return nil
}

// events adds the names at n, as names does, a map's item once for each scalar at or below its members e.Filters.
func (a *applier) events(r *catalog.DocRule, e *catalog.DocEntry, n *lang.DataNode, scope uint32) error {
	if n.Kind != lang.DataMap {
		return a.names(r, e, n, scope)
	}
	for _, m := range n.Members {
		add := func(at *lang.DataNode, v model.DataValue, lit model.LitIx) {
			a.out = append(a.out, entry{Scope: scope, Path: m.Key, Key: m.Key, Role: e.Role, Value: v, Lit: lit, Site: at.Site, Rule: r.RuleRef()})
		}
		before := len(a.out)
		var filters func(name string, f *lang.DataNode) error
		filters = func(name string, f *lang.DataNode) error {
			if f.Kind == lang.DataScalar {
				add(f, model.ValueLiteral, a.b.Lit(name+": "+f.Text))
				return a.claim(f)
			}
			for _, x := range f.Members {
				if err := filters(name, x); err != nil {
					return err
				}
			}
			return nil
		}
		for _, name := range e.Filters {
			if f, ok := m.Member(name); ok {
				if err := filters(name, f); err != nil {
					return err
				}
			}
		}
		if len(a.out) == before {
			add(m, model.ValueNone, model.NoLit)
		}
		if m.Kind == lang.DataNull || m.Kind == lang.DataBare {
			if err := a.claim(m); err != nil {
				return err
			}
		}
	}
	return nil
}

// defaults adds the documented default of each property its scope does not state: a tool may let a property be written
// in more than one place, so it is unsaid only where no entry of the scope has its role.
func (a *applier) defaults() {
	type property struct {
		scope uint32
		role  model.KeyRole
	}
	said := map[property]bool{}
	for _, e := range a.out {
		said[property{e.Scope, e.Role}] = true
	}
	for _, e := range a.unsaid {
		if p := (property{e.Scope, e.Role}); !said[p] {
			said[p] = true
			a.out = append(a.out, e)
		}
	}
	a.unsaid = nil
}

// item is one item of a FormItem list: the key member, then a value or a reference form.
func (a *applier) item(r *catalog.DocRule, e *catalog.DocEntry, item *lang.DataNode, scope uint32) error {
	kn, ok := item.Member(e.KeyField)
	if !ok || kn.Kind != lang.DataScalar {
		return nil
	}
	if err := a.claim(kn); err != nil {
		return err
	}
	if v, ok := item.Member(e.ValueField); ok && e.ValueField != "" && (v.Kind == lang.DataScalar || v.Kind == lang.DataNull) {
		if err := a.claim(v); err != nil {
			return err
		}
		return a.valued(r, e, kn.Text, v, e.Role, item.Site, scope)
	}
	for _, rf := range e.Refs {
		n, ok := memberAt(item, rf.At)
		if !ok {
			continue
		}
		name, ok := n.Member(rf.NameField)
		if !ok || name.Kind != lang.DataScalar {
			continue
		}
		target := rf.Prefix + name.Text
		if key, ok := n.Member(rf.KeyField); ok && key.Kind == lang.DataScalar {
			target += "/" + key.Text
			a.claimed[key] = true
		}
		a.claimed[name] = true
		a.out = append(a.out, entry{Scope: scope, Path: kn.Text, Key: kn.Text, Role: e.Role, Cell: e.Cell, Value: model.ValueRef,
			Lit: model.NoLit, Refs: []ref{{Cell: rf.Cell, Name: target, Scope: scope}}, Site: item.Site, Rule: r.RuleRef()})
		return nil
	}
	a.out = append(a.out, entry{Scope: scope, Path: kn.Text, Key: kn.Text, Role: e.Role, Cell: e.Cell, Value: model.ValueOpen,
		Lit: a.b.Lit(textOf(item)), Site: item.Site, Rule: r.RuleRef()})
	return nil
}

// textOf is a node's members as key: value text, for an item whose value form no rule reads (kept as written).
func textOf(n *lang.DataNode) string {
	var parts []string
	for _, m := range n.Members {
		if m.Kind == lang.DataScalar {
			parts = append(parts, m.Key+": "+m.Text)
		} else {
			parts = append(parts, m.Key+": …")
		}
	}
	return strings.Join(parts, ", ")
}

// valued adds an entry with the value of scalar v.
func (a *applier) valued(r *catalog.DocRule, e *catalog.DocEntry, key string, v *lang.DataNode, rl model.KeyRole, site model.Site, scope uint32) error {
	spec := entry{Scope: scope, Path: key, Key: key, Role: rl, Cell: e.Cell, Lit: model.NoLit, Site: site, Rule: r.RuleRef(), interp: r.Interp}
	if r.Withheld {
		spec.Value, spec.Refs = model.ValueWithheld, nil
		if r.Interp == catalog.InterpShell {
			spec.Value, spec.Refs = a.kept(v, scope)
		}
		if spec.Value == model.ValueLiteral {
			spec.Lit = a.b.Lit("")
		}
		a.out = append(a.out, spec)
		return nil
	}
	if v.Kind == lang.DataNull {
		spec.Value, spec.Lit = model.ValueLiteral, a.b.Lit("")
		a.out = append(a.out, spec)
		return nil
	}
	val, refs, err := value(v.Text, v.Quote, r.Interp, scope)
	if err != nil {
		return fmt.Errorf("%s at byte %d: %w", key, v.Site.Start, err)
	}
	spec.Value, spec.Refs = val, refs
	if val != model.ValueRef {
		spec.Lit = a.b.Lit(v.Text)
	}
	a.out = append(a.out, spec)
	return nil
}

// kept is what is stored of scalar v, whose text is not: that it is empty (ValueLiteral), that it is one reference and nothing else
// (ValueRef), or that a text is stated (ValueWithheld), with the variables it names. A name in braces is a reference; one without
// them, beside other text, may be the end of a password (pa$sword), and is one only where the document sets a variable of the name.
func (a *applier) kept(v *lang.DataNode, scope uint32) (model.DataValue, []ref) {
	if v.Text == "" {
		return model.ValueLiteral, nil
	}
	if v.Quote == lang.QuoteSingle {
		return model.ValueWithheld, nil
	}
	names, whole := namesIn(v.Text, func(name string) bool { return a.set[name] })
	var refs []ref
	for _, n := range names {
		refs = append(refs, ref{Cell: model.CellEnv, Name: n, Scope: scope})
	}
	if whole {
		return model.ValueRef, refs
	}
	return model.ValueWithheld, refs
}

// settle gives each reference of a build file's value the cell it names (catalog.InterpDocker): the build argument,
// when the stage declares one before the value's instruction and sets no variable of the name before it.
func (a *applier) settle() {
	type name struct {
		scope uint32
		key   string
	}
	first := map[model.CellKind]map[name]uint32{model.CellEnv: {}, model.CellBuildArg: {}} // the first instruction stating it
	for _, e := range a.out {
		if at, ok := first[e.Cell]; ok {
			k := name{e.Scope, e.Key}
			if was, seen := at[k]; !seen || e.stated < was {
				at[k] = e.stated
			}
		}
	}
	for i := range a.out {
		e := &a.out[i]
		if e.interp != catalog.InterpDocker {
			continue
		}
		if e.Role == model.KeyRunImage { // the image a stage starts from is named before the stage is: by the file's own arguments
			for j := range e.Refs {
				e.Refs[j].Cell, e.Refs[j].Scope = model.CellBuildArg, 0
			}
			continue
		}
		before := func(c model.CellKind, n string) bool {
			at, ok := first[c][name{e.Scope, n}]
			return ok && at < e.stated
		}
		for j := range e.Refs {
			if n := e.Refs[j].Name; before(model.CellBuildArg, n) && !before(model.CellEnv, n) {
				e.Refs[j].Cell = model.CellBuildArg
			}
		}
	}
}

// flush adds the gathered entries in file order.
func (a *applier) flush() {
	sort.SliceStable(a.out, func(i, j int) bool { return a.out[i].Site.Start < a.out[j].Site.Start })
	for _, e := range a.out {
		a.b.Entry(e)
	}
	a.out = nil
}

// dataKeys adds every scalar below n no rule claimed as a data key: its path of map keys joined by "." and list
// positions as [i]. Of a withheld document (read not nil) only the scalars in read keep their text.
func (a *applier) dataKeys(n *lang.DataNode, at string, scope uint32, read map[*lang.DataNode]bool) {
	switch n.Kind {
	case lang.DataMap, lang.DataList:
		for i, m := range n.Members {
			if a.claimed[m] {
				continue
			}
			p := at + "[" + strconv.Itoa(i) + "]"
			if n.Kind == lang.DataMap {
				p = join(at, m.Key)
			}
			a.dataKeys(m, p, scope, read)
		}
	case lang.DataScalar, lang.DataNull:
		if a.claimed[n] || at == "" || n.Commented {
			return
		}
		if read != nil && !read[n] {
			a.out = append(a.out, entry{Scope: scope, Path: at, Key: at, Role: model.KeyData, Value: model.ValueWithheld, Lit: model.NoLit, Site: n.Site})
			return
		}
		lit := a.b.Lit(n.Text)
		a.out = append(a.out, entry{Scope: scope, Path: at, Key: at, Role: model.KeyData, Value: model.ValueLiteral, Lit: lit, Site: n.Site})
	case lang.DataBare:
		if !a.claimed[n] && at != "" {
			a.out = append(a.out, entry{Scope: scope, Path: at, Key: at, Role: model.KeyData, Value: model.ValueNone, Lit: model.NoLit, Site: n.Site})
		}
	case lang.DataInvalid:
	}
}
