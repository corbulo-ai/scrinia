package gql

import (
	"context"
	"fmt"
	"maps"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// How many at once: the number a call or a channel make states (Op.size), and the most rounds each loop
// around an operation makes (Op.loops). The number is an operand with origins; what zero, a number below zero and no
// number mean is what the callee's rule says of it (model.EffectSize…).

const (
	sizeRole      = "EffectSize"
	neverLimited  = "EffectSizeNeverLimited"
	negativeRole  = "EffectSizeNegativeUnlimited"
	limitNumber   = "Number"
	limitZero     = "Zero"
	limitNone     = "Unlimited"
	limitLibrary  = "Automatic"
	limitUnknown  = "Unknown"
	originComplex = "Operator"
)

// madeLimit is what an object has until a size is set on it, by the role its maker's rule states (attribute madeSize).
var madeLimit = map[string]string{"EffectSizeUnlimited": limitNone, "EffectSizeAutomatic": limitLibrary, neverLimited: limitNone}

// meaning is what a number of a kind says: zero, a number below zero, and no number at all (nil, None, undefined).
type meaning struct{ zero, negative, absent string }

// sizeOf answers Op.size for op node n; nil where the operation states none.
func (e *Engine) sizeOf(ctx context.Context, n *query.Node) (any, error) {
	none := (*obj)(nil)
	switch attr(n, "op") {
	case "ChanMake":
		of, w, err := e.operandIn(ctx, n.Handle, "operand", query.Backward, "RoleSize")
		if err != nil {
			return nil, err
		}
		if of == nil { // no capacity: a send waits for its receive
			return e.fixedLimit(n.Handle, limitZero), nil
		}
		return e.limit(ctx, of, w, meaning{limitZero, limitUnknown, limitUnknown})
	case "Call":
	default:
		return none, nil
	}
	if made := attr(n, "madeSize"); made != "" {
		is, ok := madeLimit[made]
		if !ok {
			return nil, defect("call %s makes an object of size %q, which has no Limit", n.ID, made)
		}
		o := e.fixedLimit(n.Handle, is)
		if made == neverLimited {
			return o, nil
		}
		o.lazy["setAgain"] = func(ctx context.Context, _ call) (any, error) { return e.sizeSetters(ctx, n, nil) }
		return o, nil
	}
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{n.Handle}, Family: "effect-operand", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	var of *query.Node
	m := meaning{limitZero, limitUnknown, limitUnknown}
	for _, ed := range s.Edges {
		switch ed.Form {
		case sizeRole:
			of = w.byID[ed.To]
		case negativeRole:
			m.negative = limitNone
		}
	}
	if of == nil {
		return none, nil
	}
	o, err := e.limit(ctx, of, w, m)
	if err != nil {
		return nil, err
	}
	receiver, _, err := e.operandIn(ctx, n.Handle, "operand", query.Backward, "RoleReceiver")
	if err != nil {
		return nil, err
	}
	if receiver != nil { // else the call makes the object with the size it keeps (model.EffectSize)
		o.lazy["setAgain"] = func(ctx context.Context, _ call) (any, error) { return e.sizeSetters(ctx, n, receiver) }
	}
	return o, nil
}

// fixedLimit is a Limit no operand states, of the operation or loop of handle h, that no call sets again.
func (e *Engine) fixedLimit(h, is string) *obj {
	o := newObj("Limit")
	o.vals["is"] = []string{is}
	o.vals["of"], o.vals["origins"], o.vals["excluded"] = (*obj)(nil), (*obj)(nil), []*obj{}
	o.lazy["setAgain"] = func(ctx context.Context, _ call) (any, error) { return e.neverSetAgain(ctx, h) }
	return o
}

// limit is the Limit whose number is the value of node of, of section w, where a number of a kind means m.
func (e *Engine) limit(ctx context.Context, of *query.Node, w *section, m meaning) (*obj, error) {
	is, excluded, err := e.numberIs(ctx, m, of.Handle)
	if err != nil {
		return nil, err
	}
	o := e.fixedLimit(of.Handle, "")
	delete(o.vals, "excluded")
	o.lazy["excluded"] = func(context.Context, call) (any, error) { return excluded(), nil }
	o.vals["is"], o.vals["of"] = is, e.opRow(of, w)
	h := of.Handle
	delete(o.vals, "origins")
	o.lazy["origins"] = func(ctx context.Context, _ call) (any, error) { return e.origins(ctx, h, nil) }
	return o, nil
}

// numberIs says what the values of handles hs are as a size: of each constant that reaches one unchanged, and Unknown where
// some origin is no constant, is not known, or reaches it only through a computation (an operator, a library call): then
// its origins are those of what the number is made from, never the number. A constant that a test rules out on every way it takes
// (0, read only where the number is above 0) is not one of them: excluded gives those, with the tests.
func (e *Engine) numberIs(ctx context.Context, m meaning, hs ...string) (is []string, excluded func() []*obj, _ error) {
	s, err := e.originsOf(ctx, hs...)
	if err != nil {
		return nil, nil, err
	}
	stored, err := e.storedAsGiven(ctx, s)
	if err != nil {
		return nil, nil, err
	}
	same, computed := unchanged(s, stored, nil, hs...)
	seen := map[string]bool{}
	if !s.Complete || computed || len(s.results()) == 0 {
		seen[limitUnknown] = true
	}
	tests, err := e.testedReads(ctx, s, same)
	if err != nil {
		return nil, nil, err
	}
	var dropped []excludedConstant
	arrives := map[float64]map[string]bool{} // per constant, the nodes it reaches one of hs from as it is
	for _, n := range s.results() {
		v, ok := constantOf(n)
		if ok && same[n.ID] && len(tests) > 0 {
			if arrives[v] == nil {
				arrives[v], _ = unchanged(s, stored, ruledOut(tests, v), hs...)
			}
			if !arrives[v][n.ID] {
				dropped = append(dropped, excludedConstant{n, v})
				continue // a test on every way from it rules it out
			}
		}
		if cuts := cutting(s, same, v); ok && same[n.ID] && len(cuts) > 0 {
			gone := ruledOut(tests, v)
			arrived, _ := unchanged(s, stored, gone, hs...)
			var zero map[string]bool // the nodes 0 reaches one of hs from
			for _, c := range cuts {
				if from, _ := unchanged(s, stored, gone, c.Handle); !arrived[c.ID] || !from[n.ID] {
					continue
				}
				if math.Trunc(v) != 0 {
					seen[limitUnknown] = true // it does not fit the type: what is left of it is the language's
					continue
				}
				if zero == nil {
					zero, _ = unchanged(s, stored, ruledOut(tests, 0), hs...)
				}
				if zero[c.ID] {
					seen[m.zero] = true
				}
			}
			for _, c := range cuts {
				gone[c.ID] = true
			}
			if whole, _ := unchanged(s, stored, gone, hs...); !whole[n.ID] {
				continue // every way from it goes through a conversion that cuts it
			}
		}
		switch {
		case !same[n.ID]:
			seen[limitUnknown] = true
		case attr(n, "end") == "literal" && slices.Contains(absentKinds, attr(n, "litKind")):
			seen[m.absent] = true
		case !ok:
			seen[limitUnknown] = true
		case v == 0:
			seen[m.zero] = true
		case v < 0:
			seen[m.negative] = true
		default:
			seen[limitNumber] = true
		}
	}
	if len(seen) == 0 { // the tests rule out every constant: code nothing here is known to reach
		seen[limitUnknown] = true
	}
	for _, x := range []string{limitNumber, limitZero, limitNone, limitLibrary, limitUnknown} {
		if seen[x] {
			is = append(is, x)
		}
	}
	return is, func() []*obj { return e.excludedRows(s, stored, tests, dropped) }, nil
}

// cutting are the conversions of answer s, among the nodes same, that make another size of the number v.
func cutting(s *section, same map[string]bool, v float64) []*query.Node {
	var out []*query.Node
	for i := range s.Nodes {
		if n := &s.Nodes[i]; same[n.ID] && attr(n, "op") == "Convert" && attr(n, "opSub") == "Value" && cuts(n, v) {
			out = append(out, n)
		}
	}
	return out
}

// cuts reports whether conversion n makes another size of the number v: to an integer type, where nothing is left of a
// fraction between -1 and 1, or that v without its fraction does not fit. The type's range is that of the width the index
// stores of it (opWidth); of a type whose width is the platform's or not stated, only a number below an unsigned type is
// known not to fit.
func cuts(n *query.Node, v float64) bool {
	signed := attr(n, "opBasic") == "Int"
	if !signed && attr(n, "opBasic") != "Uint" {
		return false
	}
	whole := math.Trunc(v)
	if whole == 0 || !signed && whole < 0 {
		return v != 0
	}
	bits, err := strconv.Atoi(attr(n, "opWidth"))
	if err != nil {
		return false
	}
	if signed {
		bits--
	}
	// the type's largest number as a float: of 64 bits it is the power of two itself, which a constant near it reads as too
	most := math.Ldexp(1, bits) - 1
	return whole > most || signed && whole < -math.Ldexp(1, bits)
}

// originsOf is the stored origins answer of the values of handles hs: one question.
func (e *Engine) originsOf(ctx context.Context, hs ...string) (*section, error) {
	st, err := queryStep(wholeFlow(storedQuery("origins"), "Op.size reads every origin of the number"), hs, false)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	return wrap(s), nil
}

// unchanged are the nodes of origins answer s of handles hs whose value reaches one of hs as it is, by id, and whether some way
// passes a computation: an operator, a list or a pair, a library call from its result to an operand, or memory a library call writes,
// where the operand is not one the call stores as it is given (stored, by id). No way goes through a node of but, by id.
func unchanged(s *section, stored, but map[string]bool, hs ...string) (same map[string]bool, computed bool) {
	next := map[string][]query.Edge{}
	for _, ed := range s.Edges {
		next[ed.From] = append(next[ed.From], ed)
	}
	same = map[string]bool{}
	var todo []string
	for i := range s.Nodes {
		if slices.Contains(hs, s.Nodes[i].Handle) && !but[s.Nodes[i].ID] {
			same[s.Nodes[i].ID] = true
			todo = append(todo, s.Nodes[i].ID)
		}
	}
	for len(todo) > 0 {
		at := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		from := s.byID[at]
		if from == nil {
			continue
		}
		if op := attr(from, "op"); op == originComplex || op == "ConstructCollection" { // a list or a pair is no number
			computed = true
			continue
		}
		for _, ed := range next[at] {
			to := s.byID[ed.To]
			if to == nil {
				continue
			}
			if ed.Family == "lib-flow" || fromMemory(s, from, to) && !stored[to.ID] {
				computed = true
				continue
			}
			if !same[ed.To] && !but[ed.To] {
				same[ed.To] = true
				todo = append(todo, ed.To)
			}
		}
	}
	return same, computed
}

// fromMemory reports whether an edge of origins answer s from node from to node to leads from memory to a value that is no
// store and that a call may have put there, or something made of it: where some memory on the way was written by a call.
// Where none was, what the program's own operation wrote (a field's write, a definition) is there as it is.
func fromMemory(s *section, from, to *query.Node) bool {
	return from.Kind == "memory" && slices.Contains([]string{"Literal", "Call"}, attr(to, "op")) &&
		(attr(from, "def") == "" || slices.ContainsFunc(s.Nodes, func(n query.Node) bool {
			return n.Kind == "memory" && slices.Contains([]string{"Call", "OpaqueCall"}, attr(&n, "def"))
		}))
}

// storedAsGiven are the values of origins answer s, by id, that the library calls taking them only hand on as they are:
// each call's rule copies the operand (flag.Int stores its default) and computes nothing from it (atomic.AddInt64 adds
// its). A value a call without such a rule takes is none.
func (e *Engine) storedAsGiven(ctx context.Context, s *section) (map[string]bool, error) {
	var values []string
	for _, ed := range s.Edges {
		if from, to := s.byID[ed.From], s.byID[ed.To]; from != nil && to != nil && fromMemory(s, from, to) {
			values = append(values, to.Handle)
		}
	}
	out := map[string]bool{}
	if len(values) == 0 {
		return out, nil
	}
	slices.Sort(values)
	used, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: slices.Compact(values), Family: "operand", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(used)
	not := map[string]bool{}
	for _, ed := range used.Edges {
		call := w.byID[ed.To]
		if call == nil || attr(call, "op") != "Call" {
			continue
		}
		if handsOn(call, ed.Slot) {
			out[ed.From] = true
		} else {
			not[ed.From] = true
		}
	}
	maps.DeleteFunc(out, func(v string, _ bool) bool { return not[v] })
	return out, nil
}

// handsOn reports whether the rule of the library call call puts the operand at position slot somewhere as it is, and
// nothing it computes from it anywhere (LibraryCall.hops).
func handsOn(call *query.Node, slot uint32) bool {
	of := "the receiver"
	if slot != receiverSlot {
		if slot < firstArgument {
			return false
		}
		of = "argument " + strconv.Itoa(int(slot-firstArgument))
	}
	copied := false
	for _, hop := range attrs(call, "libHop") {
		if _, how, ok := strings.Cut(hop, " ← "+of+" ("); ok {
			if how != "Copy, Value)" {
				return false
			}
			copied = true
		}
	}
	return copied
}

// constantOf is the number origin n is; ok false for any other origin.
func constantOf(n *query.Node) (v float64, ok bool) {
	switch attr(n, "end") {
	case "zero_value":
		return 0, true
	case "literal", "global_outside": // a constant a library declares (time.Second) has its value; a variable has none
		text := strings.TrimSpace(attr(n, "lit"))
		if v, err := strconv.ParseInt(text, 0, 64); err == nil {
			return float64(v), true
		}
		if attr(n, "litKind") != "Float" {
			return 0, false
		}
		if strings.Contains(text, "/") { // Go's constants are exact: 2.5 is stored as 5/2
			r, exact := new(big.Rat).SetString(text)
			if !exact {
				return 0, false
			}
			v, _ = r.Float64()
			return v, true
		}
		v, err := strconv.ParseFloat(text, 64)
		return v, err == nil
	}
	return 0, false
}

// operandIn is the node at the other end of the one edge of family from the operation of handle h whose role is role,
// with its section; nil when there is none.
func (e *Engine) operandIn(ctx context.Context, h, family string, dir query.Direction, role string) (*query.Node, *section, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: family, Dir: dir}})
	if err != nil {
		return nil, nil, err
	}
	w := wrap(s)
	for _, ed := range s.Edges {
		if n, ok := w.byID[ed.To]; ok && n.Handle != h && (role == "" || ed.Form == role) {
			return n, w, nil
		}
	}
	return nil, w, nil
}

