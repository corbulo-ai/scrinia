package gql

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vektah/gqlparser/v2/ast"
)

// A resolver answers one field of an object. Values are nil, string, int, bool, []string, *obj or []*obj.
type resolver func(ctx context.Context, c call) (any, error)

// call is one field's arguments (defaults applied), and where the field is: nested under a list's row, and whether
// the agent gave arguments of its own (an explicit rows(first:) is honoured over the nested budget). asks are the fields the
// document selects of the answer, by name, fragments inlined: what a list leaves out is said where nothing selected shows it.
// below tells every field the document selects under the answer, at any depth, by its path (rows.commands.chains) and with its arguments; nil where no
// document asked.
type call struct {
	args     map[string]any
	nested   bool
	explicit bool
	asks     []string
	below    func(told func(path string, args map[string]any))
}

// obj is one object of the schema: its scalar fields given, its other fields resolved when selected.
type obj struct {
	typ  string
	vals map[string]any
	lazy map[string]resolver
	page *page // set on a list (…List)
	// callees: an Op row's calls read with it (calleeBatch); nil: the call is read alone
	callees *calleeBatch
	// hops: a page row's one-hop reads read with its page's rows (hopBatch); nil: the row is read alone
	hops *hopBatch
	// gap: the break a Gap is made from (gapOf); nil: it is none of an answer
	gap *gapOf
}

func newObj(typ string) *obj {
	return &obj{typ: typ, vals: map[string]any{}, lazy: map[string]resolver{}}
}

// out is an executed object: its selected fields in selection order.
type out struct {
	typ  string
	keys []string
	name map[string]string // key → field name (an alias differs)
	vals map[string]any    // scalar, *out or []*out
	// list: the object is a list page, written as one. The page itself (its answer) is not kept: a document
	// answering one list per row holds the rows it is answering, not every row's answer until it is written.
	list bool
}

func (o *out) set(key, name string, v any) {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.name[key] = name
	o.vals[key] = v
}

// The bytes an executed answer holds, estimated as it is built (heldBytes): an object's own and its maps' buckets,
// each field's entry in its maps and its key list, and a scalar's value. Measured by TestHeldBytes_estimate (an
// object of 2 fields holds about 820 bytes on the heap, of 12 about 2 KB; written as JSON it is 30–300 bytes).
const (
	heldObjectBytes = 560 // an out with its two maps' first buckets
	heldFieldBytes  = 80  // a field's entries: key list, name and value maps
	heldValueBytes  = 16  // a value's interface word, and a string's or slice's header
)

// heldBytes is what scalar value v holds beside its field's entries.
func heldBytes(v any) int64 {
	switch t := v.(type) {
	case string:
		return heldValueBytes + int64(len(t))
	case []string:
		n := int64(heldValueBytes + 8)
		for _, s := range t {
			n += heldValueBytes + int64(len(s))
		}
		return n
	case []*out:
		return heldValueBytes + 8 + 8*int64(len(t))
	}
	return heldValueBytes
}

type executor struct {
	e    *Engine
	errs []gqlError
	// caller is the context Run was given and bound the document's time bound (0: none): a context error under an
	// ended bound whose caller's context still runs is the bound's (errors.go, stopped).
	caller context.Context
	bound  time.Duration
	// limit is the most bytes the answer may hold (Config.AnswerBytes, 0: none); held what it holds so far
	// (heldBytes), and over that it passed the limit: every list page reached after ends at its first row (errors.go,
	// pageEnded), and the rest of the list is read by the next document
	limit, held int64
	over        bool
	// schema is what the document's __schema and __type hold of it, together; ofSchema is set while one is answered (introspection.go, describe)
	schema   int64
	ofSchema bool
	// rows counts the rows of the lists answered so far (Stats.Rows)
	rows int
	// left is how many of the document's own fields are still to be answered, and paused the lists among those answered
	// that ended for them and go on with the time they leave (stopped.go)
	left   int
	sure   time.Duration // of the bound, for each of them
	paused []*pageStopped
}

