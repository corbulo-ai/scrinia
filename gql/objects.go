package gql

import (
	"cmp"
	"context"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

func (e *Engine) functionRow(n *query.Node, _ *section) *obj {
	o := newObj("Function")
	entry := attrs(n, "entryKind")
	o.vals["name"] = e.short(n.Name)
	o.vals["place"] = nilIfEmpty(place(n)) // a function outside the repository that no held library declares has none
	// a kind, a file class or a line count the node does not show was not measured (its unit's aggregate is absent,
	// its file has no class): null, never a default that would state a fact
	o.vals["kind"] = nilIfEmpty(attr(n, "callableKind"))
	// a stored entry flag the schema does not name fails the field loudly (entryKindsOf), never renders as text
	o.lazy["entry"] = func(context.Context, call) (any, error) { return entryKindsOf(entry) }
	o.lazy["entries"] = func(ctx context.Context, c call) (any, error) { return e.entries(ctx, c.args, n) }
	o.lazy["exported"] = func(context.Context, call) (any, error) {
		ks, err := entryKindsOf(entry)
		return slices.Contains(ks, "Exported"), err
	}
	o.vals["fileClass"] = nilIfEmpty(attr(n, "fileClass"))
	o.vals["complexity"] = nil
	if c, err := strconv.Atoi(attr(n, "cyclomatic")); err == nil && c > 0 {
		o.vals["complexity"] = c
	}
	o.vals["source"] = nilIfEmpty(e.source(n.File, n.Line))
	e.functionAttrFields(o, n)
	h := n.Handle
	o.lazy["callees"] = func(ctx context.Context, _ call) (any, error) { return e.callees(ctx, h) }
	o.lazy["captures"] = func(ctx context.Context, _ call) (any, error) { return e.captures(ctx, o.hops, h, "owns") }
	o.lazy["compiledIn"] = func(ctx context.Context, c call) (any, error) { return e.compiledIn(ctx, n, c.args) }
	o.lazy["callers"] = func(ctx context.Context, c call) (any, error) {
		s, err := storedStep("callers", []string{h}, boolArg(c.args, "tests"))
		if err != nil {
			return nil, err
		}
		l, err := e.list(ctx, recipe{s}, "Op", e.opRow)
		if err != nil {
			return nil, err
		}
		if err := e.openCallers(ctx, l, n, boolArg(c.args, "tests")); err != nil {
			return nil, err
		}
		return l, e.calledByName(ctx, l, n.Name, attrs(n, "language"), boolArg(c.args, "tests"), "", "")
	}
	fullName := n.Name
	o.lazy["flow"] = func(ctx context.Context, c call) (any, error) { return e.flow(ctx, c.args, fullName, h) }
	o.lazy["heldAtEntry"] = func(ctx context.Context, _ call) (any, error) { return e.heldLocks(ctx, n) }
	o.lazy["collections"] = func(ctx context.Context, c call) (any, error) { return e.functionCollections(ctx, h, c.args) }
	o.lazy["storeOperations"] = func(ctx context.Context, c call) (any, error) { return e.storeOperations(ctx, h, c.args) }
	o.lazy["transitiveCallers"] = func(ctx context.Context, c call) (any, error) {
		return e.transitiveCallers(ctx, h, boolArg(c.args, "tests"))
	}
	o.lazy["transitiveCallees"] = func(ctx context.Context, c call) (any, error) {
		return e.transitiveCallees(ctx, h, boolArg(c.args, "tests"))
	}
	o.lazy["routes"] = func(ctx context.Context, _ call) (any, error) { return e.handlerRoutes(ctx, h) }
	o.lazy["startedBy"] = func(ctx context.Context, c call) (any, error) { return e.startedBy(ctx, h, c) }
	o.lazy["reachable"] = func(ctx context.Context, c call) (any, error) { return e.reachable(ctx, h, c.asks) }
	o.lazy["recovered"] = func(ctx context.Context, _ call) (any, error) { return e.verdict(ctx, "recovered", h) }
	language := attr(n, "language")
	o.lazy["callerTests"] = func(ctx context.Context, _ call) (any, error) { return e.callerTests(ctx, h, language) }
	o.lazy["guards"] = func(ctx context.Context, c call) (any, error) {
		return e.guards(ctx, h, strArg(c.args, "kind"), subjectFunction)
	}
	o.lazy["then"] = func(ctx context.Context, c call) (any, error) {
		args := maps.Clone(c.args)
		args["fromEntry"] = true
		if cut, _ := args["before"].(map[string]any); strArg(cut, "same") != "" {
			return nil, refuse("before: same is about the object of the operation asked: a function's paths start at none")
		}
		return e.then(ctx, h, args)
	}
	o.lazy["ops"] = func(ctx context.Context, c call) (any, error) { return e.ops(ctx, c.args, n) }
	o.lazy["regions"] = func(ctx context.Context, c call) (any, error) { return e.regions(ctx, c.args, n) }
	o.lazy["exits"] = func(ctx context.Context, c call) (any, error) { return e.exits(ctx, c.args, n) }
	o.lazy["loops"] = func(ctx context.Context, c call) (any, error) { return e.loops(ctx, c.args, n) }
	o.lazy["returned"] = func(ctx context.Context, _ call) (any, error) {
		s, err := queryStep(storedQuery("returned"), []string{h}, false)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, recipe{s}, "Op", e.opRow)
	}
	o.lazy["reachedByInput"] = func(ctx context.Context, c call) (any, error) { return e.inputReach(ctx, h, c.args) }
	o.lazy["advisories"] = func(context.Context, call) (any, error) { return advisoriesOf(n) }
	o.lazy["types"] = func(ctx context.Context, _ call) (any, error) { return e.declaredTypes(ctx, h) }
	o.lazy["similar"] = func(ctx context.Context, _ call) (any, error) { return e.similar(ctx, h) }
	e.signatureFields(o, n)
	return o
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// closerNames are the Closer values of the held closer attribute's; a node with none (no send) has no entry: null.
var closerNames = map[string]any{"closed": "Closed", "never_closed": "NeverClosed", "unknown": "Unknown"}

func (e *Engine) opRow(n *query.Node, _ *section) *obj {
	o := newObj("Op")
	o.vals["place"] = place(n)
	o.vals["way"] = (*obj)(nil)
	if number, of, first := wayOf(n); first != "" {
		w := newObj("Way")
		w.vals["number"], w.vals["of"] = number, of
		o.vals["way"] = w
	}
	o.vals["op"] = nilIfEmpty(attr(n, "op"))
	// none is the empty list; an operation of a function whose facts are absent states none of them: null
	// (memgraph held_n3.go effectsNotStated)
	o.vals["effect"], o.vals["writes"], o.vals["reads"], o.vals["mayPanic"] = nil, nil, nil, nil
	if attr(n, "effectsNotStated") != "yes" {
		o.vals["effect"] = orEmpty(attrs(n, "labels"))
		o.vals["writes"] = orEmpty(attrs(n, "writes"))
		o.vals["reads"] = orEmpty(attrs(n, "reads"))
		o.vals["mayPanic"] = orEmpty(attrs(n, "mayPanic"))
	}
	if keys := attrs(n, query.AttrCalleeOtherVersion); len(keys) > 0 {
		o.lazy["otherVersion"] = func(ctx context.Context, _ call) (any, error) { return e.libraryRead(ctx, keys[0]) }
	} else {
		o.vals["otherVersion"] = (*obj)(nil)
	}
	o.vals["mode"] = nilIfEmpty(attr(n, "callMode"))
	o.vals["literal"] = nilIfEmpty(attr(n, "lit"))
	o.vals["open"] = nilIfEmpty(attr(n, "opOpen"))
	o.vals["callbacksOpen"] = nilIfEmpty(attr(n, "callbacksOpen"))
	// a cut row of an unknown status shows the kind's zero name: how the call leaves is not known, noReturnOpen says why
	o.vals["noReturn"] = nil
	if k := attr(n, "noReturn"); k != "" && k != "Invalid" {
		o.vals["noReturn"] = k
	}
	o.vals["noReturnOpen"] = nilIfEmpty(attr(n, "noReturnOpen"))
	o.vals["closer"] = closerNames[attr(n, "closer")]
	o.vals["closerOpen"] = nilIfEmpty(attr(n, "closerOpen"))
	o.vals["source"] = nilIfEmpty(e.source(n.File, n.Line))
	o.vals["libraryFact"] = orEmpty(attrs(n, "libSlice"))
	o.lazy["libraryWrites"] = func(ctx context.Context, _ call) (any, error) { return e.libraryWrites(ctx, n) }
	e.opCallRoles(o, n)
	e.ownObjectFields(o, n)
	o.vals["library"] = (*obj)(nil)
	o.vals["path"] = (*obj)(nil) // a reach(path: true) row's own (pathRow)
	if hops, facts, gaps := attrs(n, "libHop"), attrs(n, "libFact"), attrs(n, "libGap"); len(hops)+len(facts)+len(gaps) > 0 {
		lc := newObj("LibraryCall")
		lc.vals["hops"], lc.vals["facts"], lc.vals["gaps"] = orEmpty(hops), orEmpty(facts), orEmpty(gaps)
		o.vals["library"] = lc
	}
	h := n.Handle
	o.vals["field"] = (*obj)(nil)
	if f := attr(n, "field"); f != "" {
		delete(o.vals, "field")
		o.lazy["field"] = func(ctx context.Context, _ call) (any, error) { return e.fieldOf(ctx, o.hops, h, f) }
	} else if _, v, ok := strings.Cut(attr(n, "globalSymbol"), " "); ok { // "Kind name"
		delete(o.vals, "field")
		o.lazy["field"] = func(ctx context.Context, _ call) (any, error) { return e.variableOf(ctx, o.hops, h, v) }
	}
	o.vals["dispatch"] = dispatchKinds[attr(n, "dispatch")]
	via := attrs(n, "dispatchType")
	o.lazy["dispatchTypes"] = func(ctx context.Context, _ call) (any, error) { return e.typesNamed(ctx, via) }
	o.lazy["standsBehind"] = func(ctx context.Context, _ call) (any, error) { return e.standsBehind(ctx, h) }
	o.lazy["owner"] = func(ctx context.Context, _ call) (any, error) { return e.owner(ctx, o.hops, h) }
	o.lazy["callee"] = func(ctx context.Context, _ call) (any, error) {
		c, err := e.calleeOf(ctx, o.callees, h)
		if err != nil {
			return nil, err
		}
		return c.fs, nil
	}
	o.lazy["calleeComplete"] = func(ctx context.Context, _ call) (any, error) {
		c, err := e.calleeOf(ctx, o.callees, h)
		if err != nil {
			return nil, err
		}
		return len(c.gaps) == 0, nil
	}
	o.lazy["calleeGaps"] = func(ctx context.Context, _ call) (any, error) {
		c, err := e.calleeOf(ctx, o.callees, h)
		if err != nil {
			return nil, err
		}
		if c.gaps == nil {
			return []*obj{}, nil
		}
		return c.gaps, nil
	}
	o.lazy["calleeOnlyOtherModules"] = func(ctx context.Context, _ call) (any, error) {
		c, err := e.calleeOf(ctx, o.callees, h)
		if err != nil {
			return nil, err
		}
		return namesOrNil(otherModulesOf(c.gaps)), nil
	}
	o.lazy["calleeCount"] = func(ctx context.Context, _ call) (any, error) {
		c, err := e.calleeOf(ctx, o.callees, h)
		if err != nil || len(c.gaps) > 0 {
			return (*obj)(nil), err // an open call's count is not known: null, never what it lists
		}
		return calleeCount(ctx, c.fs)
	}
	subject := opSubject(n)
	o.lazy["guards"] = func(ctx context.Context, c call) (any, error) {
		return e.guards(ctx, h, strArg(c.args, "kind"), subject)
	}
	o.lazy["then"] = func(ctx context.Context, c call) (any, error) { return e.then(ctx, h, c.args) }
	o.lazy["origins"] = func(ctx context.Context, c call) (any, error) { return e.origins(ctx, h, c.args) }
	o.lazy["reach"] = func(ctx context.Context, c call) (any, error) {
		starts, err := e.valuesOf(ctx, h)
		if err != nil {
			return nil, err
		}
		s, err := queryStep(wholeFlow(storedQuery("reach"), "Op.reach lists every place the value goes"), starts, false)
		if err != nil {
			return nil, err
		}
		path, _ := c.args["path"].(bool)
		s.Routes = path
		r := recipe{s}
		return e.pathList(ctx, r, r, path, "Op", e.opRow)
	}
	o.lazy["resultUsed"] = func(ctx context.Context, _ call) (any, error) { return e.resultUsed(ctx, h) }
	o.lazy["sameOperands"] = func(ctx context.Context, _ call) (any, error) { return e.sameOperands(ctx, h) }
	o.lazy["couldArrive"] = func(ctx context.Context, _ call) (any, error) { return e.couldArrive(ctx, o.hops, h) }
	if attr(n, "op") == "Closure" {
		o.lazy["captures"] = func(ctx context.Context, _ call) (any, error) { return e.captures(ctx, o.hops, h, "link") }
	} else {
		o.vals["captures"] = []*obj{}
	}
	o.lazy["events"] = func(ctx context.Context, _ call) (any, error) { return e.eventsOf(ctx, n) }
	o.lazy["callbacks"] = func(ctx context.Context, _ call) (any, error) { return e.callbacksOf(ctx, o.hops, n) }
	o.lazy["invokes"] = func(ctx context.Context, _ call) (any, error) {
		s, err := storedStep("invokes", []string{h}, false)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, recipe{s}, "Function", e.functionRow)
	}
	o.lazy["overflowIn"] = func(ctx context.Context, c call) (any, error) { return e.overflowIn(ctx, n, c.args) }
	o.lazy["heldLocks"] = func(ctx context.Context, _ call) (any, error) { return e.heldLocks(ctx, n) }
	o.lazy["changesInside"] = func(ctx context.Context, _ call) (any, error) { return e.changesInside(ctx, n) }
	o.vals["storeOpen"] = orEmpty(attrs(n, "storeOpen"))
	o.vals["storeImplied"] = orEmpty(attrs(n, "storeImplied"))
	o.lazy["storeUses"] = func(ctx context.Context, _ call) (any, error) { return e.storeUsesOf(ctx, n) }
	o.lazy["storeTouches"] = func(ctx context.Context, _ call) (any, error) { return e.storeTouchesOf(ctx, n) }
	o.lazy["storeTransactions"] = func(ctx context.Context, _ call) (any, error) { return e.storeTransactionsOf(ctx, n) }
	o.lazy["happensBefore"] = func(ctx context.Context, c call) (any, error) { return e.happensBefore(ctx, n, c.args) }
	e.opExprFields(o, n)
	o.lazy["arguments"] = func(ctx context.Context, _ call) (any, error) { return e.arguments(ctx, n) }
	o.lazy["parameter"] = func(ctx context.Context, _ call) (any, error) {
		switch {
		case attr(n, "op") != "Param":
			return (*obj)(nil), nil
		case attr(n, "paramKind") != "":
			return e.parameterRow(n, nil), nil // a body-local parameter: its own op holds its facts
		}
		return e.parameterOf(ctx, h)
	}
	o.lazy["recovered"] = func(ctx context.Context, _ call) (any, error) { return e.verdict(ctx, "recovered", h) }
	o.lazy["assess"] = func(ctx context.Context, c call) (any, error) {
		a := newObj("Assessment")
		var err error
		if a.vals["reachable"], err = e.ownerVerdict(ctx, o.hops, h); err != nil {
			return nil, err
		}
		if a.vals["guards"], err = e.guards(ctx, h, "Any", subjectNone); err != nil {
			return nil, err
		}
		a.vals["origins"] = (*obj)(nil) // without argument there is no origin axis
		if c.args["argument"] != nil {
			if a.vals["origins"], err = e.origins(ctx, h, c.args); err != nil {
				return nil, err
			}
		}
		if a.vals["recovered"], err = e.verdict(ctx, "recovered", h); err != nil {
			return nil, err
		}
		return a, nil
	}
	return o
}

