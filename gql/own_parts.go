package gql

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// ownParts answers Query.ownParts. A library asks for a part by an interface or a base class and has a default of its own for most. Where
// the repository has a version of such a part, a type of the library that holds one may still have the default: nothing fails then, and two
// halves of a program follow two rules. The answer is a join over what is stored:
//
//   - the types of libraries that a type of the repository's own code implements or inherits (link, implements);
//   - the fields of library types that hold one of them, in a pointer or a collection too (type-held), and the types they are fields of;
//   - the library types that the repository gives such a part somewhere, though no field of theirs is known (a private member of a
//     TypeScript class is not declared with a type);
//   - where the repository makes an object of such a type: a construction, or a call of a library function that is no method and returns it;
//   - where it gives such an object a part: a write of the field, an argument whose type is the part's or the repository's version, to what
//     makes the object or to a method of it.
//
// An object is one where it is made: a method's receiver has the objects its origins end at. What makes an object may be given a part by a
// value of an interface that has another name, which the part's type may satisfy too, or in settings that have a field for it or are functions, and a
// function may return an object that it was handed in a value of a type that is not declared here: then it is not known. Settings that lie
// in other settings are not seen. What only tests run is left out.
func (e *Engine) ownParts(ctx context.Context, a map[string]any) (any, error) {
	j := &partJoin{e: e, holders: map[string][]partField{}, own: map[string]bool{}, asked: map[string]*ownPart{}}
	if err := j.parts(ctx); err != nil {
		return nil, err
	}
	if err := j.uses(ctx); err != nil {
		return nil, err
	}
	rows := j.rows(a)
	o := newObj("OwnPartList")
	o.vals["total"], o.vals["complete"], o.vals["gaps"] = len(rows), true, []*obj{}
	if err := j.gaps(ctx, o); err != nil {
		return nil, err
	}
	o.lazy["rows"] = func(_ context.Context, c call) (any, error) { return pageRows(c.args, rows, j.row) }
	return o, nil
}

// ownPart is a type of a library that the repository has its own versions of.
type ownPart struct {
	part *query.Node
	ours []*query.Node
	// types are the names of the types a value of the part has: the library's and the repository's
	types map[string]bool
}

// partField is a library's type that holds a part, by a field or by what it is given.
type partField struct {
	holder *query.Node
	field  *query.Node // nil where it is known by what it is given alone
	part   *ownPart
	// the objects of the type the repository makes, by the handle of the operation, and what is known of each
	made map[string]*madeObject
	// written: the repository writes the field somewhere
	written bool
	// beside are the names of the types of all fields beside it: an argument of one of them is for that field
	beside map[string]bool
}

// madeObject is where an object is made that holds a part.
type madeObject struct {
	at           *query.Node
	given, maybe bool
}

type partJoin struct {
	e       *Engine
	own     map[string]bool // the files of the repository's own code
	asked   map[string]*ownPart
	holders map[string][]partField // by the name of the type that holds them
	kinds   map[string]string      // the kind of each type that is declared here, by its name
}

func (j *partJoin) find(ctx context.Context, kind string, w when) ([]*query.Node, error) {
	s, err := findStep([]string{kind}, w)
	if err != nil {
		return nil, err
	}
	got, err := j.e.rn.run(ctx, recipe{s})
	if err != nil {
		return nil, fmt.Errorf("gql: the parts of libraries that the repository has its own of: %w", err)
	}
	return wrap(got).results(), nil
}

// related are the declarations that rules lead to from the declaration of handle h.
func (j *partJoin) related(ctx context.Context, h string, rules ...typeRule) ([]*query.Node, error) {
	r, err := relationRecipe(h, rules, false)
	if err != nil {
		return nil, err
	}
	got, err := j.e.rn.run(ctx, r)
	if err != nil {
		return nil, fmt.Errorf("gql: what a type is used by: %w", err)
	}
	return wrap(got).results(), nil
}

