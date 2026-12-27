package gql

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A preset is an object a program holds ready: a package variable given an object of a type where it is declared
// (Mainnet = &ChainConfig{…}). Several of one type are the alternatives the program chooses from.

// presets answers Type.presets: per package variable given a value of the type n (or a pointer to one) where it is
// declared, the write that gives it. Test code's are rows too, marked (Preset.test).
func (e *Engine) presets(ctx context.Context, n *query.Node) (any, error) {
	ofType := map[string]any{"of": "opType", "match": "regex", "text": `^\*?` + regexp.QuoteMeta(n.Name) + `$`}
	var rows recipe
	for _, gives := range givesPreset {
		w := production(true)
		w["has"] = append([]any{map[string]any{"family": "operand", "adj": "in", "edge": map[string]any{"aux": []string{"RoleStored"}},
			"to": map[string]any{"kinds": []string{"value"}, "name": ofType}}}, gives...)
		s, err := findStep([]string{"value"}, w)
		if err != nil {
			return nil, err
		}
		if rows == nil {
			rows = recipe{s}
			continue
		}
		rows = combined(query.AskUnion, rows, recipe{s})
	}
	o, err := e.list(ctx, rows, "Preset", func(write *query.Node, _ *section) *obj { return e.presetRow(write, n) })
	if err != nil {
		return nil, err
	}
	gaps, err := e.madeApart(ctx, ofType)
	if err != nil {
		return nil, err
	}
	inFile := when{}
	names(inFile, nameOf("path", "^"+regexp.QuoteMeta(n.File)+"$"))
	st, err := findStep([]string{"file"}, inFile)
	if err != nil {
		return nil, err
	}
	files, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	if why := unlistedPresets(n, e.rn.wrap(files).results()); why != "" {
		gaps = append(gaps, notRecorded(why))
	}
	if len(gaps) > 0 {
		addGaps(o, gaps)
	}
	return o, nil
}

// givesPreset are the writes that give a package variable (a class's static field) the object it starts with, by what they
// hold: the initialiser written with the variable, and, for a variable that has none of its own, a write of the code that
// runs once before the program uses it (a Java class's static initialisation).
var givesPreset = [][]any{
	{map[string]any{"family": "link", "adj": "out", "edge": map[string]any{"kinds": []string{"VGlobalInit"}}}},
	{
		map[string]any{"family": "owns", "adj": "in", "to": map[string]any{"kinds": []string{"callable"}, "callableKind": []string{"InitFunc"}}},
		map[string]any{"family": "link", "adj": "out", "edge": map[string]any{"kinds": []string{"VGlobalWrite"}},
			"to": map[string]any{"kinds": []string{"decl"}, "hasNot": []any{
				map[string]any{"family": "link", "adj": "in", "edge": map[string]any{"kinds": []string{"VGlobalInit"}}}}}},
	},
}

// madeApart are the objects of a type (ofType) that package-level code writes in place and gives no variable itself: one
// in a list or a map, one a function makes when the variable is first read, one inside another object.
func (e *Engine) madeApart(ctx context.Context, ofType map[string]any) ([]*obj, error) {
	atPackage := map[string]any{"kinds": []string{"callable"}, "callableKind": []string{"PackageInit", "InitFunc"}}
	inClosure := map[string]any{"kinds": []string{"callable"}, "callableKind": []string{"Closure"},
		"has": []any{map[string]any{"family": "lexical-parent", "adj": "out", "to": atPackage}}}
	var gaps []*obj
	for _, owner := range []map[string]any{atPackage, inClosure} {
		w := production(true)
		w["ops"], w["name"] = []string{objectMade}, ofType
		w["has"] = []any{map[string]any{"family": "owns", "adj": "in", "to": owner}}
		w["hasNot"] = []any{map[string]any{"family": "operand", "adj": "out", "edge": map[string]any{"aux": []string{"RoleStored"}},
			"to": map[string]any{"kinds": []string{"value"}, "has": []any{
				map[string]any{"family": "link", "adj": "out", "edge": map[string]any{"kinds": []string{"VGlobalInit", "VGlobalWrite"}}}}}}}
		st, err := findStep([]string{"value"}, w)
		if err != nil {
			return nil, err
		}
		s, err := e.rn.run(ctx, recipe{st})
		if err != nil {
			return nil, err
		}
		for _, r := range wrap(s).results() {
			g := notRecorded("an object of the type is written here in package-level code and no variable is given it itself (it is in a list, a map or another object, or made when first read): it is not listed")
			g.vals["place"], g.vals["at"] = nilIfEmpty(place(r)), e.short(r.Name)
			gaps = append(gaps, g)
		}
	}
	return gaps, nil
}

