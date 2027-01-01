package gql

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Persisted data (memgraph persist_held.go): the collections and fields of the generation's persisted-data
// run, the store calls that touch them and the field uses of each call.

const persistNotComputed = "this generation stores no persisted-data run (published before it, or its run failed): its collections and accesses are not computed; re-index the repository"

// persistComputed refuses on a generation that stores no persisted-data run.
func (e *Engine) persistComputed(ctx context.Context) error {
	open, err := findStep([]string{"file"}, when{"persistOpen": []string{"yes"}})
	if err != nil {
		return err
	}
	s, err := e.rn.run(ctx, recipe{open})
	if err != nil {
		return err
	}
	if len(s.Result) > 0 {
		return refuse("%s", persistNotComputed)
	}
	return nil
}

// withSchemaGaps is o, a list of what the schema declares, with the store's gaps and a gap for each statement of the schema's sources that was not read:
// the table it makes may be missing in the list, or some of its fields.
func (e *Engine) withSchemaGaps(ctx context.Context, o *obj) (*obj, error) {
	o, err := e.withStoreGaps(ctx, o)
	if err != nil {
		return nil, err
	}
	unread, err := e.rn.rd.SchemaUnread(ctx)
	if err != nil || len(unread) == 0 {
		return o, err
	}
	var gaps []*obj
	for _, u := range unread {
		g := newObj("Gap")
		g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "schema_not_read", "UnsupportedConstruct", u.Place, nil
		g.vals["read"] = "a statement of the schema is not read, so what it makes may be missing: " + u.Why
		gaps = append(gaps, g)
	}
	addGaps(o, gaps)
	return o, nil
}

// collections answers Query.collections: every collection of the persisted data, narrowed by name and by whether a
// schema source declares it. The store calls whose accesses are not known are the answer's gaps.
func (e *Engine) collections(ctx context.Context, a map[string]any) (any, error) {
	if err := e.persistComputed(ctx); err != nil {
		return nil, err
	}
	w := when{}
	if ns := listArg(a, "named"); len(ns) > 0 {
		w["persistName"] = ns
	}
	if v, ok := a["undeclared"].(bool); ok {
		if v {
			w["collectionFlags"] = []string{"Undeclared"}
		} else {
			w["not"] = map[string]any{"collectionFlags": []string{"Undeclared"}}
		}
	}
	s, err := findStep([]string{"collection"}, w)
	if err != nil {
		return nil, err
	}
	o, err := e.list(ctx, recipe{s}, "Collection", e.collectionRow)
	if err != nil {
		return nil, err
	}
	return e.withSchemaGaps(ctx, o)
}

// storeFields answers Query.storeFields: the fields of the persisted data named ("runs.status").
func (e *Engine) storeFields(ctx context.Context, a map[string]any) (any, error) {
	if err := e.persistComputed(ctx); err != nil {
		return nil, err
	}
	w := when{}
	if ns := listArg(a, "named"); len(ns) > 0 {
		w["persistName"] = ns
	}
	s, err := findStep([]string{"store-field"}, w)
	if err != nil {
		return nil, err
	}
	o, err := e.list(ctx, recipe{s}, "StoreField", e.storeFieldRow)
	if err != nil {
		return nil, err
	}
	return e.withSchemaGaps(ctx, o)
}

// storeCallsUnread answers Query.storeCallsUnread: the store calls whose accesses are not known (their statement is
// built at run time, or not read), each with why (Op.storeOpen).
func (e *Engine) storeCallsUnread(ctx context.Context) (any, error) {
	if err := e.persistComputed(ctx); err != nil {
		return nil, err
	}
	s, err := findStep([]string{"value"}, when{"storeUnread": []string{"yes"}})
	if err != nil {
		return nil, err
	}
	o, err := e.list(ctx, recipe{s}, "Op", e.opRow)
	if err != nil {
		return nil, err
	}
	layers, err := e.layersGap(ctx)
	if err != nil {
		return nil, err
	}
	if layers != nil {
		addGaps(o, []*obj{layers})
	}
	return o, nil
}

// layersGap is the gap of every answer about the stored data of the whole program, nil for none: a layer over the store is one of the
// calls of which it is not known what they do (an object mapper, an adapter of the project's own with no implementation here), and a
// table that is only used through it is in no answer.
func (e *Engine) layersGap(ctx context.Context) (*obj, error) {
	r, err := untoldCalls(production(false))
	if err != nil {
		return nil, err
	}
	return e.untoldGap(ctx, "what is stored through a layer like an object mapper or an adapter is not here", r)
}