// keptOps are the operations that give an object to, or take it from, a place other functions reach: a field, a package
// variable, a collection.
var keptOps = []string{"AddrField", "FieldRead", "FieldWrite", "AddrGlobal", "GlobalRead", "GlobalWrite", "ElemRead", "ElemWrite", "AddrElem"}

// neverSetAgain is Limit.setAgain of a size fixed where it is made: no call sets one again, known, so the list is empty
// and complete. The answer is of a hop no edge makes: an effect operand leads from an operation, never to one.
func (e *Engine) neverSetAgain(ctx context.Context, h string) (any, error) {
	return e.list(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "effect-operand", Dir: query.Backward}}, "Op", e.opRow)
}

// sizeSetters answers Limit.setAgain: the calls other than n that set a size on the object receiver is (n acts on it),
// or on the one n makes (receiver nil). One question follows the object to every call that may act on it and to every
// place the index does not follow it to; a call is listed only where its object is established as that one
// (onOneObject, onMade), and any other is a gap.
func (e *Engine) sizeSetters(ctx context.Context, n, receiver *query.Node) (any, error) {
	made := receiver
	if made == nil {
		var err error
		if made, err = e.madeBy(ctx, n); err != nil {
			return nil, err
		}
	}
	starts := []string{made.Handle}
	types := map[string]bool{}
	if k := pointee(attr(made, "opType")); k != "" {
		types[k] = true
	}
	st, err := queryStep(actingOn(types), starts, false)
	if err != nil {
		return nil, err
	}
	s, id, err := e.answer(ctx, recipe{st}, "Op")
	if err != nil {
		return nil, err
	}
	var may []*query.Node
	for _, r := range s.results() {
		if r.Handle != n.Handle && attr(r, "end") == query.EndTarget {
			may = append(may, r)
		}
	}
	var same map[string]bool
	if receiver != nil {
		same, err = e.onOneObject(ctx, n, may)
	} else {
		same, err = e.onMade(ctx, s, may, append(starts, n.Handle))
	}
	if err != nil {
		return nil, err
	}
	var rows []*query.Node
	var open []string
	for _, r := range may {
		if same[r.Handle] {
			rows = append(rows, r)
		} else {
			open = append(open, "the call at "+place(r)+" sets a size on an object that may be this one")
		}
	}
	if handedOn(s) {
		open = append(open, "the object goes where other code reaches it (a field, a caller, a call not followed): a size set there is not listed")
	}
	if len(types) == 0 {
		open = append(open, "the object's type is not known: a call that gives it back is not followed")
	}
	o := e.pageOf(&page{id: id, kind: "Op", recipe: recipe{st}, sec: s, rows: rows, row: e.opRow})
	if len(open) > 0 {
		o.vals["complete"] = false
		o.lazy["gaps"] = func(context.Context, call) (any, error) {
			gs := e.gaps(s)
			for _, read := range open {
				gs = append(gs, notRecorded(read))
			}
			return gs, nil
		}
	}
	return o, nil
}