func (e *Engine) fieldRow(n *query.Node, _ *section) *obj {
	o := newObj("Field")
	o.vals["name"] = e.short(n.Name)
	o.vals["place"] = nilIfEmpty(place(n))
	h := n.Handle
	o.lazy["readers"] = func(ctx context.Context, _ call) (any, error) { return e.accesses(ctx, h, "readers") }
	o.lazy["writers"] = func(ctx context.Context, _ call) (any, error) { return e.accesses(ctx, h, "writers") }
	o.lazy["types"] = func(ctx context.Context, _ call) (any, error) { return e.declaredTypes(ctx, h) }
	visibilityFields(o, n)
	o.vals["kind"] = nilIfEmpty(attr(n, "storage"))
	// a declaration whose value is not a literal, or not recorded, shows none (memgraph variables.go)
	var value *string
	if vs := attrs(n, "declValue"); len(vs) == 1 {
		o.vals["value"], value = vs[0], &vs[0]
	} else {
		o.vals["value"] = nil
	}
	o.lazy["literals"] = func(ctx context.Context, c call) (any, error) {
		if value == nil && attr(n, "valueRecorded") != "yes" {
			return nil, refuse("%s: this generation does not record the values declarations state", e.short(n.Name))
		}
		w := production(boolArg(c.args, "tests"))
		w["ops"] = []string{"Literal"}
		if value != nil {
			w["lit"] = []any{literalValue(*value)}
		} else {
			w["name"] = nameOf("path", "$.^") // it states no literal value: no literal is its value (a path no file has)
		}
		// not one naming a constant (folded from it), nor the declaration's own initialiser (the write of it)
		own := map[string]any{"ops": []string{"GlobalWrite"}, "has": []any{map[string]any{"family": "link", "adj": "out",
			"to": map[string]any{"kinds": []string{"decl"}, "name": nameOf("decl", "^"+regexp.QuoteMeta(n.Name)+"$")}}}}
		w["hasNot"] = []any{map[string]any{"family": "constant-of", "adj": "out"},
			map[string]any{"family": "operand", "adj": "out", "to": own}}
		s, err := findStep([]string{"value"}, w)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, recipe{s}, "Op", e.opRow)
	}
	o.lazy["readOnly"] = func(context.Context, call) (any, error) { return yesNoAttr(n, "readOnly") }
	return o
}