// unlistedPresets says which presets of type n, declared in files, the list may miss: those whose object does not state
// that it is one of n, and those no package variable holds.
func unlistedPresets(n *query.Node, files []*query.Node) string {
	switch attr(n, "typeKind") {
	case "Interface", "Alias":
		return "an object written in place has a type of its own: a variable that is only declared with this one is not listed"
	}
	if slices.ContainsFunc(files, func(f *query.Node) bool { return attr(f, "language") == "Solidity" }) {
		return "a contract's variables are its fields: one given an object of this type where it is declared is not listed"
	}
	if len(files) == 0 || slices.ContainsFunc(files, func(f *query.Node) bool { return !slices.Contains(presetLanguages, attr(f, "language")) }) {
		return "the list is not made for the language this type is declared in: a variable given an object of it may be missing"
	}
	return ""
}

// presetLanguages are the languages whose package-level initialisation TestGQL_Presets and its siblings cover.
var presetLanguages = []string{"Go", "Java", "Python", "Rust", "TypeScript/JavaScript"}

// presetRow is the preset that write n gives its variable, of type typ.
func (e *Engine) presetRow(n, typ *query.Node) *obj {
	o := newObj("Preset")
	o.vals["place"] = place(n)
	o.lazy["test"] = func(ctx context.Context, _ call) (any, error) {
		in, err := e.ownerNode(ctx, o.hops, n.Handle)
		if err != nil || in == nil {
			return false, err
		}
		return attr(in, "fileClass") == "Test", nil
	}
	o.lazy["variable"] = func(ctx context.Context, _ call) (any, error) {
		edges, err := e.hopEdges(ctx, o.hops, n.Handle, "link", query.Forward)
		if err != nil {
			return nil, err
		}
		for _, x := range edges {
			if x.node.Kind == query.NodeGlobal || x.node.Kind == query.NodeConstant {
				return e.fieldRow(x.node, nil), nil
			}
		}
		return nil, defect("the write of a package variable at %s names no variable", place(n))
	}
	given := func(ctx context.Context) (*query.Node, error) { return e.storedBy(ctx, o.hops, n.Handle) }
	o.lazy["op"] = func(ctx context.Context, _ call) (any, error) {
		v, err := given(ctx)
		if err != nil || v == nil {
			return nil, err
		}
		return e.opRow(v, nil), nil
	}
	o.lazy["values"] = func(ctx context.Context, _ call) (any, error) {
		v, err := given(ctx)
		if err != nil || v == nil {
			return nil, err
		}
		vs, _, err := e.presetValues(ctx, v, typ.Handle)
		return vs, err
	}
	open := func(ctx context.Context) (string, error) {
		v, err := given(ctx)
		if err != nil {
			return "", err
		}
		if v == nil {
			return "the variable is given a value the index does not hold: its values are not read", nil
		}
		switch attr(v, "op") {
		case objectMade:
			_, why, err := e.presetValues(ctx, v, typ.Handle)
			return why, err
		case "Zero":
			return "the variable is declared without an object: what it is given later is not listed here (its writers are)", nil
		}
		return "the object is not written where the variable is declared but made by the operation at " + place(v) +
			" (a call: a file it decodes is not read): its values are not listed", nil
	}
	o.lazy["complete"] = func(ctx context.Context, _ call) (any, error) {
		why, err := open(ctx)
		return why == "", err
	}
	o.lazy["gaps"] = func(ctx context.Context, _ call) (any, error) {
		why, err := open(ctx)
		if err != nil || why == "" {
			return []*obj{}, err
		}
		return []*obj{notRecorded(why)}, nil
	}
	return o
}

// objectMade is the operation of an object written in place.
const objectMade = "ConstructObject"

// storedBy is the value write h stores; nil where the graph holds none.
func (e *Engine) storedBy(ctx context.Context, b *hopBatch, h string) (*query.Node, error) {
	edges, err := e.hopEdges(ctx, b, h, "operand", query.Backward)
	if err != nil {
		return nil, err
	}
	for _, x := range edges {
		if x.form == "RoleStored" {
			return x.node, nil
		}
	}
	return nil, nil
}