// parts finds the parts and the fields that hold them.
func (j *partJoin) parts(ctx context.Context) error {
	files, err := j.find(ctx, "file", when{"fileClass": []string{"Source"}, "codeOrigin": []string{"Repository"}})
	if err != nil {
		return err
	}
	for _, f := range files {
		j.own[f.File] = true
	}
	var kinds []string
	for _, k := range j.e.schema.Types["TypeKind"].EnumValues {
		kinds = append(kinds, k.Name)
	}
	declared, err := j.find(ctx, "decl", when{"typeKind": kinds})
	if err != nil {
		return err
	}
	j.kinds = map[string]string{}
	for _, n := range declared {
		j.kinds[typeName(n.Name)] = attr(n, "typeKind")
	}
	decl := []string{"decl"}
	below := []typeRule{{family: "link", adj: "in", edges: []string{"TInherits", "TImplements"}, to: decl}, {family: "implements", adj: "in", to: decl}}
	for _, r := range below {
		has := map[string]any{"family": r.family, "adj": r.adj, "to": map[string]any{"kinds": r.to}}
		if len(r.edges) > 0 {
			has["edge"] = map[string]any{"kinds": r.edges}
		}
		found, err := j.find(ctx, "decl", when{"name": nameOf("path", "^"+libraryPlaces), "has": []any{has}})
		if err != nil {
			return err
		}
		for _, n := range found {
			if j.asked[n.Handle] != nil {
				continue
			}
			p := &ownPart{part: n, types: map[string]bool{typeName(n.Name): true}}
			j.asked[n.Handle] = p
			subs, err := j.related(ctx, n.Handle, below...)
			if err != nil {
				return err
			}
			for _, s := range subs {
				if !j.own[s.File] || p.types[typeName(s.Name)] {
					continue
				}
				tests, err := j.forTests(ctx, s)
				if err != nil {
					return err
				}
				if !tests {
					p.ours, p.types[typeName(s.Name)] = append(p.ours, s), true
				}
			}
			if len(p.ours) == 0 {
				continue
			}
			if err := j.fields(ctx, p); err != nil {
				return err
			}
		}
	}
	return nil
}

// forTests reports whether the methods of type t are run by tests and by nothing else.
func (j *partJoin) forTests(ctx context.Context, t *query.Node) (bool, error) {
	methods, err := j.find(ctx, "callable", when{"repo": "yes", "name": nameOf("callable", "^"+regexp.QuoteMeta(t.Name)+`\.[^.]+$`)})
	if err != nil {
		return false, err
	}
	tests := false
	for _, m := range methods {
		if attr(m, "testOnly") == "yes" {
			tests = true
		} else if attr(m, "entryReached") == "yes" {
			return false, nil
		}
	}
	return tests, nil
}

// fields finds the fields of library types that hold part p.
func (j *partJoin) fields(ctx context.Context, p *ownPart) error {
	fields, err := j.related(ctx, p.part.Handle, typeRule{family: "type-held", adj: "in", to: []string{"decl"}})
	if err != nil {
		return err
	}
	for _, f := range fields {
		if !strings.HasPrefix(f.File, libraryPlaces) {
			continue // the repository's own
		}
		of, err := j.related(ctx, f.Handle, typeRule{family: "type-field", adj: "in", to: []string{"decl"}})
		if err != nil {
			return err
		}
		for _, t := range of {
			name := typeName(t.Name)
			all, err := j.related(ctx, t.Handle, typeRule{family: "type-field", adj: "out", to: []string{"decl"}})
			if err != nil {
				return err
			}
			beside := map[string]bool{}
			for _, x := range all {
				held, err := j.related(ctx, x.Handle, typeRule{family: "type-held", adj: "out", to: []string{"decl"}})
				if err != nil {
					return err
				}
				for _, h := range held {
					beside[typeName(h.Name)] = true
				}
			}
			j.holders[name] = append(j.holders[name], partField{holder: t, field: f, part: p, made: map[string]*madeObject{}, beside: beside})
		}
	}
	return nil
}