// fieldOf is the field operation h reads or writes, named member as the operation names it: the declaration its
// stored link row names, with that declaration's place, readers and writers. An access no stored row links to a
// declaration (its type is not known) is the member's name alone: its readers and writers are not held, and say so.
func (e *Engine) fieldOf(ctx context.Context, b *hopBatch, h, member string) (*obj, error) {
	o, _, err := e.linked(ctx, b, h)
	if err != nil {
		return nil, err
	}
	if o == nil {
		return notLinked(member), nil
	}
	o.vals["name"] = member
	return o, nil
}

// variableOf is the variable or constant declared outside functions that operation h reads, writes or takes the address
// of, named as fields names it. One outside the repository has no declaration here that names it, so it has the name the
// operation states.
func (e *Engine) variableOf(ctx context.Context, b *hopBatch, h, name string) (*obj, error) {
	o, of, err := e.linked(ctx, b, h)
	if err != nil {
		return nil, err
	}
	if o == nil {
		return notLinked(e.short(name)), nil
	}
	if of == nodeDeclaration {
		o.vals["name"] = e.short(name)
	}
	return o, nil
}

// nodeDeclaration is the kind of a declaration outside the repository.
const nodeDeclaration query.NodeKind = "declaration"

// linked is the declaration that operation h's stored link row names, and its kind; nil where no row links it to one. The
// row runs as the value does: from the declaration to a read of it, from a write to the declaration. Read with the rows
// of batch b (nil: h alone).
func (e *Engine) linked(ctx context.Context, b *hopBatch, h string) (*obj, query.NodeKind, error) {
	for _, dir := range []query.Direction{query.Backward, query.Forward} {
		edges, err := e.hopEdges(ctx, b, h, "link", dir)
		if err != nil {
			return nil, "", err
		}
		for _, x := range edges {
			switch x.node.Kind {
			case query.NodeField, query.NodeGlobal, query.NodeConstant, nodeDeclaration:
				return e.fieldRow(x.node, nil), x.node.Kind, nil
			}
		}
	}
	return nil, "", nil
}