// withStoreGaps adds to a persisted-data answer one gap per store call whose accesses are not known, and one for the calls of which it is
// not known whether they are store calls (layersGap): the answer may lack what they touch.
func (e *Engine) withStoreGaps(ctx context.Context, o *obj) (*obj, error) {
	s, err := findStep([]string{"value"}, when{"storeUnread": []string{"yes"}})
	if err != nil {
		return nil, err
	}
	sec, err := e.rn.run(ctx, recipe{s})
	if err != nil {
		return nil, err
	}
	w := wrap(sec)
	var gaps []*obj
	for _, id := range sec.Result {
		n, ok := w.byID[id]
		if !ok {
			continue
		}
		for _, why := range attrs(n, "storeOpen") {
			reason, detail, _ := strings.Cut(why, ": ")
			g := newObj("Gap")
			g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["read"] = "store_call_not_read", reason, nilIfEmpty(place(n)), detail
			g.vals["at"] = e.short(n.Name)
			gaps = append(gaps, g)
		}
	}
	layers, err := e.layersGap(ctx)
	if err != nil {
		return nil, err
	}
	if layers != nil {
		gaps = append(gaps, layers)
	}
	if len(gaps) > 0 {
		addGaps(o, gaps)
	}
	return o, nil
}

// storeRecipe is one hop of family from h over edges whose aux has every bit of one of the bit-name sets (none: any
// edge), to nodes of kinds to.
func storeRecipe(h, family, adj string, to []string, auxAny [][]string) (recipe, error) {
	var rules []any
	base := func() map[string]any {
		return map[string]any{"via": family, "family": family, "adj": adj, "to": map[string]any{"kinds": to},
			"inLanes": []string{"value"}, "lane": "to", "stop": true}
	}
	if len(auxAny) == 0 {
		rules = append(rules, base())
	}
	for _, bits := range auxAny {
		r := base()
		r["edge"] = map[string]any{"auxAll": bits}
		rules = append(rules, r)
	}
	q := map[string]any{"ask": "follow", "direction": "forward", "lanes": []string{"value", "to"}, "rules": rules,
		"ends": []any{map[string]any{"name": "target", "inLanes": []string{"to"}, "when": map[string]any{"kinds": to}}}}
	s, err := queryStep(q, []string{h}, true)
	if err != nil {
		return nil, err
	}
	return recipe{s}, nil
}

// roleSets are the store-use roles asked, one set each (an edge holds one role).
func roleSets(roles []string) [][]string {
	var out [][]string
	for _, r := range roles {
		out = append(out, []string{r})
	}
	return out
}

// collectionRow is a collection: its name and flags, the steps that made it, its fields, and the calls touching it.
func (e *Engine) collectionRow(n *query.Node, _ *section) *obj {
	o := newObj("Collection")
	o.vals["id"] = n.ID
	o.vals["name"] = n.Name
	o.vals["flags"] = orEmpty(attrs(n, "collectionFlags"))
	o.vals["checks"] = checkRows(attrs(n, "checks"))
	o.vals["steps"] = orEmpty(attrs(n, "schemaSteps"))
	h := n.Handle
	o.lazy["fields"] = func(ctx context.Context, _ call) (any, error) {
		s, err := storedStep("collection-fields", []string{h}, true)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, recipe{s}, "StoreField", e.storeFieldRow)
	}
	o.lazy["accesses"] = func(ctx context.Context, c call) (any, error) {
		r, err := storeRecipe(h, "store-touch", "in", []string{"value"}, roleSets(listArg(c.args, "mode")))
		if err != nil {
			return nil, err
		}
		o, err := e.list(ctx, r, "Op", e.opRow)
		if err != nil {
			return nil, err
		}
		return e.withStoreGaps(ctx, o)
	}
	return o
}