// madeBy is the node holding the object call n makes with a size (the EffectSize… roles of what a call makes are of
// its first result): the one taking the first of several results, else the call.
func (e *Engine) madeBy(ctx context.Context, n *query.Node) (*query.Node, error) {
	to, err := e.hopsOf(ctx, []string{n.Handle}, "operand", query.Forward)
	if err != nil {
		return nil, err
	}
	for _, x := range to[n.Handle] {
		if attr(x.node, "op") == "Extract" && attr(x.node, "resultSlot") == "0" {
			return x.node, nil
		}
	}
	return n, nil
}

// actingOn is the question that follows an object, whose types are types, to every call that may set a size on it (its
// target ends) and to every place it goes the index does not follow (its escape ends).
func actingOn(types map[string]bool) map[string]any {
	setter := map[string]any{"ops": []string{"Call"},
		"has": []any{map[string]any{"family": "effect-operand", "adj": "out", "edge": map[string]any{"aux": []string{sizeRole}}}}}
	lanes := []string{"value", "by-object", "after-object", "forward"}
	value := map[string]any{"kinds": []string{"value"}}
	keys := make([]string, 0, len(types))
	for _, k := range slices.Sorted(maps.Keys(types)) {
		keys = append(keys, regexp.QuoteMeta(k))
	}
	ofType := map[string]any{"of": "opType", "match": "regex", "text": `^\*?(` + strings.Join(keys, "|") + `)$`}
	one := map[string]any{"ops": []string{"Call"}, "name": ofType}
	several := map[string]any{"ops": []string{"Call"}, "has": []any{map[string]any{"family": "operand", "adj": "out",
		"to": map[string]any{"ops": []string{"Extract"}, "name": ofType}}}}
	local := []string{"Define", "Assign"}
	q := wholeFlow(map[string]any{"ask": "follow", "extends": "object", "lanes+": []string{"pointed-to", "sizing", "kept", "returned", "bound"},
		"rules+": []any{
			map[string]any{"via": "the call setting its size", "family": "operand", "adj": "out", "from": map[string]any{"kinds": []string{"value"}},
				"edge": map[string]any{"aux": []string{"RoleReceiver"}}, "to": setter, "inLanes": lanes, "lane": "sizing", "stop": true},
			// a call on it whose result is of its type may give it back (a builder's methods do), whether or not a rule says so
			map[string]any{"via": "given back by a call on it", "family": "operand", "adj": "out", "from": value,
				"edge": map[string]any{"aux": []string{"RoleReceiver"}}, "to": one, "inLanes": lanes, "lane": "forward"},
			map[string]any{"via": "given back by a call on it, one of its results", "family": "operand", "adj": "out", "from": value,
				"edge": map[string]any{"aux": []string{"RoleReceiver"}}, "to": several, "inLanes": lanes, "lane": "forward"},
			map[string]any{"via": "stored in the local", "family": "operand", "adj": "out", "from": value,
				"edge": map[string]any{"aux": []string{"RoleStored"}}, "to": map[string]any{"ops": local}, "inLanes": lanes, "lane": "forward"},
			map[string]any{"via": "stored elsewhere", "family": "operand", "adj": "out", "from": value,
				"edge": map[string]any{"aux": []string{"RoleStored"}}, "to": map[string]any{"notOps": local}, "inLanes": lanes, "lane": "kept", "stop": true},
			map[string]any{"via": "returned", "family": "return", "adj": "out", "from": value, "inLanes": lanes, "lane": "returned"},
			map[string]any{"via": "result → caller", "family": "ret", "adj": "out", "label": "pop", "inLanes": []string{"returned"}, "lane": "forward"},
			map[string]any{"via": "a method of it taken", "family": "operand", "adj": "out", "from": value,
				"edge": map[string]any{"aux": []string{"RoleBound"}}, "inLanes": lanes, "lane": "bound"},
			map[string]any{"via": "the method kept", "family": "operand", "adj": "out", "from": value,
				"edge": map[string]any{"aux": []string{"RoleStored", "RoleArg"}}, "inLanes": []string{"bound"}, "lane": "kept", "stop": true},
			map[string]any{"via": "passed to code the index does not follow", "family": "operand", "adj": "out",
				"from": map[string]any{"kinds": []string{"value"}, "hasNot": []any{map[string]any{"family": "arg", "adj": "out"}}},
				"edge": map[string]any{"aux": []string{"RoleArg"}}, "inLanes": lanes, "lane": "kept", "stop": true},
			map[string]any{"via": "the address of the local it is defined in", "family": "local-def", "adj": "out",
				"from": map[string]any{"kinds": []string{"value"}}, "inLanes": lanes, "lane": "forward"},
			map[string]any{"via": "pointed to by", "family": "members", "adj": "in", "from": map[string]any{"kinds": []string{"object"}},
				"inLanes": []string{"held"}, "lane": "pointed-to"},
			map[string]any{"via": "the call setting its size", "family": "origins", "adj": "in", "from": map[string]any{"kinds": []string{"set"}},
				"edge": map[string]any{"slot": []int{receiverSlot}}, "to": setter, "inLanes": []string{"pointed-to"}, "lane": "sizing", "stop": true},
		},
		"ends+": []any{map[string]any{"name": query.EndTarget, "inLanes": []string{"sizing"}, "when": map[string]any{"kinds": []string{"value"}}},
			map[string]any{"name": query.EndEscape, "inLanes": []string{"kept"}, "when": map[string]any{"kinds": []string{"value"}}},
			map[string]any{"name": query.EndEscape, "inLanes": []string{"returned"}, "when": map[string]any{"kinds": []string{"slot"}, "ownerOpen": "yes"}}},
	}, "Limit.setAgain reads every call that may set a size on the object")
	q["keepEnds"] = []string{query.EndTarget, query.EndEscape}
	return q
}