// notLinked is what an access no stored row links to a declaration names.
func notLinked(name string) *obj {
	o := newObj("Field")
	o.vals["name"], o.vals["place"], o.vals["visibility"], o.vals["visibleIn"] = name, nil, nil, nil
	o.vals["kind"], o.vals["value"], o.vals["readOnly"] = nil, nil, nil // what a declaration says, and none is known
	for _, side := range []string{"readers", "writers"} {
		o.lazy[side] = func(context.Context, call) (any, error) {
			return nil, refuse("no stored row links this access of %s to a declaration: its %s are not held", name, side)
		}
	}
	o.lazy["types"] = func(context.Context, call) (any, error) {
		return nil, refuse("no stored row links this access of %s to a declaration: its declared type is not held", name)
	}
	return o
}

// accesses is a declaration's stored readers or writers answer: each states only its own side's rules and its own
// accessor-set break, so a writer set left open makes no reader answer incomplete.
func (e *Engine) accesses(ctx context.Context, h, side string) (any, error) {
	s, err := storedStep(side, []string{h}, false)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, recipe{s}, "Op", e.opRow)
}

func (e *Engine) predicateRow(n *query.Node, _ *section) *obj {
	o := newObj("Condition")
	o.vals["place"] = place(n)
	o.vals["kind"] = nilIfEmpty(attr(n, "pred"))
	o.vals["literal"] = nilIfEmpty(attr(n, "lit"))
	// a listed test guards no row: it is on no branch and at no call distance
	o.vals["when"], o.vals["distance"], o.vals["calls"] = nil, nil, []*obj{}
	o.vals["source"] = nilIfEmpty(e.source(n.File, n.Line))
	h := n.Handle
	o.lazy["tests"] = func(ctx context.Context, _ call) (any, error) { return e.tested(ctx, h) }
	e.conditionFields(o, n)
	return o
}