// hold counts n more bytes of the answer, noting when it passes its limit.
func (x *executor) hold(n int64) {
	x.held += n
	if x.ofSchema {
		x.schema += n
	}
	if x.limit > 0 && x.held > x.limit {
		x.over = true
	}
}

// object executes the selection on o. A field error (errors.go: a refusal, a field stopped at the time bound, a
// field the stored facts leave unanswerable) nulls its field and is answered with the data; any other error (a
// fault) ends the document.
func (x *executor) object(ctx context.Context, ss ast.SelectionSet, def *ast.Definition, o *obj, path []any, nested bool) (*out, error) {
	res := &out{typ: o.typ, name: map[string]string{}, vals: map[string]any{}, list: o.page != nil}
	x.hold(heldObjectBytes)
	if x.limit > 0 && x.schema > x.limit && x.ofSchema {
		return nil, errSchemaPastBound
	}
	var stopped bool // the page of o ended at the time bound
	for _, f := range x.inOrder(o, res, x.e.selection(ss, def)) {
		fctx, cancel := x.share(ctx, o)
		err := x.one(fctx, f, o, res, path, nested, &stopped)
		cancel()
		if err != nil {
			return nil, err
		}
	}
	if o.typ == x.e.schema.Query.Name {
		if err := x.goOn(ctx); err != nil {
			return nil, err
		}
	}
	if stopped {
		res.notComplete()
	}
	if complete, ok := o.vals["complete"].(bool); ok && !complete && o.page != nil && x.e.format == Text {
		only, err := x.e.otherModules(ctx, o)
		if err != nil {
			return nil, err
		}
		if len(only) > 0 {
			res.set(otherModulesUnasked, otherModulesUnasked, only)
		}
	}
	// what a library call does is known of another version than the program has: said beside it, whether the document asks or not
	if rests, ok := o.lazy["otherVersion"]; ok && o.typ == "Op" {
		asked := func(names ...string) bool {
			return slices.ContainsFunc(res.keys, func(k string) bool { return slices.Contains(names, res.name[k]) })
		}
		if asked(restsOn...) && !asked("otherVersion") {
			v, err := rests(ctx, call{})
			if err != nil {
				return nil, err
			}
			of := v.(*obj)
			said := &out{typ: of.typ, name: map[string]string{}, vals: map[string]any{}}
			for _, k := range []string{"library", "read", "has"} {
				said.set(k, k, of.vals[k])
			}
			res.set("otherVersion", "otherVersion", said)
		}
	}
	// a verdict that rests on an assumption (its start's outside call, or one the asker stated with then's assume)
	// says how many calls it assumed whatever the document selects of it: an assumption is never taken silently
	if as, ok := o.vals["assumed"].([]*obj); ok && o.typ == "Verdict" && len(as) > 0 {
		asked := func(name string) bool {
			return slices.ContainsFunc(res.keys, func(k string) bool { return res.name[k] == name })
		}
		switch {
		case asked("assumed"):
		case x.e.format == JSON:
			if !asked("assumedTotal") {
				res.set("assumedTotal", "assumedTotal", len(as))
			}
		default:
			calls := make([]*out, len(as))
			for i, a := range as {
				c := &out{typ: a.typ, name: map[string]string{}, vals: map[string]any{}}
				c.set("kind", "kind", a.vals["kind"])
				c.set("place", "place", a.vals["place"])
				c.set("callee", "callee", a.vals["callee"])
				calls[i] = c
			}
			res.set(assumedUnasked, assumedUnasked, calls)
		}
	}
	// and an open claim says what it is if the calls it names return: that is what to look at, and nobody knows to ask for it
	if v, ok := o.vals["ifCallsReturn"].(*obj); ok && v != nil && o.typ == "Verdict" && !slices.ContainsFunc(res.keys, func(k string) bool { return res.name[k] == "ifCallsReturn" }) {
		then := &out{typ: v.typ, name: map[string]string{}, vals: map[string]any{}}
		then.set("result", "result", v.vals["result"])
		var calls []*out
		for _, a := range v.vals["calls"].([]*obj) {
			c := &out{typ: a.typ, name: map[string]string{}, vals: map[string]any{}}
			for _, k := range []string{"place", "callee", "source"} {
				c.set(k, k, a.vals[k])
			}
			calls = append(calls, c)
		}
		then.set("calls", "calls", calls)
		res.set("ifCallsReturn", "ifCallsReturn", then)
	}
	// so does one that only another module leaves open
	if here, _ := o.vals["inThisRepository"].(string); here != "" && o.typ == "Verdict" {
		res.set(hereUnasked, hereUnasked, here+" in this repository; only a type of a module that imports it could change that, one for "+mostOf(o.vals["onlyOtherModules"].([]string)))
	}
	if as, ok := o.vals["assumed"].([]string); ok && o.typ == "Cohort" && len(as) > 0 {
		if _, selected := res.vals["assumed"]; !selected {
			res.set("assumed", "assumed", as)
		}
	}
	return res, nil
}