// handedOn reports whether answer s of actingOn gives the object to a place other code reaches,
// or takes it from one.
func handedOn(s *section) bool {
	for _, x := range s.Nodes {
		if slices.Contains(keptOps, attr(&x, "op")) || attr(&x, "end") == query.EndEscape {
			return true
		}
	}
	return false
}

// pointee is a type key without the pointer or reference it may be.
func pointee(key string) string {
	return strings.TrimPrefix(strings.TrimLeft(key, "*&"), "mut ")
}

// receiverSlot is the operand position of a call's receiver on an origins edge (AcrossOrigins.Operand).
const receiverSlot = 1

// firstArgument is the operand position of a call's argument 0.
const firstArgument = 3

// hopsOfAny is hopsOf forward, with no hop of no handle.
func (e *Engine) hopsOfAny(ctx context.Context, hs []string, family string) (map[string][]hopEdge, error) {
	return e.hopsOfAnyDir(ctx, hs, family, query.Forward)
}

// hopsOfAnyDir is hopsOf, with no hop of no handle.
func (e *Engine) hopsOfAnyDir(ctx context.Context, hs []string, family string, dir query.Direction) (map[string][]hopEdge, error) {
	if len(hs) == 0 {
		return map[string][]hopEdge{}, nil
	}
	return e.hopsOf(ctx, hs, family, dir)
}