// storeFieldRow is a field: its type, default, flags, allowed values and constraints, the steps that made and changed
// it, the fields it references and that reference it, and the calls using it.
func (e *Engine) storeFieldRow(n *query.Node, _ *section) *obj {
	o := newObj("StoreField")
	o.vals["id"] = n.ID
	o.vals["qualifiedName"] = n.Name
	coll, name := "", n.Name
	if i := strings.LastIndexByte(n.Name, '.'); i >= 0 {
		coll, name = n.Name[:i], n.Name[i+1:] // a field's name holds no dot; a collection's may (schema.table)
	}
	o.vals["name"] = name
	o.vals["collectionName"] = coll
	o.vals["type"] = nilIfEmpty(attr(n, "fieldType"))
	o.vals["default"] = nil
	if d := attrs(n, "fieldDefault"); len(d) > 0 {
		o.vals["default"] = d[0]
	}
	o.vals["flags"] = orEmpty(attrs(n, "fieldFlags"))
	o.vals["allowed"] = orEmpty(attrs(n, "allowed"))
	o.vals["constraints"] = orEmpty(attrs(n, "constraints"))
	o.vals["steps"] = orEmpty(attrs(n, "schemaSteps"))
	h := n.Handle
	o.lazy["references"] = func(ctx context.Context, _ call) (any, error) { return e.fieldRefs(ctx, h, query.Forward) }
	o.lazy["referencedBy"] = func(ctx context.Context, _ call) (any, error) { return e.fieldRefs(ctx, h, query.Backward) }
	// the calls using the field: a store call whose statement is not read may use it too (the answer's gaps)
	stored := func(name string) func(ctx context.Context, _ call) (any, error) {
		return func(ctx context.Context, _ call) (any, error) {
			s, err := storedStep(name, []string{h}, true)
			if err != nil {
				return nil, err
			}
			o, err := e.list(ctx, recipe{s}, "Op", e.opRow)
			if err != nil {
				return nil, err
			}
			return e.withStoreGaps(ctx, o)
		}
	}
	o.lazy["writers"] = stored("store-writers")
	o.lazy["readers"] = stored("store-readers")
	possible := func(ctx context.Context) (*query.PossibleWriters, error) {
		got, err := e.rn.rd.Kept("writesByName", func() (any, int64, error) {
			by, err := e.rn.rd.WritesByName(ctx)
			n := int64(64)
			for name, ws := range by {
				n += int64(len(name)) + 64 + 4*int64(len(ws))
			}
			return by, n, err
		})
		if err != nil {
			return nil, err
		}
		return e.rn.rd.PossibleWriters(ctx, h, got.(map[string][]uint32))
	}
	o.lazy["possibleWriters"] = func(ctx context.Context, c call) (any, error) {
		w, err := possible(ctx)
		if err != nil {
			return nil, err
		}
		return e.opsByPlace(w.Calls)(ctx, c)
	}
	o.lazy["possibleWriterCount"] = func(ctx context.Context, _ call) (any, error) {
		w, err := possible(ctx)
		if err != nil {
			return nil, err
		}
		return len(w.Calls), nil
	}
	o.lazy["namesakes"] = func(ctx context.Context, _ call) (any, error) {
		w, err := possible(ctx)
		if err != nil {
			return nil, err
		}
		return w.Namesakes, nil
	}
	o.lazy["uses"] = func(ctx context.Context, c call) (any, error) {
		r, err := storeRecipe(h, "store-use", "in", []string{"value"}, roleSets(listArg(c.args, "role")))
		if err != nil {
			return nil, err
		}
		o, err := e.list(ctx, r, "Op", e.opRow)
		if err != nil {
			return nil, err
		}
		return e.withStoreGaps(ctx, o)
	}
	return o
}

// fieldRefs are the references of field h (forward: the fields it references; backward: those referencing it),
// each with its actions.
func (e *Engine) fieldRefs(ctx context.Context, h string, dir query.Direction) ([]*obj, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "store-ref", Dir: dir}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	out := []*obj{}
	for _, ed := range s.Edges {
		n, ok := w.byID[ed.To] // the end that is not the field asked about, whichever way the answer writes the edge
		if !ok || n.Handle == h {
			if n, ok = w.byID[ed.From]; !ok || n.Handle == h {
				continue
			}
		}
		del, upd, _ := strings.Cut(ed.Form, " ")
		r := newObj("StoreReference")
		r.vals["field"] = e.storeFieldRow(n, w)
		r.vals["onDelete"], r.vals["onUpdate"] = del, upd
		out = append(out, r)
	}
	return out, nil
}