// given finds the classes of libraries that the repository gives a part, where no field of theirs that holds one is known. The fields of a
// struct (Go) are declared with their types.
func (j *partJoin) given(ctx context.Context) error {
	var types []string
	for _, p := range j.asked {
		for t := range p.types {
			if len(p.ours) > 0 {
				types = append(types, t, "*"+t)
			}
		}
	}
	if len(types) == 0 {
		return nil
	}
	slices.Sort(types)
	library := map[string]*query.Node{}
	declared, err := j.find(ctx, "decl", when{"name": nameOf("path", "^"+libraryPlaces), "typeKind": []string{"Class"}})
	if err != nil {
		return err
	}
	for _, t := range declared {
		library[typeName(t.Name)] = t
	}
	w := production(false)
	w["ops"] = []string{"Call", "OpaqueCall"}
	w["has"] = []any{map[string]any{"family": "operand", "adj": "in", "to": map[string]any{"kinds": []string{"value"}, "opType": exactly(types)}}}
	calls, err := j.find(ctx, "value", w)
	if err != nil {
		return err
	}
	for _, n := range calls {
		of := library[typeName(attr(n, "opType"))]
		for _, k := range attrs(n, "callee") {
			if t := library[receiverOf(k)]; t != nil {
				of = t
			}
		}
		if of == nil {
			continue
		}
		args, _, err := j.argumentTypes(ctx, n)
		if err != nil {
			return err
		}
		name := typeName(of.Name)
		for _, p := range j.asked {
			if len(p.ours) == 0 || p.part == of || !slices.ContainsFunc(args, func(t string) bool { return p.types[t] }) ||
				slices.ContainsFunc(j.holders[name], func(f partField) bool { return f.part == p }) {
				continue
			}
			j.holders[name] = append(j.holders[name], partField{holder: of, part: p, made: map[string]*madeObject{}, beside: map[string]bool{}})
		}
	}
	return nil
}

// receiverOf is the name of the type whose method the callee key names.
func receiverOf(key string) string {
	key = query.WithoutParams(key)
	return typeName(key[:max(0, strings.LastIndexByte(key, '.'))])
}

// argumentTypes are the names of the types of the arguments of call n. settings: one of them has no type of its own:
// an object that is written there with its properties, as options are in TypeScript, or the list of a variadic parameter's options in Go.
func (j *partJoin) argumentTypes(ctx context.Context, n *query.Node) (types []string, settings bool, err error) {
	args, err := j.e.slottedAs(ctx, n.Handle, "operand", "RoleArg", query.Backward, query.NodeValue, func(n *query.Node, _ *section) *obj {
		o := newObj("Op")
		o.vals["type"] = ""
		if attr(n, "op") != "Literal" { // nil, or null, is no part
			o.vals["type"] = typeName(attr(n, "opType"))
			settings = settings || attr(n, "opType") == ""
		}
		return o
	})
	if err != nil {
		return nil, false, err
	}
	for _, a := range args {
		if a != nil && str(a.vals["type"]) != "" {
			types = append(types, str(a.vals["type"]))
		}
	}
	return types, settings, nil
}

// exactly is a predicate's list of texts, each as it is.
func exactly(texts []string) []any {
	out := make([]any, len(texts))
	for i, t := range texts {
		out[i] = literalValue(t)
	}
	return out
}

// uses finds where the repository makes objects that hold a part, and where it gives them one.
func (j *partJoin) uses(ctx context.Context) error {
	if err := j.given(ctx); err != nil || len(j.holders) == 0 {
		return err
	}
	w := production(false)
	w["ops"] = []string{"Call", "OpaqueCall", "ConstructObject"}
	w["has"] = []any{map[string]any{"family": "owns", "adj": "in", "to": map[string]any{"kinds": []string{"callable"}, "testOnly": []string{"no"}}}}
	ops, err := j.find(ctx, "value", w)
	if err != nil {
		return err
	}
	type use struct {
		at     *query.Node
		holder string
		makes  bool // else it is a method of the holder
	}
	var uses []use
	for _, n := range ops {
		result := typeName(attr(n, "opType"))
		method := ""
		for _, k := range attrs(n, "callee") {
			if of := receiverOf(k); j.holders[of] != nil {
				method = of
			}
		}
		switch {
		case method != "" && (method != result || !strings.HasSuffix(attr(n, "callee"), "constructor")):
			uses = append(uses, use{n, method, false})
		case j.holders[result] != nil && (attr(n, "op") == "ConstructObject" || method == result || j.isFunction(n)):
			uses = append(uses, use{n, result, true})
		}
	}
	for _, u := range uses {
		if u.makes {
			for i := range j.holders[u.holder] {
				j.holders[u.holder][i].made[u.at.Handle] = &madeObject{at: u.at}
			}
		}
	}
	for _, u := range uses {
		if err := j.gives(ctx, u.at, u.holder, u.makes); err != nil {
			return err
		}
	}
	return j.writes(ctx)
}