// tested is the value test h tests: the end of its stored operand row at slot 0 (its subject; slot 1 is the value it
// compares with). A compound test (a negation, a conjunction) tests no value: its operands are tests.
func (e *Engine) tested(ctx context.Context, h string) ([]*obj, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "pred-operand", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	out := []*obj{}
	for _, ed := range s.Edges {
		if !ed.HasSlot || ed.Slot != 0 {
			continue
		}
		if v, ok := w.byID[ed.To]; ok && v.Handle != h {
			out = append(out, e.opRow(v, w))
		}
	}
	return out, nil
}

func (e *Engine) fileRow(n *query.Node, _ *section) *obj {
	o := newObj("File")
	o.vals["path"] = n.Name
	o.vals["class"] = nilIfEmpty(attr(n, "fileClass"))
	o.vals["language"] = nilIfEmpty(attr(n, "language"))
	originField(o, n)
	fileAttrFields(o, n)
	o.vals["imports"] = []string(nil) // not recorded: the file's fragment does not state its imports
	if attr(n, "importCount") != "" {
		o.vals["imports"] = append([]string{}, attrs(n, "imports")...)
	}
	h := n.Handle
	o.lazy["functions"] = func(ctx context.Context, _ call) (any, error) { return e.fileFunctions(ctx, h) }
	return o
}