// onOneObject says of each call of may whether it is established to act on the object call n acts on: their function's
// stored origin sets name, for both receivers, the same single object, which is one object of one run (none made in a
// loop). Calls of two functions never do: which run of one meets which of the other is not known.
func (e *Engine) onOneObject(ctx context.Context, n *query.Node, may []*query.Node) (map[string]bool, error) {
	calls := []string{n.Handle}
	for _, r := range may {
		calls = append(calls, r.Handle)
	}
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: calls, Family: "origins", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	set := map[string]string{} // per call, its receiver's origin set
	for _, ed := range s.Edges {
		c, to := w.byID[ed.From], w.byID[ed.To]
		if c != nil && to != nil && ed.Slot == receiverSlot {
			set[c.Handle] = to.Handle
		}
	}
	in, err := e.hopsOfAny(ctx, slices.Compact(slices.Sorted(maps.Values(set))), "members")
	if err != nil {
		return nil, err
	}
	object := func(call string) string {
		if ms := in[set[call]]; len(ms) == 1 && attr(ms[0].node, "oneObject") == "yes" {
			return ms[0].node.Handle
		}
		return ""
	}
	same := map[string]bool{}
	for _, r := range may {
		same[r.Handle] = object(n.Handle) != "" && object(r.Handle) == object(n.Handle)
	}
	return same, nil
}