// isFunction reports whether call n is of a function that is no method: a method that returns an object may as well return one that was
// made before.
func (j *partJoin) isFunction(n *query.Node) bool {
	for _, k := range attrs(n, "callee") {
		k = query.WithoutParams(k)
		if at := strings.LastIndexByte(k, '/'); strings.Count(k[at+1:], ".") > 1 {
			return false
		}
	}
	return attr(n, "callee") != ""
}

// gives marks the objects that call n gives a part, or may give one: the one it makes, or those its receiver can be. What makes an object
// may be given one by more than its type tells (mayHold); any other method only by settings with a field for it.
func (j *partJoin) gives(ctx context.Context, n *query.Node, holder string, makes bool) error {
	args, settings, err := j.argumentTypes(ctx, n)
	if err != nil {
		return err
	}
	begins := makes || strings.HasSuffix(query.WithoutParams(attr(n, "callee")), ".constructor")
	var given, maybe []*partField
	for i := range j.holders[holder] {
		f := &j.holders[holder][i]
		switch {
		case slices.ContainsFunc(args, func(t string) bool { return f.part.types[t] }):
			given = append(given, f)
		case begins && settings, slices.ContainsFunc(args, func(t string) bool { return j.holds(t, f.part) || begins && j.mayHold(t) && !f.beside[t] }):
			maybe = append(maybe, f)
		}
	}
	if len(given)+len(maybe) == 0 {
		return nil
	}
	ends := map[string]bool{n.Handle: true}
	if !makes {
		if ends, err = j.receivers(ctx, n); err != nil {
			return err
		}
	}
	for _, f := range given {
		if f.mark(ends, func(m *madeObject) { m.given = true }) < max(1, len(ends)) { // it may be another object than those
			for _, m := range f.made {
				m.maybe = true
			}
		}
	}
	for _, f := range maybe {
		f.mark(ends, func(m *madeObject) { m.maybe = true })
	}
	return nil
}

// mark does as to those of the objects that ends are, and returns how many they are.
func (f *partField) mark(ends map[string]bool, as func(*madeObject)) int {
	known := 0
	for h := range ends {
		if m := f.made[h]; m != nil {
			as(m)
			known++
		}
	}
	return known
}

// holds reports whether type t has a field for part p: a struct of settings that is handed over with the part in it.
func (j *partJoin) holds(t string, p *ownPart) bool {
	return slices.ContainsFunc(j.holders[t], func(f partField) bool { return f.part == p })
}

// mayHold reports whether a value of type t may be a part, or bring an object that was made before: an interface's, or one of a type that is
// not declared here (a context.Context that carries the object).
func (j *partJoin) mayHold(t string) bool {
	k, here := j.kinds[t]
	return k == "Interface" || !here && strings.Contains(t, ".")
}

// receivers are the operations the receiver of call n comes from, by handle: where its ways end, or go no further.
func (j *partJoin) receivers(ctx context.Context, n *query.Node) (map[string]bool, error) {
	s, err := j.e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{n.Handle}, Family: "operand", Dir: query.Backward}})
	if err != nil {
		return nil, err
	}
	w, out := wrap(s), map[string]bool{}
	for _, ed := range s.Edges {
		from, ok := w.byID[ed.To]
		if !ok || from.Handle == n.Handle || ed.Form != "RoleReceiver" {
			continue
		}
		q, err := queryStep(wholeFlow(storedQuery("origins"), "every object the receiver can be"), []string{from.Handle}, false)
		if err != nil {
			return nil, err
		}
		got, err := j.e.rn.run(ctx, recipe{q})
		if err != nil {
			return nil, err
		}
		answer := wrap(got)
		for _, o := range answer.results() {
			out[o.Handle] = true
		}
		// where nothing tells what a library's function gives, the way ends at its call: that is where the object is made
		for _, b := range got.Breaks {
			if at, ok := answer.byID[b.At]; ok {
				out[at.Handle] = true
			}
		}
	}
	return out, nil
}

