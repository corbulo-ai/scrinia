package gql

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// testedInCallees are the conditions of the functions f's calls reach that test a value an input reaches (stored query
// calls): each with its function and the reads that reach it while f runs. A read counts where its trail is f's: one a
// function outside f and its callees hands to a callee arrives there in another call than f's, so the edges by which
// such a function passes a value in are not taken (query.StartsOver). A function only a call with several possible targets
// leads to (an io.Writer's Write, of every writer of the program) may not be f's at all: its conditions are no rows but
// the gap told. Where the program has a condition the rows do not tell whole, that condition may run behind a call whose
// functions are not all known: callsNotKnown tells those.
func (e *Engine) testedInCallees(ctx context.Context, f string, flowed *section, from []*query.Node, unsure map[int]bool) (rows, told []*obj, _ error) {
	q := storedQuery("calls")
	q["resultsOnly"], q["breaks+"] = true, openCalls
	calls, err := queryStep(q, []string{f}, false)
	if err != nil {
		return nil, nil, err
	}
	sec, err := e.rn.run(ctx, recipe{calls})
	if err != nil {
		return nil, nil, err
	}
	reached := e.rn.wrap(sec)
	callees := map[string]*query.Node{} // function name → its node
	for _, n := range reached.results() {
		callees[n.Name] = n
	}
	var self string
	for _, id := range reached.Query.Starts {
		if n, ok := reached.byID[id]; ok {
			self = n.Name
		}
	}
	delete(callees, self)
	within := query.StartsOver(flowed.Section, func(ed query.Edge) bool {
		if ed.Family != "arg" && ed.Family != "invoke" && ed.Family != "cell-caller" {
			return true
		}
		by, to := ownerName(flowed.byID[ed.From]), ownerName(flowed.byID[ed.To])
		return callees[to] == nil || callees[by] != nil || by == self
	})
	type decision struct {
		op, function *query.Node
		reads        []int // positions in from
	}
	var found []decision
	// a condition of another function that no row names, or not with every read that reaches it. flowed follows the reads
	// through the whole program, so without one no function of the program holds a condition the rows lack.
	untold := false
	for _, n := range flowed.results() {
		if ownerName(n) == self || !slices.Contains(attrs(n, "end"), "tested") {
			continue
		}
		g, all := callees[ownerName(n)], startsOf(n, flowed)
		var reads []int
		for _, k := range all {
			if g != nil && !unsure[k] && within[n.ID] != nil && within[n.ID].Bit(k) == 1 {
				reads = append(reads, k)
			}
		}
		untold = untold || len(reads) < len(all)
		if len(reads) > 0 {
			found = append(found, decision{n, g, reads})
		}
	}
	// reached is asked without its paths, which few questions need: every operation of every function reached. Asked once.
	paths := sync.OnceValues(func() (*section, error) { return e.callPaths(ctx, f) })
	open, err := e.callsNotKnown(reached, untold, paths)
	if err != nil {
		return nil, nil, err
	}
	if len(found) == 0 {
		return nil, open, nil
	}
	way, err := paths()
	if err != nil {
		return nil, nil, err
	}
	// the functions calls of f lead to, each call with a known target
	called := query.StartsOver(way.Section, func(ed query.Edge) bool { return ed.Evidence != query.Candidate })
	row := func(d decision) *obj {
		o, reads := newObj("InputTest"), []*obj{}
		for _, k := range d.reads {
			reads = append(reads, e.opRow(from[k], flowed))
		}
		o.vals["op"], o.vals["function"], o.vals["from"] = e.opRow(d.op, flowed), e.functionRow(d.function, reached), reads
		return o
	}
	var may []string // the conditions of functions that may not be called, by place
	for _, d := range found {
		if called[d.function.ID] == nil {
			may = append(may, place(d.op)+" in "+e.short(d.function.Name))
			continue
		}
		rows = append(rows, row(d))
	}
	if len(may) > 0 {
		slices.Sort(may)
		told = append(told, notRecorded("conditions test a value an input reaches in functions only a call with several possible targets leads to, so whether they run for this one is not known: "+
			strings.Join(slices.Compact(may), ", ")))
	}
	return rows, append(told, open...), nil
}

// onlyOutside is the detail of the break that marks a call whose functions of the program are all followed.
const onlyOutside = "every implementer in the program is followed"

// openOutside holds of the calls the first of openCalls stands at.
var openOutside = map[string]any{"kinds": []string{"value"}, "language": []string{"Go"}, "all": []string{"OpenDispatch"},
	"none": []string{"Indirect", "BodilessCandidate", "AbsentCandidate"}}

// openCalls are the breaks the question adds to those of the stored query calls. The first marks a call the stored query
// breaks at for code outside the program alone. That is so in a language whose interfaces every type with their methods
// satisfies, with no declaration (Go: "Implementing an interface"): the index lists each such type of the program, so only
// a type it does not hold can be missing. Elsewhere the stored reason of an open call does not say so: an object of the
// program that declares nothing may be passed (TypeScript, Python), a contract may be called at an address it is not typed
// by (Solidity), and a first reason stands before others (an unexpanded macro's implementation, in Rust). A candidate
// without a body runs what a field holds, and one of a failed unit is not entered: either may be the program's own.
// The second is a call whose receiver has no known type, which the stored query says nothing of.
var openCalls = []any{
	map[string]any{"kind": "open_dispatch", "fromNode": true, "detail": onlyOutside, "farKey": "self", "far": "none_stored",
		"when": openOutside},
	map[string]any{"kind": "no_rule", "fromNode": true, "detail": "the type the function is called on is not known", "farKey": "self",
		"far": "none_stored", "when": map[string]any{"kinds": []string{"value"}, "ops": []string{"OpaqueCall"}, "opOpen": []string{"MissingType"},
			"none": []string{"OpenDispatch", "Indirect"}}},
}