// onMade says of each call of may, read off answer s of actingOn, whether it is established to act on the object made
// holds: its receiver is that value by single definitions of one function, and no address of a local it passes is used
// for more than a call's receiver (code holding the address can put another object there).
func (e *Engine) onMade(ctx context.Context, s *section, may []*query.Node, made []string) (map[string]bool, error) {
	var values []string
	for i := range s.Nodes {
		if s.Nodes[i].Kind == query.NodeValue {
			values = append(values, s.Nodes[i].Handle)
		}
	}
	defs, err := e.hopsOf(ctx, values, "def-use", query.Backward)
	if err != nil {
		return nil, err
	}
	locals, err := e.hopsOf(ctx, values, "local-def", query.Backward)
	if err != nil {
		return nil, err
	}
	operands, err := e.hopsOf(ctx, values, "operand", query.Backward)
	if err != nil {
		return nil, err
	}
	addresses, err := e.hopsOf(ctx, values, "local-def", query.Forward)
	if err != nil {
		return nil, err
	}
	var given []string // the addresses of the locals
	for _, as := range addresses {
		for _, a := range as {
			given = append(given, a.node.Handle)
		}
	}
	slices.Sort(given)
	given = slices.Compact(given)
	uses, err := e.hopsOfAny(ctx, given, "operand")
	if err != nil {
		return nil, err
	}
	params, err := e.hopsOfAny(ctx, given, "arg")
	if err != nil {
		return nil, err
	}
	// from is the one node value v comes from (a call whose rule gives back its receiver: the receiver); nil where it takes none, or one of several
	from := func(v *query.Node) *query.Node {
		in := defs[v.Handle]
		switch attr(v, "op") {
		case "Define", "Assign":
			in = in[:0:0]
			for _, o := range operands[v.Handle] {
				if o.form == "RoleStored" {
					in = append(in, o)
				}
			}
		case "AddrLocal":
			in = locals[v.Handle]
			if len(in) != 1 {
				return nil
			}
			for _, a := range addresses[in[0].node.Handle] {
				if len(params[a.node.Handle]) > 0 || slices.ContainsFunc(uses[a.node.Handle], func(u hopEdge) bool {
					return u.form != "RoleReceiver" && u.form != "RoleBound" // RoleBound: the method the call names
				}) {
					return nil
				}
			}
		case "Call":
			in = in[:0:0]
			if givesBack(v) {
				for _, o := range operands[v.Handle] {
					if o.form == "RoleReceiver" {
						in = append(in, o)
					}
				}
			}
		}
		if len(in) != 1 {
			return nil
		}
		return in[0].node
	}
	same := map[string]bool{}
	for _, r := range may {
		var at *query.Node
		for _, o := range operands[r.Handle] {
			if o.form == "RoleReceiver" {
				at = o.node
			}
		}
		for seen := map[string]bool{}; at != nil && !seen[at.Handle] && !same[r.Handle]; at = from(at) {
			seen[at.Handle] = true
			same[r.Handle] = slices.Contains(made, at.Handle)
		}
	}
	return same, nil
}

// givesBack reports whether the rule of library call call says its result is its receiver and nothing else.
func givesBack(call *query.Node) bool {
	back := false
	for _, hop := range attrs(call, "libHop") {
		if !strings.HasPrefix(hop, "result 0 ← ") {
			continue
		}
		if hop != "result 0 ← the receiver (Copy, Value)" {
			return false
		}
		back = true
	}
	return back
}

// loopsOf answers Op.loops for op node n: the loops of its function it runs in, innermost first.
func (e *Engine) loopsOf(ctx context.Context, n *query.Node) (any, error) {
	heads, err := e.loopHeads(ctx, n)
	return headRows(heads, e.loopRow), err
}

// loopHeads are the blocks heading the loops op node n runs in, innermost first.
func (e *Engine) loopHeads(ctx context.Context, n *query.Node) ([]*query.Node, error) {
	blk, _, err := e.operandIn(ctx, n.Handle, "in-block", query.Forward, "")
	if err != nil || blk == nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{blk.Handle}, Family: "loop", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	var heads []*query.Node
	for _, ed := range s.Edges {
		if h, ok := w.byID[ed.To]; ok { // the block itself where it heads the loop
			heads = append(heads, h)
		}
	}
	if len(heads) == 0 {
		return nil, nil
	}
	hs := make([]string, len(heads))
	for i, h := range heads {
		hs[i] = h.Handle
	}
	around, err := e.hopsOf(ctx, hs, "loop", query.Forward)
	if err != nil {
		return nil, err
	}
	// a loop's header is in every loop around it: the innermost is in the most
	slices.SortStableFunc(heads, func(a, b *query.Node) int { return len(around[b.Handle]) - len(around[a.Handle]) })
	return heads, nil
}