// presetValues are the declared fields of the type of handle typ in the object made, each with what the object's own
// writes give it, in the order they are declared; none where made is no object written in place (its row says so). open
// says where the object is given something the fields do not show: a field shown as not set may then be set.
func (e *Engine) presetValues(ctx context.Context, made *query.Node, typ string) (out []*obj, open string, err error) {
	out = []*obj{}
	if attr(made, "op") != objectMade {
		return out, "", nil
	}
	fields, err := e.declaredFields(ctx, typ)
	if err != nil {
		return nil, "", err
	}
	uses, err := e.hopsOf(ctx, []string{made.Handle}, "operand", query.Forward)
	if err != nil {
		return nil, "", err
	}
	var writes []string
	at := map[string]string{} // per write, its place
	for _, x := range uses[made.Handle] {
		switch op := attr(x.node, "op"); {
		case x.form == "RoleStored" || op == "FieldRead":
		case x.form == "RoleBase" && op == "FieldWrite":
			if _, ok := at[x.node.Handle]; !ok {
				writes, at[x.node.Handle] = append(writes, x.node.Handle), place(x.node)
			}
		default:
			open = "the operation at " + place(x.node) + " (" + op + ") may set fields of the object that are shown as not set"
		}
	}
	given := map[string][]*query.Node{} // per field's handle, the values its writes store
	if len(writes) > 0 {
		names, err := e.hopsOf(ctx, writes, "link", query.Forward)
		if err != nil {
			return nil, "", err
		}
		stored, err := e.hopsOf(ctx, writes, "operand", query.Backward)
		if err != nil {
			return nil, "", err
		}
		for _, w := range writes {
			f := slices.IndexFunc(names[w], func(d hopEdge) bool {
				return slices.ContainsFunc(fields, func(f *query.Node) bool { return f.Handle == d.node.Handle })
			})
			v := slices.IndexFunc(stored[w], func(v hopEdge) bool { return v.form == "RoleStored" })
			if f < 0 || v < 0 {
				open = "the write at " + at[w] + " names no declared field of the type, or no value: a field shown as not set may be the one it sets"
				continue
			}
			h := names[w][f].node.Handle
			given[h] = append(given[h], stored[w][v].node)
		}
	}
	var values []*query.Node
	for _, f := range fields {
		values = append(values, given[f.Handle]...)
	}
	written := sync.OnceValues(func() (map[string]writtenValue, error) { return e.writtenValues(ctx, values) })
	return presetRows(fields, given, func(f, v *query.Node) *obj { return e.presetValue(f, v, written) }), open, nil
}

// presetRows are the rows of the fields, each with the values given has for it: a row without a value for a field that
// is not set.
func presetRows(fields []*query.Node, given map[string][]*query.Node, row func(f, v *query.Node) *obj) []*obj {
	out := []*obj{}
	for _, f := range fields {
		if len(given[f.Handle]) == 0 {
			out = append(out, row(f, nil))
		}
		for _, v := range given[f.Handle] {
			out = append(out, row(f, v))
		}
	}
	return out
}

// declaredFields are the declared fields of the type of handle typ.
func (e *Engine) declaredFields(ctx context.Context, typ string) ([]*query.Node, error) {
	to, err := e.hopsOf(ctx, []string{typ}, "type-field", query.Forward)
	if err != nil {
		return nil, err
	}
	var out []*query.Node
	for _, x := range to[typ] {
		out = append(out, x.node)
	}
	slices.SortStableFunc(out, func(x, y *query.Node) int { return int(x.Line) - int(y.Line) })
	return out, nil
}