// writes marks the fields that the repository writes itself.
func (j *partJoin) writes(ctx context.Context) error {
	for _, fs := range j.holders {
		for i := range fs {
			if fs[i].field == nil {
				continue
			}
			s, err := storedStep("writers", []string{fs[i].field.Handle}, false)
			if err != nil {
				return err
			}
			got, err := j.e.rn.run(ctx, recipe{s})
			if err != nil {
				return fmt.Errorf("gql: the writers of a library's field: %w", err)
			}
			fs[i].written = len(got.Result) > 0
		}
	}
	return nil
}

// rows are the fields of types the repository makes; with missing only those an object lacks its part of.
func (j *partJoin) rows(a map[string]any) []partField {
	var out []partField
	for _, fs := range j.holders {
		for _, f := range fs {
			lacks := f.lacking() == 1
			if len(f.made) == 0 {
				continue
			}
			if missing, ok := a["missing"].(bool); ok && missing != lacks {
				continue
			}
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b partField) int {
		return cmp.Or(cmp.Compare(b.lacking(), a.lacking()), strings.Compare(a.part.part.Name, b.part.part.Name), strings.Compare(a.holds(), b.holds()))
	})
	return out
}

// holds is the name of the field, or of the type where no field is known.
func (f *partField) holds() string {
	if f.field == nil {
		return f.holder.Name
	}
	return f.field.Name
}

// lacking is 1 for a field that an object has no part in.
func (f *partField) lacking() int {
	if slices.ContainsFunc(f.objects(), func(m *madeObject) bool { return f.state(m) == "without" }) {
		return 1
	}
	return 0
}

// objects are where the objects are made, in the order of the source.
func (f *partField) objects() []*madeObject {
	out := make([]*madeObject, 0, len(f.made))
	for _, m := range f.made {
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b *madeObject) int {
		return cmp.Or(strings.Compare(a.at.File, b.at.File), cmp.Compare(a.at.Line, b.at.Line), strings.Compare(a.at.Handle, b.at.Handle))
	})
	return out
}

// state is the list of the row m stands in.
func (f *partField) state(m *madeObject) string {
	switch {
	case m.given:
		return "with"
	case m.maybe || f.written:
		return "notKnown"
	}
	return "without"
}

func (j *partJoin) row(f partField) *obj {
	o := newObj("OwnPart")
	o.vals["part"], o.vals["holder"], o.vals["field"] = j.e.typeRow(f.part.part, nil), j.e.typeRow(f.holder, nil), (*obj)(nil)
	if f.field != nil {
		o.vals["field"] = j.e.fieldRow(f.field, nil)
	}
	ours := []*obj{}
	for _, t := range f.part.ours {
		ours = append(ours, j.e.typeRow(t, nil))
	}
	o.vals["ours"] = ours
	lists := map[string][]*obj{"with": {}, "without": {}, "notKnown": {}}
	for _, m := range f.objects() {
		s := f.state(m)
		lists[s] = append(lists[s], j.e.opRow(m.at, nil))
	}
	for k, l := range lists {
		o.vals[k] = l
	}
	return o
}

// gaps says what the answer does not see: libraries whose declarations are not held.
func (j *partJoin) gaps(ctx context.Context, o *obj) error {
	r, err := untoldCalls(func() when {
		w := production(false)
		w["opOpen"] = []string{"MissingDependency", "MissingType"}
		return w
	}())
	if err != nil {
		return err
	}
	g, err := j.e.untoldGap(ctx, "the parts of a library that is not here are not known", r)
	if err != nil {
		return err
	}
	if g != nil {
		addGaps(o, []*obj{g})
	}
	return nil
}

// typeName is the name of the type that text names, without what is built around it: a pointer, a collection, type arguments. A name that
// two versions of a library share has its place too, which is dropped.
func typeName(text string) string {
	if at := strings.IndexByte(text, 0); at >= 0 {
		text = text[:at] + text[max(at, strings.LastIndexByte(text, '.')):]
	}
	text = strings.TrimLeft(text, "*&")
	if at := strings.IndexAny(text, "[<"); at > 0 {
		text = text[:at]
	}
	return text
}