// isLoop is the loop kind among region kinds rs; "" for none.
func isLoop(rs []string) string {
	for _, r := range rs {
		if r == "ForLoop" || r == "RangeLoop" || r == "InfiniteLoop" {
			return r
		}
	}
	return ""
}

// headRows are the rows of loop headers heads; what a row asks of the graph it asks when its field is read.
func headRows(heads []*query.Node, row rowFunc) []*obj {
	out := make([]*obj, len(heads))
	for i, h := range heads {
		out[i] = row(h, nil)
	}
	return out
}

// turns is what the loop header head heads iterates over (nil where it is no collection, channel or iterator) and the
// most rounds the loop makes; counted: that is as many as the number rounds is of, known or not.
func (e *Engine) turns(ctx context.Context, head *query.Node) (over, rounds *obj, counted bool, err error) {
	if isLoop(attrs(head, "region")) == "InfiniteLoop" {
		return nil, e.fixedLimit(head.Handle, limitNone), false, nil
	}
	unknown := e.fixedLimit(head.Handle, limitUnknown)
	if attr(head, "condition") == "" {
		return nil, unknown, false, nil // the header decides nothing: the loop is left from within
	}
	exits, err := e.hopsOf(ctx, []string{head.Handle}, "operand", query.Backward)
	if err != nil {
		return nil, nil, false, err
	}
	var cond *query.Node
	for _, x := range exits[head.Handle] {
		if x.node.ID == attr(head, "condition") {
			cond = x.node
		}
	}
	if cond == nil {
		return nil, nil, false, defect("loop header %s: its condition is no operand of it", head.ID)
	}
	// as many rounds as the number, none for a number that is not above zero
	number := meaning{limitZero, limitZero, limitUnknown}
	if attr(cond, "op") == "IterNext" {
		src, w, err := e.operandIn(ctx, cond.Handle, "operand", query.Backward, "")
		if err != nil || src == nil {
			return nil, unknown, false, err
		}
		source := attr(cond, "iterSource")
		if source != "Integer" && source != "IntegerRange" {
			return e.opRow(src, w), unknown, false, nil
		}
		if rounds, err = e.limit(ctx, src, w, number); err != nil {
			return nil, nil, false, err
		}
		counted = source == "Integer"
		if !counted { // the number bounds the integers, it is not how many
			rounds.vals["is"] = []string{limitUnknown}
		}
		return nil, rounds, counted, nil
	}
	bound, w, counted, err := e.countedTo(ctx, head, cond)
	if err != nil || bound == nil {
		return nil, unknown, false, err
	}
	rounds, err = e.limit(ctx, bound, w, number)
	if err != nil {
		return nil, nil, false, err
	}
	if !counted {
		rounds.vals["is"] = []string{limitUnknown}
	}
	return nil, rounds, counted, nil
}

// countedTo is the value loop header head's condition cond compares the value its rounds change with (nil when
// it tests something else), and whether the loop makes as many rounds as that number: its counter starts at the
// constant 0, is stepped by the constant 1, and goes on while it is below the number. A counter that starts at one number,
// goes down by the constant 1 and goes on while it is above the constant 0 makes as many rounds as that number, unless
// that is known to be no whole number: an integer counter of C drops the fraction, any other takes one round more for it.
func (e *Engine) countedTo(ctx context.Context, head, cond *query.Node) (bound *query.Node, w *section, counts bool, err error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{cond.Handle}, Family: "operand", Dir: query.Backward}})
	if err != nil {
		return nil, nil, false, err
	}
	w = wrap(s)
	sides := map[uint32]*query.Node{}
	for _, ed := range s.Edges {
		if n, ok := w.byID[ed.To]; ok && n.Handle != cond.Handle {
			sides[ed.Slot] = n
		}
	}
	if len(sides) != 2 || sides[0] == nil || sides[1] == nil {
		return nil, nil, false, nil
	}
	below := map[string]uint32{"Lt": 0, "Le": 0, "Ne": 0, "Gt": 1, "Ge": 1} // the counter's side of a test it goes on under
	at, ok := below[attr(cond, "opSub")]
	if !ok {
		return nil, nil, false, nil
	}
	counter, err := e.turned(ctx, sides[at], head)
	if err != nil {
		return nil, nil, false, err
	}
	if sub := attr(cond, "opSub"); counter == nil && (sub == "Lt" || sub == "Gt") && isLiteral(sides[at], 0) {
		if counter, err = e.turned(ctx, sides[1-at], head); err != nil || counter == nil {
			return nil, nil, false, err
		}
		from, err := e.enteredByOne(ctx, head, counter, "Sub")
		if err != nil || len(from) != 1 {
			return nil, nil, false, err
		}
		part, err := e.fraction(ctx, from[0])
		return from[0], nil, !part && err == nil, err
	}
	if counter == nil && attr(cond, "opSub") == "Ne" {
		at = 1 - at
		if counter, err = e.turned(ctx, sides[at], head); err != nil {
			return nil, nil, false, err
		}
	}
	if counter == nil {
		return nil, nil, false, nil
	}
	step, _, err := e.operandIn(ctx, head.Handle, "induction-step", query.Forward, "")
	if err != nil || step != nil && attr(step, "opSub") == "Sub" {
		return nil, nil, false, err // it goes down: the number is none it climbs towards
	}
	bound = sides[1-at]
	if sub := attr(cond, "opSub"); sub != "Lt" && sub != "Gt" {
		return bound, w, false, nil
	}
	counts, err = e.countsByOne(ctx, head, counter)
	return bound, w, counts, err
}