// presetValue is field f of a preset, given value v (nil: the object does not set it); written are the values of all its
// fields, asked once.
func (e *Engine) presetValue(f, v *query.Node, written func() (map[string]writtenValue, error)) *obj {
	o := newObj("PresetValue")
	o.vals["field"] = e.fieldRow(f, nil)
	o.vals["set"] = v != nil
	if v == nil {
		o.vals["op"], o.vals["value"], o.vals["unknown"], o.vals["values"] = (*obj)(nil), nil, nil, []*obj{}
		return o
	}
	o.vals["op"] = e.opRow(v, nil)
	if attr(v, "op") == objectMade {
		o.vals["value"] = nil
		o.lazy["values"] = func(ctx context.Context, _ call) (any, error) {
			vs, _, err := e.nestedValues(ctx, f, v)
			return vs, err
		}
		o.lazy["unknown"] = func(ctx context.Context, _ call) (any, error) {
			_, open, err := e.nestedValues(ctx, f, v)
			return nilIfEmpty(open), err
		}
		return o
	}
	o.vals["values"] = []*obj{}
	o.lazy["value"] = func(context.Context, call) (any, error) {
		w, err := written()
		return nilIfEmpty(w[v.Handle].text), err
	}
	o.lazy["unknown"] = func(context.Context, call) (any, error) {
		w, err := written()
		return nilIfEmpty(w[v.Handle].why), err
	}
	return o
}

// nestedValues are the fields of the object v written in place for field f, and what is not known of them (presetValues).
// The type is the one of those f is declared with that v is made of.
func (e *Engine) nestedValues(ctx context.Context, f, v *query.Node) ([]*obj, string, error) {
	types, err := e.hopsOf(ctx, []string{f.Handle}, "type-use", query.Forward)
	if err != nil {
		return nil, "", err
	}
	for _, t := range types[f.Handle] {
		if t.node.Name == pointee(attr(v, "opType")) {
			return e.presetValues(ctx, v, t.node.Handle)
		}
	}
	return []*obj{}, "an object of a type the index holds no declaration of: its fields are not listed", nil
}

// writtenValue is the one literal of the program a value is, as it is written, also where the value is the address of a
// cell that holds it (newUint64(0)); why says why there is none, or what is not known of it.
type writtenValue struct{ text, why string }

// writtenValues are the written values of values, by handle, from one question; test code is read too, as a preset of test
// code is given its values there.
func (e *Engine) writtenValues(ctx context.Context, values []*query.Node) (map[string]writtenValue, error) {
	out := map[string]writtenValue{}
	var hs []string
	for _, v := range values {
		if attr(v, "op") != objectMade && !slices.Contains(hs, v.Handle) {
			hs = append(hs, v.Handle)
		}
	}
	if len(hs) == 0 {
		return out, nil
	}
	q := wholeFlow(storedQuery("origins"), "every origin of each value is read")
	q["startsApart"] = true // two values made by one helper (newUint64(1), newUint64(2)) share its parameter
	st, err := queryStep(q, hs, true)
	if err != nil {
		return nil, err
	}
	run, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	s := e.rn.wrap(run)
	ids := startIDs(run, hs)
	for _, h := range hs {
		k := slices.Index(run.Query.Starts, ids[h])
		if k < 0 {
			return nil, defect("the value %s is no start of the question asked from it", h)
		}
		out[h] = writtenIn(s, h, func(id string) bool {
			n, ok := s.byID[id]
			return !ok || len(run.Query.Starts) == 1 || slices.Contains(n.Starts, k)
		})
	}
	return out, nil
}

// writtenIn is the written value of the start of handle h of origins answer s, whose nodes of reports.
func writtenIn(s *section, h string, of func(id string) bool) writtenValue {
	same, computed := unchanged(s, nil, nil, h)
	var texts []string
	other := false
	for _, r := range s.Result {
		if !of(r) {
			continue
		}
		switch end := s.byID[r]; attr(end, "end") {
		case "literal":
			texts = append(texts, attr(end, "lit"))
			computed = computed || !same[r]
		case "allocation": // the cell whose address the value is
		default:
			other = true
		}
	}
	slices.Sort(texts)
	texts = slices.Compact(texts)
	switch {
	case other || len(texts) == 0:
		return writtenValue{why: "not every value it may be is a literal of the program: op says where it comes from"}
	case len(texts) > 1:
		return writtenValue{why: "one of " + strings.Join(texts, ", ")}
	case computed:
		return writtenValue{why: "computed from " + texts[0]}
	case slices.ContainsFunc(s.Breaks, func(b query.Break) bool { return of(b.At) }) ||
		slices.ContainsFunc(s.Frontier, func(f query.Frontier) bool { return of(f.At) }):
		return writtenValue{texts[0], "the index does not see every write of it: op says where it stops"}
	}
	return writtenValue{text: texts[0]}
}