// fileFunctions are the functions declared in file node h, whatever the class of the file: the question named it. One
// hop of in-file from the file, never a find over every callable by the file's path.
func (e *Engine) fileFunctions(ctx context.Context, h string) (any, error) {
	declared, err := fileDeclaredStep(h)
	if err != nil {
		return nil, err
	}
	s, err := findStep([]string{"callable"}, production(true))
	if err != nil {
		return nil, err
	}
	return e.list(ctx, asked(declared, recipe{s}), "Function", e.functionRow)
}

// routeRow reads the route's handler, middleware and registration from the routes answer's own edges.
func (e *Engine) routeRow(n *query.Node, s *section) *obj {
	o := newObj("Route")
	o.vals["ownRouter"], o.vals["inputs"], o.vals["leftOut"] = false, routeInputs(n), []string{}
	o.lazy["options"] = optionsOf(n, "statedOptions")
	if attr(n, "ownRoute") == "yes" {
		return e.ownRouteRow(o, n)
	}
	o.vals["handler"] = (*obj)(nil)
	var at *query.Node
	for _, ed := range s.Edges {
		if ed.From != n.ID {
			continue
		}
		t, ok := s.byID[ed.To]
		if !ok {
			continue
		}
		switch {
		case ed.Kind == "handler" && t.Kind == query.NodeCallable:
			o.vals["handler"] = e.functionRow(t, s)
		case ed.Kind == "handler value":
			at = t
		}
	}
	o.vals["handlerOrigins"] = (*obj)(nil)
	if at != nil {
		value := at.Handle
		delete(o.vals, "handlerOrigins")
		o.lazy["handlerOrigins"] = func(ctx context.Context, _ call) (any, error) {
			return e.origins(ctx, value, map[string]any{"path": true})
		}
	}
	rows := frontRows(n)
	o.lazy["middleware"] = func(ctx context.Context, _ call) (any, error) { return e.middleware(ctx, rows) }
	o.lazy["front"] = func(ctx context.Context, _ call) (any, error) { return e.front(ctx, rows) }
	// the chain's facts (memgraph chainCompleteness, chainOpen): Exact or ClosedSet (each router's chain) is all of it
	compl := attr(n, "chainCompleteness")
	o.vals["middlewareComplete"] = compl == "Exact" || compl == "ClosedSet"
	why := e.frontOpen(n)
	o.vals["middlewareOpen"] = orEmpty(why)
	if len(why) > 0 {
		o.vals["middlewareComplete"] = false
	}
	// instPath: a call of a wrapper; pathParts: a path that is no constant, on a router whose own path is not known
	path := orDefault(orDefault(orDefault(attr(n, "fullPath"), attr(n, "entryPath")), attr(n, "instPath")), attr(n, "pathParts"))
	if path == "" && attr(n, "item") == "Serve" {
		path = "<server: serves a handler set elsewhere>"
	}
	o.vals["path"] = nilIfEmpty(path)
	o.vals["paths"] = routePaths(n, path)
	o.vals["method"] = orDefault(orDefault(orDefault(attr(n, "entryMethod"), attr(n, "method")), attr(n, "instMethod")), "None")
	if o.vals["method"] == "Invalid" {
		// the stored method is the enum's zero value: a name this reader does not know (a generation read by other
		// names), which is no method the schema states
		o.vals["method"] = nil
	}
	o.vals["methods"] = []string{}
	if m := o.vals["method"]; m != nil && m != "None" {
		o.vals["methods"] = []string{m.(string)}
	}
	o.vals["place"] = e.short(n.Name)
	switch {
	case n.Kind == query.NodeValue: // a call of a wrapper whose registration it reaches
		o.vals["place"] = place(n)
	case n.File != "": // the registration's call: where the route is registered (a decorator's line)
		o.vals["place"] = place(n)
	case at != nil && at.File != "":
		o.vals["place"] = place(at)
	}
	return o
}