// fraction reports whether a constant that reaches the value of n is no whole number.
func (e *Engine) fraction(ctx context.Context, n *query.Node) (bool, error) {
	s, err := e.originsOf(ctx, n.Handle)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(s.results(), func(o *query.Node) bool {
		v, ok := constantOf(o)
		return ok && v != math.Trunc(v)
	}), nil
}

// turned is the merge operand n is or reads that takes a value made inside the loop head heads: one the rounds change.
// Nil for any other.
func (e *Engine) turned(ctx context.Context, n, head *query.Node) (*query.Node, error) {
	if attr(n, "op") == "Use" {
		defs, err := e.hopsOf(ctx, []string{n.Handle}, "def-use", query.Backward)
		if err != nil || len(defs[n.Handle]) != 1 {
			return nil, err
		}
		n = defs[n.Handle][0].node
	}
	in, err := e.hopsOf(ctx, []string{n.Handle}, "merge", query.Backward)
	if err != nil || len(in[n.Handle]) == 0 {
		return nil, err
	}
	var inputs, blocks []string
	for _, x := range in[n.Handle] {
		inputs = append(inputs, x.node.Handle)
	}
	slices.Sort(inputs)
	inputs = slices.Compact(inputs)
	at, err := e.hopsOf(ctx, inputs, "in-block", query.Forward)
	if err != nil {
		return nil, err
	}
	for _, i := range inputs {
		for _, b := range at[i] {
			blocks = append(blocks, b.node.Handle)
		}
	}
	slices.Sort(blocks)
	blocks = slices.Compact(blocks)
	loops, err := e.hopsOfAny(ctx, blocks, "loop")
	if err != nil {
		return nil, err
	}
	for _, b := range blocks {
		if slices.ContainsFunc(loops[b], func(l hopEdge) bool { return l.node.Handle == head.Handle }) {
			return n, nil
		}
	}
	return nil, nil
}

// countsByOne reports whether counter, the induction variable of loop header head, enters the loop as the constant 0
// and goes up by the constant 1.
func (e *Engine) countsByOne(ctx context.Context, head, counter *query.Node) (bool, error) {
	entered, err := e.enteredByOne(ctx, head, counter, "Add")
	if err != nil || len(entered) == 0 {
		return false, err
	}
	hs := make([]string, len(entered))
	for i, n := range entered {
		hs[i] = n.Handle
	}
	is, _, err := e.numberIs(ctx, meaning{limitZero, limitUnknown, limitUnknown}, hs...)
	return slices.Equal(is, []string{limitZero}), err
}

// enteredByOne are the values with which counter enters the loop of header head, where it is the loop's induction
// variable and each round changes it by op (Add, Sub) of the constant 1; none for any other.
func (e *Engine) enteredByOne(ctx context.Context, head, counter *query.Node, op string) ([]*query.Node, error) {
	known, _, err := e.operandIn(ctx, head.Handle, "induction", query.Forward, "")
	if err != nil || known == nil || known.Handle != counter.Handle {
		return nil, err
	}
	step, _, err := e.operandIn(ctx, head.Handle, "induction-step", query.Forward, "")
	if err != nil || step == nil || attr(step, "opSub") != op {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{step.Handle}, Family: "operand", Dir: query.Backward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	one := false
	for _, ed := range s.Edges {
		if n, ok := w.byID[ed.To]; ok && ed.Slot == 1 {
			one = isLiteral(n, 1)
		}
	}
	if !one {
		return nil, nil
	}
	inputs, err := e.hopsOf(ctx, []string{counter.Handle}, "merge", query.Backward)
	if err != nil {
		return nil, err
	}
	var entered []*query.Node
	for _, in := range inputs[counter.Handle] {
		if in.node.ID != step.ID {
			entered = append(entered, in.node)
		}
	}
	if len(entered) == 0 {
		return nil, fmt.Errorf("gql: loop header %s: its counter has no value entering the loop", head.ID)
	}
	return entered, nil
}

// isLiteral reports whether n is the constant integer v.
func isLiteral(n *query.Node, v int64) bool {
	is, err := strconv.ParseInt(attr(n, "lit"), 0, 64)
	return attr(n, "op") == "Literal" && err == nil && is == v
}