// callsNotKnown are the gaps of reached, the stored calls' answer with openCalls. Where a condition is untold: one for
// each call that may run a function of the program that is not known, at its place, and one that counts the calls only
// code outside the program may add a function to, at the nearest of them. Always: one that counts the functions whose
// facts are absent by reason, with its place where it is one, as what an absent function reads and tests is in no flow.
func (e *Engine) callsNotKnown(reached *section, untold bool, paths func() (*section, error)) ([]*obj, error) {
	outside := map[string]bool{} // the calls only code outside may add a function to
	for _, b := range reached.Breaks {
		if b.Detail == onlyOutside && b.Reason == "OutsideCode" {
			outside[b.At] = true
		}
	}
	own := *reached.Section
	own.Breaks = nil
	seen, absent, places := map[string]bool{}, map[string]int{}, map[string]bool{}
	for _, b := range reached.Breaks {
		if b.Kind == "absent" {
			absent[b.Reason]++
			at := ""
			if n, ok := reached.byID[b.At]; ok {
				at = place(n)
			}
			places[at] = true
			continue
		}
		if !untold || seen[b.At] || b.Detail == onlyOutside {
			continue // the mark stands beside the stored query's own break at the call
		}
		seen[b.At] = true
		if !outside[b.At] {
			own.Breaks = append(own.Breaks, b)
		}
	}
	out := e.gaps(e.rn.wrap(&own))
	for _, g := range out {
		read := "which functions this call runs is not all known: a condition in one of them that tests a value an input reaches is not listed"
		if why, ok := g.vals["read"].(string); ok {
			read += " (" + why + ")"
		}
		g.vals["read"] = read
	}
	if n := len(outside); untold && n > 0 {
		way, err := paths()
		if err != nil {
			return nil, err
		}
		near := nearestCall(way, outside)
		g := newObj("Gap")
		g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "open_dispatch", "OutsideCode", nil, nil
		if near != nil {
			g.vals["place"], g.vals["at"] = nilIfEmpty(place(near)), e.short(near.Name)
		}
		g.vals["read"] = fmt.Sprintf("%d call%s of an interface's method may run code outside the repository, beside the program's own functions, which are all followed: "+
			"that code may call back into the program, and a condition it leads to is not listed (the nearest call is given)", n, plural(n))
		out = append(out, g)
	}
	if len(absent) == 0 {
		return out, nil
	}
	total, by := 0, []string{}
	for _, reason := range slices.Sorted(maps.Keys(absent)) {
		total += absent[reason]
		by = append(by, fmt.Sprintf("%s %d", reason, absent[reason]))
	}
	missing := notRecorded(fmt.Sprintf("the facts the calls may lead to are absent at %d place%s (%s): which inputs are read and tested there is not known",
		total, plural(total), strings.Join(by, ", ")))
	if len(places) == 1 {
		for only := range places {
			missing.vals["place"] = nilIfEmpty(only)
		}
	}
	return append(out, missing), nil
}

// nearestCall is the call of open at the fewest steps from the function the calls way are of; of several, the first by place.
func nearestCall(way *section, open map[string]bool) *query.Node {
	next := map[string][]string{}
	for _, ed := range way.Edges {
		next[ed.From] = append(next[ed.From], ed.To)
	}
	var found *query.Node
	for _, start := range way.Query.Starts {
		for _, m := range nearest(start, func(id string) []int {
			if open[id] {
				return []int{0}
			}
			return nil
		}, func(id string) []string { return next[id] }) {
			n := way.byID[m.at]
			if found == nil || cmp.Or(strings.Compare(n.File, found.File), cmp.Compare(n.Line, found.Line)) < 0 {
				found = n
			}
		}
	}
	return found
}

// callPaths are the stored calls of f with the paths to them.
func (e *Engine) callPaths(ctx context.Context, f string) (*section, error) {
	s, err := queryStep(storedQuery("calls"), []string{f}, false)
	if err != nil {
		return nil, err
	}
	sec, err := e.rn.run(ctx, recipe{s})
	if err != nil {
		return nil, err
	}
	return e.rn.wrap(sec), nil
}

// ownerName is the name of the function node n stands in, which the names of its operations ("pkg.f:12 Call#3") and
// memory nodes ("pkg.f memory#4") begin with; "" for a node that is no function's.
func ownerName(n *query.Node) string {
	if n == nil {
		return ""
	}
	cut := strings.LastIndexByte(n.Name, ' ')
	if cut < 0 {
		return ""
	}
	name := n.Name[:cut]
	if i := strings.LastIndexByte(name, ':'); i >= 0 && strings.Trim(name[i+1:], "0123456789") == "" {
		name = name[:i]
	}
	return name
}