// ownRouteRow is the route that call n registers with a router of the program's own (memgraph own_routes.go).
func (e *Engine) ownRouteRow(o *obj, n *query.Node) *obj {
	o.vals["ownRouter"], o.vals["place"] = true, place(n)
	o.vals["path"], o.vals["method"] = nilIfEmpty(attr(n, "ownRoutePath")), "None"
	methods := attrs(n, "ownRouteMethod")
	if len(methods) == 1 {
		o.vals["method"] = methods[0]
	} else if len(methods) > 1 {
		o.vals["method"] = nil
	}
	o.vals["methods"] = append([]string{}, methods...)
	rows, open := frontRowsOf(n, "ownRouteFront"), e.frontOpen(n)
	o.lazy["middleware"] = func(ctx context.Context, _ call) (any, error) { return e.middleware(ctx, rows) }
	o.lazy["front"] = func(ctx context.Context, _ call) (any, error) { return e.front(ctx, rows) }
	o.vals["middlewareComplete"], o.vals["middlewareOpen"] = len(open) == 0, orEmpty(open)
	o.vals["ownRouter"] = attr(n, "ownRouteLibrary") == ""
	o.vals["leftOut"] = orEmpty(attrs(n, "ownRouteLeft"))
	o.vals["paths"] = orEmpty(attrs(n, "ownRoutePaths"))
	if len(attrs(n, "ownRoutePaths")) == 0 {
		o.vals["paths"] = orEmpty(routePaths(n, attr(n, "ownRoutePath")))
	}
	o.lazy["options"] = optionsOf(n, "ownRouteOption")
	o.vals["handler"], o.vals["handlerOrigins"] = (*obj)(nil), (*obj)(nil)
	if h := attr(n, "ownRouteHandler"); h != "" {
		delete(o.vals, "handler")
		o.lazy["handler"] = func(ctx context.Context, _ call) (any, error) {
			ns, err := fromEngine(e.rn.rd.Get(ctx, []string{h}))
			if err != nil || len(ns) == 0 {
				return nil, err
			}
			return e.functionRow(&ns[0], nil), nil
		}
	}
	return o
}

// frontRow is one thing in front of a route, as the graph's front attribute states it.
type frontRow struct {
	handle, library, at, refuses string
	where                        []string
	held                         string
	reads                        []string
}

// optionsOf are the values attribute states of route n, those alone whose name contains the argument named.
func optionsOf(n *query.Node, attribute string) func(context.Context, call) (any, error) {
	return func(_ context.Context, c call) (any, error) {
		named, out := strArg(c.args, "named"), []string{}
		for _, v := range attrs(n, attribute) {
			if name, _, _ := strings.Cut(v, "="); strings.Contains(name, named) {
				out = append(out, v)
			}
		}
		return out, nil
	}
}