// storeUsesOf answers Op.storeUses: each field call h uses, with its role, how a key is compared, and the value
// written or compared (a parameter's operand). A call that touches a collection with every field ("*") has its touch
// row only (Op.storeTouches).
func (e *Engine) storeUsesOf(ctx context.Context, n *query.Node) ([]*obj, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{n.Handle}, Family: "store-use", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	texts := map[string][]string{}
	for _, x := range attrs(n, "storeText") {
		form, rest, ok := strings.Cut(x, "\t")
		field, text, stated := strings.Cut(rest, "\t")
		if !ok || !stated {
			return nil, fmt.Errorf("gql: a stored text %q is not a use, a field and a text", x)
		}
		texts[form+"\t"+field] = append(texts[form+"\t"+field], text)
	}
	out := []*obj{}
	for _, ed := range s.Edges {
		f, ok := w.byID[ed.To]
		if !ok || f.Handle == n.Handle {
			continue
		}
		parts := strings.Fields(ed.Form)
		if len(parts) != 4 {
			return nil, fmt.Errorf("gql: a store-use row's form %q is not role, comparison, value and element", ed.Form)
		}
		u := newObj("StoreUse")
		u.vals["field"] = e.storeFieldRow(f, w)
		u.vals["role"] = parts[0]
		u.vals["keyOp"] = nil
		if parts[1] != "None" {
			u.vals["keyOp"] = parts[1]
		}
		u.vals["value"] = nil
		if parts[2] != "None" {
			u.vals["value"] = parts[2]
		}
		u.vals["texts"] = orEmpty(texts[ed.Form+"\t"+ed.To])
		u.vals["operand"], u.vals["element"] = nil, nil
		if ed.HasSlot && ed.Slot != noSlot {
			u.vals["operand"] = int(ed.Slot)
			if el, err := strconv.Atoi(parts[3]); err != nil {
				return nil, fmt.Errorf("gql: a store-use row's form %q states no element: %w", ed.Form, err)
			} else if el > 0 {
				u.vals["element"] = el - 1
			}
		}
		out = append(out, u)
	}
	return out, nil
}

// noSlot is the stored NoIndex of a row's slot: no operand.
const noSlot = ^uint32(0)

// storeTouchesOf answers Op.storeTouches: each collection call h touches, how, and the lock its read takes.
func (e *Engine) storeTouchesOf(ctx context.Context, n *query.Node) ([]*obj, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{n.Handle}, Family: "store-touch", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	out := []*obj{}
	for _, ed := range s.Edges {
		c, ok := w.byID[ed.To]
		if !ok || c.Handle == n.Handle {
			continue
		}
		parts := strings.Fields(ed.Form)
		if len(parts) != 3 {
			return nil, fmt.Errorf("gql: a store-touch row's form %q is not mode, lock and flags", ed.Form)
		}
		t := newObj("StoreTouch")
		t.vals["collection"] = e.collectionRow(c, w)
		t.vals["mode"] = parts[0]
		t.vals["lock"] = nil
		if parts[1] != "None" {
			t.vals["lock"] = parts[1]
		}
		flags, err := strconv.Atoi(parts[2])
		if err != nil {
			return nil, fmt.Errorf("gql: a store-touch row's form %q states no flags: %w", ed.Form, err)
		}
		t.vals["every"] = flags&1 != 0
		t.vals["implied"] = flags&8 != 0             // model.AccessImplied
		t.vals["outsideTransaction"] = flags&32 != 0 // model.AccessOutsideTx
		t.vals["transactionKnown"] = flags&64 == 0   // model.AccessTxNotKnown
		t.vals["builtText"] = flags&128 != 0         // model.AccessBuiltText
		t.vals["byName"] = flags&256 != 0            // model.AccessByName
		out = append(out, t)
	}
	return out, nil
}

// storeTransactionsOf answers Op.storeTransactions: the calls beginning the transactions store call n may run in. The accesses of the
// call say whether that is known: where one does not, or none is recorded, no row is no answer, and the list has a gap.
func (e *Engine) storeTransactionsOf(ctx context.Context, n *query.Node) (any, error) {
	s, err := storedStep("store-transactions", []string{n.Handle}, true)
	if err != nil {
		return nil, err
	}
	o, err := e.list(ctx, recipe{s}, "Op", e.opRow)
	if err != nil {
		return nil, err
	}
	touches, err := e.storeTouchesOf(ctx, n)
	if err != nil {
		return nil, err
	}
	why, reason := "", "InstanceNotDecided"
	if len(touches) == 0 {
		reason = "StatementNotRead"
		why = "no access of this call to a collection is recorded, and with it not the transaction: storeOpen says why"
	}
	for _, t := range touches {
		if t.vals["transactionKnown"] == false {
			why = "which transaction the call runs in is not known: read what its receiver is"
		}
	}
	if why != "" {
		g := newObj("Gap")
		g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"], g.vals["read"] = "store_call_not_read", reason, nilIfEmpty(place(n)), nil, why
		addGaps(o, []*obj{g})
	}
	return o, nil
}