// one answers field f of o into res. stopped is set where f is o's page and ended at the time bound.
func (x *executor) one(ctx context.Context, f *ast.Field, o *obj, res *out, path []any, nested bool, stopped *bool) error {
	key := keyOf(f)
	if f.Name == "__typename" {
		res.set(key, f.Name, o.typ)
		return nil
	}
	at := append(append([]any{}, path...), key)
	v, err := x.field(ctx, f, o, nested)
	switch {
	case err != nil:
	case strings.HasPrefix(f.Name, "__"): // Query.__schema and Query.__type
		v, err = x.describe(ctx, f, v, at)
	default:
		v, err = x.complete(ctx, f, v, at, nested, o.page != nil && f.Name == "rows")
	}
	if errors.Is(err, errSchemaPastBound) {
		return err // the whole of __schema or __type has no answer (describe), not the field that passed the bound
	}
	var pe *pageEnded
	var ps *pageStopped
	switch {
	case errors.As(err, &pe):
		if perr := x.pageEnd(o.page, pe, at); perr != nil {
			return perr
		}
		err = nil // the page is answered: the rows shown, the rest after them
	case errors.As(err, &ps):
		*stopped = true
		if len(ps.rows) == 0 {
			break // it has no row to show, and its error says so
		}
		ps.f, ps.at, ps.res, ps.of = f, at, res, o
		if err = x.pageStop(ps); err != nil {
			return err
		}
	}
	if err == nil {
		switch v.(type) {
		case *out:
			x.hold(heldFieldBytes) // its own bytes were counted as it was built
		default:
			x.hold(heldFieldBytes + heldBytes(v))
		}
	}
	if err != nil {
		if x.stopped(ctx, err) {
			*stopped = *stopped || o.page != nil && f.Name == "rows"
			err = x.whatWasAsked(f, o, err)
		}
		ge, ok := x.fieldError(ctx, err, at)
		if !ok {
			return err
		}
		x.errs = append(x.errs, ge)
		v = nil
	}
	res.set(key, f.Name, v)
	return nil
}

// fromRoot is path prefix in as the stored paths begin: they are from the checkout's root, which a reader may write as . or ./ (the
// name of a module there).
func fromRoot(in string) string {
	for strings.HasPrefix(in, "./") {
		in = strings.TrimLeft(in[2:], "/")
	}
	if in == "." {
		return ""
	}
	return in
}