// routeInputs are what the registration of a route gives its handler's parameters of the request.
func routeInputs(n *query.Node) []*obj {
	type row struct {
		at           int
		source, name string
	}
	var rows []row
	for _, t := range attrs(n, "requestInputs") {
		p := strings.Split(t, query.FrontPart)
		at, err := strconv.Atoi(p[0])
		if err != nil || len(p) != 3 {
			continue
		}
		rows = append(rows, row{at, p[1], p[2]})
	}
	slices.SortFunc(rows, func(a, b row) int {
		return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.source, b.source), cmp.Compare(a.name, b.name))
	})
	out := make([]*obj, 0, len(rows))
	for _, r := range rows {
		o := newObj("RouteInput")
		o.vals["position"], o.vals["source"], o.vals["name"] = r.at, r.source, nilIfEmpty(r.name)
		out = append(out, o)
	}
	return out
}

func frontRows(n *query.Node) []frontRow { return frontRowsOf(n, "front") }

func frontRowsOf(n *query.Node, attribute string) []frontRow {
	var out []frontRow
	texts := slices.Clone(attrs(n, attribute))
	place := func(t string) int { k, _ := strconv.Atoi(t[:strings.IndexByte(t, query.FrontPart[0])]); return k }
	slices.SortFunc(texts, func(a, b string) int { return cmp.Compare(place(a), place(b)) })
	for _, t := range texts {
		p := strings.Split(t, query.FrontPart)
		r := frontRow{handle: p[1], library: p[2], at: p[3], refuses: p[4]}
		if p[5] != "" {
			r.where = strings.Split(p[5], ", ")
		}
		if len(p) > 6 {
			r.held = p[6]
		}
		if len(p) > 7 && p[7] != "" {
			r.reads = strings.Split(p[7], ", ")
		}
		out = append(out, r)
	}
	return out
}

// frontOpen are the reasons for which what stands in front of route n may be more than is listed.
func (e *Engine) frontOpen(n *query.Node) []string {
	if attr(n, "ownRoute") != "" {
		if attr(n, "ownRouteLibrary") == "" {
			return []string{"the program's own router: what it runs before the handler is not read"}
		}
		return slices.Clone(attrs(n, "ownRouteOpen"))
	}
	out := slices.Clone(attrs(n, "chainOpen"))
	if attr(n, "chainCompleteness") == "" && attr(n, "instPath") != "" {
		out = append(out, "registered by a call of a function of the program: what runs in front is read for that function's own registration, not for each call")
	}
	return append(out, e.checksUnread[n.File]...) // read before the list is made (routeList)
}

// routePaths are the full paths route n is served under; path alone where none is stated.
func routePaths(n *query.Node, path string) []string {
	out := slices.Clone(attrs(n, "fullPath"))
	if len(out) == 0 && path != "" {
		out = []string{path}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// front is what certainly runs in front of a route, in the order it runs.
func (e *Engine) front(ctx context.Context, rows []frontRow) (any, error) {
	fns, err := e.frontFunctions(ctx, rows)
	if err != nil {
		return nil, err
	}
	out := make([]*obj, 0, len(rows))
	for _, r := range rows {
		o := newObj("RouteFront")
		o.vals["function"], o.vals["library"], o.vals["place"] = (*obj)(nil), nilIfEmpty(r.library), r.at
		if f, ok := fns[r.handle]; ok {
			o.vals["function"] = f
		}
		o.vals["refuses"] = map[string]any{"FrontYes": true, "FrontNo": false}[r.refuses]
		o.vals["where"], o.vals["name"], o.vals["readsPath"] = orEmpty(r.where), nilIfEmpty(r.held), orEmpty(r.reads)
		out = append(out, o)
	}
	return out, nil
}

// middleware are the repository's functions among them, each once.
func (e *Engine) middleware(ctx context.Context, rows []frontRow) (any, error) {
	fns, err := e.frontFunctions(ctx, rows)
	if err != nil {
		return nil, err
	}
	out, seen := []*obj{}, map[string]bool{}
	for _, r := range rows {
		if f, ok := fns[r.handle]; ok && !seen[r.handle] {
			seen[r.handle] = true
			out = append(out, f)
		}
	}
	return out, nil
}

func (e *Engine) frontFunctions(ctx context.Context, rows []frontRow) (map[string]*obj, error) {
	var hs []string
	for _, r := range rows {
		if r.handle != "" && !slices.Contains(hs, r.handle) {
			hs = append(hs, r.handle)
		}
	}
	out := map[string]*obj{}
	if len(hs) == 0 {
		return out, nil
	}
	ns, err := fromEngine(e.rn.rd.Get(ctx, hs))
	if err != nil {
		return nil, err
	}
	for i := range ns {
		out[ns[i].Handle] = e.functionRow(&ns[i], nil)
	}
	return out, nil
}