// storeOperations answers Function.storeOperations: the stored store reach from the function of handle h, ended at
// the operations it reaches that touch a collection (a store-touch row leaves them), those ends its rows; with path,
// each row's path from the function (Op.path), read off the same answer.
func (e *Engine) storeOperations(ctx context.Context, h string, a map[string]any) (any, error) {
	if err := e.persistComputed(ctx); err != nil {
		return nil, err
	}
	s, err := queryStep(map[string]any{"ask": "follow", "extends": "store-reach", "breaks+": hiddenBreaks(), "keepEnds": []string{"target"},
		"ends+": []any{map[string]any{"name": "target", "inLanes": []string{"value"}, "when": map[string]any{"kinds": []string{"value"},
			"has": []any{map[string]any{"family": "store-touch", "adj": "out"}}}}}}, []string{h}, false)
	if err != nil {
		return nil, err
	}
	path, _ := a["path"].(bool)
	s.Routes = path
	r := recipe{s}
	o, err := e.pathList(ctx, r, r, path, "Op", e.opRow)
	if err != nil {
		return nil, err
	}
	return e.withHanded(ctx, h, o)
}

// functionCollections answers Function.collections: the collections the function's calls, and the calls of every
// repository function it calls (through dispatch to the candidates, through function values), touch, by the modes asked
// (every mode by default). A call on the way of which it is not known what it runs or touches is a gap.
func (e *Engine) functionCollections(ctx context.Context, h string, a map[string]any) (any, error) {
	if err := e.persistComputed(ctx); err != nil {
		return nil, err
	}
	modes := listArg(a, "mode")
	if len(modes) == 0 {
		q := storedQuery("store-collections")
		q["breaks+"] = hiddenBreaks()
		s, err := queryStep(q, []string{h}, boolArg(a, "tests"))
		if err != nil {
			return nil, err
		}
		o, err := e.list(ctx, recipe{s}, "Collection", e.collectionRow)
		if err != nil {
			return nil, err
		}
		return e.withHanded(ctx, h, o)
	}
	// the stored reach with a touches rule per mode asked
	var rules []any
	for _, m := range modes {
		rules = append(rules, map[string]any{"via": "touches", "family": "store-touch", "adj": "out", "from": map[string]any{"kinds": []string{"value"}},
			"edge": map[string]any{"auxAll": []string{m}}, "to": map[string]any{"kinds": []string{"collection"}}, "inLanes": []string{"value"},
			"lane": "collection", "stop": true})
	}
	q := map[string]any{"ask": "follow", "extends": "store-reach", "rules+": rules, "breaks+": hiddenBreaks()}
	s, err := queryStep(q, []string{h}, boolArg(a, "tests"))
	if err != nil {
		return nil, err
	}
	o, err := e.list(ctx, recipe{s}, "Collection", e.collectionRow)
	if err != nil {
		return nil, err
	}
	return e.withHanded(ctx, h, o)
}

// withHanded adds to o, the collections or store calls of the function of handle h, a gap for each store call of its own whose statement it is handed:
// what that touches is told of the functions that hand it one (memgraph untold_call.go).
func (e *Engine) withHanded(ctx context.Context, h string, o *obj) (any, error) {
	s, err := ownedStep(h, []string{"value"}, when{"storeHanded": []string{"yes"}})
	if err != nil {
		return nil, err
	}
	got, err := e.rn.run(ctx, recipe{s})
	if err != nil {
		return nil, fmt.Errorf("gql: the statements a function is handed: %w", err)
	}
	var gaps []*obj
	for _, n := range wrap(got).results() {
		g := newObj("Gap")
		g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "store_call_not_read", "DynamicCode", nilIfEmpty(place(n)), e.short(n.Name)
		g.vals["read"] = "the statement is a parameter of this function: ask its callers for the tables they have it touch"
		gaps = append(gaps, g)
	}
	if len(gaps) > 0 {
		addGaps(o, gaps)
	}
	return o, nil
}

// checkRows are what a collection's rows must meet (nil: the index was made before that was recorded).
func checkRows(texts []string) any {
	out := []*obj{}
	list := func(s string) []string {
		if s == "" {
			return []string{}
		}
		return strings.Split(s, query.CheckItem)
	}
	for _, t := range texts {
		p := strings.Split(t, query.CheckPart)
		if len(p) != 7 {
			return nil
		}
		o := newObj("StoreCheck")
		flags := list(p[6])
		o.vals["kind"], o.vals["fields"], o.vals["values"] = p[0], list(p[1]), list(p[2])
		o.vals["condition"], o.vals["name"], o.vals["place"] = nilIfEmpty(p[3]), nilIfEmpty(p[4]), nilIfEmpty(p[5])
		o.vals["notValid"], o.vals["moreFields"] = slices.Contains(flags, "NotValid"), slices.Contains(flags, "MoreFields")
		out = append(out, o)
	}
	return out
}