func (x *executor) field(ctx context.Context, f *ast.Field, o *obj, nested bool) (any, error) {
	if v, ok := o.vals[f.Name]; ok {
		return v, nil
	}
	r, ok := o.lazy[f.Name]
	if !ok {
		r, ok = x.e.gapField(o, f.Name)
	}
	if !ok {
		return nil, refuse("%s.%s is not answered", o.typ, f.Name)
	}
	if err := ctx.Err(); err != nil {
		return nil, err // an ended context stops the document at its next field, whatever the resolver reads
	}
	var asks []string
	for _, s := range x.e.selection(f.SelectionSet, nil) {
		asks = append(asks, s.Name)
	}
	args := f.ArgumentMap(nil)
	if in, ok := args["in"].(string); ok {
		if in = fromRoot(in); in == "" {
			delete(args, "in") // the whole checkout is no filter
		} else {
			args["in"] = in
		}
	}
	if o.typ == x.e.schema.Query.Name {
		if err := x.e.onlyWhatIsHere(ctx, f.Name, args); err != nil {
			return nil, err
		}
	}
	if err := x.e.matchApplies(f); err != nil {
		return nil, err
	}
	x.e.markNames(f, args)
	below := func(told func(string, map[string]any)) { x.below(f, "", told) }
	v, err := r(ctx, call{args: args, nested: nested, explicit: len(f.Arguments) > 0, asks: asks, below: below})
	if err != nil || o.typ != x.e.schema.Query.Name {
		return v, err
	}
	return x.e.withLibraryGap(ctx, f.Name, args, v)
}

// below tells the fields the answer of field of shows and those under them (call.below), each path after under: by the fields' own names, whatever the
// document calls them, and with those a text answer shows unasked.
func (x *executor) below(of *ast.Field, under string, told func(string, map[string]any)) {
	var def *ast.Definition
	if of.Definition != nil {
		def = x.e.schema.Types[of.Definition.Type.Name()]
	}
	for _, f := range x.e.selection(of.SelectionSet, def) {
		if f.Name == "__typename" {
			continue
		}
		told(under+f.Name, f.ArgumentMap(nil))
		x.below(f, under+f.Name+".", told)
	}
}

// pageEnd records list page p ended past the answer's bound after pe.shown rows (pageEnded): the page shows those
// rows, a page_ended error at path names the row the rest follow after, and the list's answer is left for the next
// page's document (the held answers, runner.page).
func (x *executor) pageEnd(p *page, pe *pageEnded, path []any) error {
	v := x.e.views[p.id]
	v.shown = pe.shown
	x.e.views[p.id] = v
	if err := x.e.rn.page(p.recipe); err != nil {
		return err
	}
	x.errs = append(x.errs, gqlError{Message: fmt.Sprintf("%s: %s; the rest follow with rows(after: \"%d\")", pathText(path), pe.Error(), v.start+pe.shown),
		Path: path, Extensions: &gqlExtensions{Code: codePageEnded}})
	return nil
}

// complete executes the sub-selection of an object or a list of objects; a row of a list is nested. A page's rows
// (paged) reached past the answer's bound end after the rows answered, at least one (pageEnded), and those that the time
// bound ends keep the rows that are whole (pageRows); any other list is answered whole, or not at all where it is the schema's (describe).
func (x *executor) complete(ctx context.Context, f *ast.Field, v any, path []any, nested, paged bool) (any, error) {
	def := x.e.schema.Types[f.Definition.Type.Name()]
	switch t := v.(type) {
	case *obj:
		if t == nil {
			return nil, nil
		}
		return x.object(ctx, f.SelectionSet, def, t, path, nested)
	case []*obj:
		if paged && x.bound > 0 {
			return x.pageRows(ctx, f, def, t, nil, path)
		}
		rows := make([]*out, 0, len(t))
		answered, counted := len(x.errs), x.rows
		for i, o := range t {
			if err := ctx.Err(); err != nil {
				// the list has no answer: its rows' own errors and nested rows go with it
				x.errs, x.rows = x.errs[:answered], counted
				return nil, err
			}
			if paged && x.over && len(rows) > 0 {
				x.rows += len(rows)
				return rows, &pageEnded{limit: x.limit, shown: len(rows)}
			}
			r, err := x.object(ctx, f.SelectionSet, def, o, append(append([]any{}, path...), i), true)
			if err != nil {
				return nil, err
			}
			rows = append(rows, r)
		}
		x.rows += len(rows)
		return rows, nil
	}
	return v, nil
}
