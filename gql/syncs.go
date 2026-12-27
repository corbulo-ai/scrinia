package gql

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The syncs that may come after an operation, of its file or of the directory that is in.

// siteOf is a path as one call gives it: of the operation itself, or of a call that leads to it and gives its function the path.
type siteOf struct {
	op   *query.Node // the operation the path is of
	site *query.Node // the call that gives the path, op where its own function makes it
	raw  pathParts   // the path in op's own function
	path pathParts   // the path as site gives it
	// value is the handle of the path in op's own function
	value string
}

// sameAs says whether the path of a, or with directory the directory it is in, is that of b.
func (a siteOf) sameAs(b siteOf, directory bool, shared func(a, b *query.Node) func(a, b []*query.Node) bool) sameAnswer {
	is := a.path.same(b.path, directory, shared(a.site, b.site))
	if is != isSame && a.site.Handle == b.site.Handle { // both in what one call runs: a parameter is one value there
		is = max(is, a.raw.same(b.raw, directory, sharedNode))
	}
	return is
}

// syncCalls are the calls of the program that sync a file, each once per call that gives the path of the file.
type syncCalls struct {
	sites []siteOf
	gaps  []*obj
	// unread are the operations that give a path or a file to code that may sync it and is not read whole; unplaced, the values given to
	// one at a call that is not found (unreadSites)
	unread   []siteOf
	unplaced []*obj
	// owners is the function that owns each site and each value of a path of sites and unread, by its handle (ownersOf)
	owners map[string]string
}

// kept is c for the documents after this one: its own copy of each node, so none of the answers it was read from, and
// the bytes it holds.
func (c *syncCalls) kept() (own *syncCalls, bytes int64) {
	nodes := map[string]*query.Node{}
	node := func(n *query.Node) *query.Node {
		if nodes[n.Handle] == nil {
			own := *n
			nodes[n.Handle] = &own
			bytes += nodeBytes(n) + indexEntryBytes
		}
		return nodes[n.Handle]
	}
	parts := func(p pathParts) pathParts {
		out := pathParts{}
		for lane, ns := range p {
			for _, n := range ns {
				out[lane] = append(out[lane], node(n))
			}
			bytes += indexEntryBytes + int64(len(ns))*pointerBytes
		}
		return out
	}
	sites := func(xs []siteOf) []siteOf {
		out := make([]siteOf, len(xs))
		for i, x := range xs {
			out[i] = siteOf{op: node(x.op), site: node(x.site), raw: parts(x.raw), path: parts(x.path), value: x.value}
			bytes += sizeOf[siteOf]() + int64(len(x.value))
		}
		return out
	}
	k := &syncCalls{sites: sites(c.sites), unread: sites(c.unread), gaps: c.gaps, unplaced: c.unplaced, owners: c.owners}
	for h, o := range c.owners {
		bytes += indexEntryBytes + int64(len(h)+len(o))
	}
	return k, bytes + int64(len(c.gaps)+len(c.unplaced))*8*indexEntryBytes // a gap is a map of five short texts
}

// these is a step whose rows are the values of handles hs.
func these(hs ...string) (step, error) {
	return queryStep(map[string]any{"name": "themselves", "ask": "follow", "direction": "forward", "rules": []any{},
		"ends": []any{map[string]any{"name": query.EndTarget, "when": map[string]any{"kinds": []string{"value"}}}}}, hs, false)
}

// givenBy is the follow of a parameter to what the calls of its function give it, on through a function that only hands on its own
// parameter.
func givenBy() map[string]any {
	param := map[string]any{"sources": []string{"Param"}}
	handsOnParam := map[string]any{"sources": []string{"Param"}, "has": []any{map[string]any{"family": "arg", "adj": "in"}}}
	return map[string]any{"name": "what the calls give a parameter", "ask": "follow", "direction": "backward", "lanes": []string{"value", "given"}, "matchSites": true, "rules": []any{
		map[string]any{"via": "parameter ← argument", "family": "arg", "adj": "in", "from": param, "edge": map[string]any{"narrow": "callee-query"}, "label": "pop", "lane": "given"},
		map[string]any{"via": "def→use", "family": "def-use", "adj": "in", "from": map[string]any{"sources": []string{"DefUse"}}, "to": param, "lane": "given"}},
		"ends": []any{map[string]any{"name": query.EndTarget, "inLanes": []string{"given"}, "when": map[string]any{"kinds": []string{"value"},
			"hasNot": []any{map[string]any{"family": "def-use", "adj": "in", "to": handsOnParam}}, "not": handsOnParam}}},
		"breaks": []any{map[string]any{"kind": "open_caller_set", "fromNode": true, "detail": "callers the call layer does not know",
			"when": map[string]any{"sources": []string{"Param"}, "ownerOpen": "yes"}, "farKey": "owner", "candidates": "@known-callers"}}}
}

// sitesOf are the paths of rows, the values of step at, each as every call that gives it does: op says which operation a value's
// path is of, by the value's handle.
func (e *Engine) sitesOf(ctx context.Context, at recipe, op map[string]*query.Node) ([]siteOf, []*obj, error) {
	p := &stateRecipe{steps: slices.Clone(at)}
	rows := len(at) - 1
	raw, err := e.partsOfRows(ctx, p, rows)
	if err != nil {
		return nil, nil, err
	}
	var params, ops []string
	for _, h := range slices.Sorted(maps.Keys(raw)) {
		ops = append(ops, op[h].Handle)
		for _, n := range raw[h].params() {
			params = append(params, n.Handle)
		}
	}
	slices.Sort(params)
	slices.Sort(ops)
	params, ops = slices.Compact(params), slices.Compact(ops)
	given := map[string][]*query.Node{}     // parameter → what the calls give it
	argument := map[string]pathParts{}      // what is given → its parts
	sites := map[string]map[string]string{} // what is given → the calls it is given at
	calls := map[string]*query.Node{}
	var gaps []*obj
	if len(params) > 0 {
		q := givenBy()
		q["trajectories"], q["resultsOnly"] = query.GroupPerSourceOf+query.EndTarget, true
		st, err := queryStep(q, params, false)
		if err != nil {
			return nil, nil, err
		}
		g := &stateRecipe{steps: recipe{st}}
		if given, err = e.perSource(ctx, g, 0); err != nil {
			return nil, nil, err
		}
		s, err := e.rn.run(ctx, g.steps)
		if err != nil {
			return nil, nil, err
		}
		gaps = e.gaps(wrap(s))
		var args []string
		for _, ns := range given {
			args = append(args, handlesOf(ns)...)
		}
		slices.Sort(args)
		if args = slices.Compact(args); len(args) > 0 {
			st, err := these(args...)
			if err != nil {
				return nil, nil, err
			}
			if argument, err = e.partsOfRows(ctx, &stateRecipe{steps: recipe{st}}, 0); err != nil {
				return nil, nil, err
			}
			leads, err := e.leadTo(ctx, ops)
			if err != nil {
				return nil, nil, err
			}
			uses, err := e.hopsOf(ctx, args, "operand", query.Forward)
			if err != nil {
				return nil, nil, err
			}
			for h, xs := range uses {
				sites[h] = map[string]string{}
				for _, x := range xs {
					if (x.form == "RoleArg" || x.form == "RoleReceiver") && leads[x.node.Handle] {
						sites[h][x.node.Handle], calls[x.node.Handle] = x.node.Handle, x.node
					}
				}
			}
			var unread []*query.Node // given at no call that is found
			for _, h := range slices.Sorted(maps.Keys(given)) {
				for _, arg := range given[h] {
					if len(sites[arg.Handle]) == 0 && attr(arg, "op") != "Param" { // a parameter handed on is given at the use of it
						unread = append(unread, arg)
					}
				}
			}
			gaps = append(gaps, headRows(unread, func(arg *query.Node, _ *section) *obj {
				g := notRecorded("this is given to a function that syncs a file, or that the call is in: at which call is not read")
				g.vals["place"], g.vals["at"] = place(arg), e.short(arg.Name)
				return g
			})...)
		}
	}
	var out []siteOf
	for _, h := range slices.Sorted(maps.Keys(raw)) {
		by := map[string]map[string]pathParts{} // call → parameter → the parts of what it gives
		for _, param := range raw[h].params() {
			for _, arg := range given[param.Handle] {
				for c := range sites[arg.Handle] {
					if by[c] == nil {
						by[c] = map[string]pathParts{}
					}
					by[c][param.Handle] = argument[arg.Handle]
				}
			}
		}
		if len(by) == 0 {
			out = append(out, siteOf{op: op[h], site: op[h], raw: raw[h], path: raw[h], value: h})
		}
		for _, c := range slices.Sorted(maps.Keys(by)) {
			out = append(out, siteOf{op: op[h], site: calls[c], raw: raw[h], path: raw[h].given(by[c]), value: h})
		}
	}
	return out, gaps, nil
}

// leadTo are the calls that lead to one of the operations ops in what they call, however deep.
func (e *Engine) leadTo(ctx context.Context, ops []string) (map[string]bool, error) {
	st, err := these(ops...)
	if err != nil {
		return nil, err
	}
	p := &stateRecipe{steps: recipe{st}}
	s, err := e.rn.run(ctx, p.upTo(p.comesTo(0, -1)))
	if err != nil || p.err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, n := range wrap(s).results() {
		out[n.Handle] = true
	}
	return out, nil
}

// afterFrom is the follow of the control flow from a call that leads to an operation of step w, into it by the calls of step leads alone, and
// from the operation on: into what is called, back to the call it came by, and from there to every caller.
func afterFrom() map[string]any {
	in, after := []string{"value", "within"}, map[string]any{"inLanes": []string{"after"}, "lane": "after"}
	isW := map[string]any{"in": "w"}
	leads := map[string]any{"in": "leads"}
	return map[string]any{"name": "what comes after it", "ask": "follow", "direction": "forward", "matchSites": true, "resultsOnly": true, "firstBreaks": true, "kept": "after", "lanes": []string{"value", "within", "after"}, "rules": []any{
		map[string]any{"via": "after it", "family": "cflow", "adj": "out", "from": isW, "inLanes": in, "lane": "after"},
		map[string]any{"via": "within the call", "family": "cflow", "adj": "out", "from": map[string]any{"not": isW}, "inLanes": []string{"within"}, "lane": "within"},
		map[string]any{"via": "call", "family": "cflow-call", "adj": "out", "from": leads, "label": "push", "inLanes": in, "lane": "within"},
		map[string]any{"via": "call through a function value", "family": "cflow-value-call", "adj": "out", "from": leads, "label": "push", "inLanes": in, "lane": "within"},
		map[string]any{"use": "cflow-rules", "set": after}, map[string]any{"use": "cflow-return", "set": after},
		map[string]any{"via": "starts", "family": "spawn-entry", "adj": "out", "inLanes": []string{"after"}, "lane": "after"},
		map[string]any{"via": "invokes the callback", "family": "callback-entry", "adj": "out", "inLanes": []string{"after"}, "lane": "after"}},
		"ends":         []any{map[string]any{"name": query.EndTarget, "inLanes": []string{"after"}, "when": map[string]any{"kinds": []string{"value"}, "in": "syncs"}}},
		"breaks":       []any{map[string]any{"use": "cflow-breaks"}},
		"trajectories": query.GroupPerSourceOf + query.EndTarget}
}

// syncsStep finds the calls that sync a file.
func syncsStep() (step, error) {
	return findStep([]string{"value"}, ofCall(when{"has": []any{withRole(roleSyncs)}}))
}

// programSyncs are the calls of the program that sync a file, once for the held generation. A gap states a name as the
// document shows it, without the module it leaves out.
func (e *Engine) programSyncs(ctx context.Context) (*syncCalls, error) {
	c, err := e.rn.rd.Kept("syncs\x00"+e.cfg.Module, func() (any, int64, error) {
		c, err := e.findSyncs(ctx)
		if err != nil {
			return nil, 0, err
		}
		k, bytes := c.kept()
		return k, bytes, nil
	})
	if err != nil {
		return nil, err
	}
	return c.(*syncCalls), nil
}

// findSyncs makes programSyncs.
func (e *Engine) findSyncs(ctx context.Context) (*syncCalls, error) {
	f, err := syncsStep()
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{f})
	if err != nil {
		return nil, err
	}
	op := map[string]*query.Node{}
	for _, n := range wrap(s).results() {
		op[n.Handle] = n
	}
	c := &syncCalls{}
	if len(op) > 0 {
		if c.sites, c.gaps, err = e.sitesOf(ctx, recipe{f}, op); err != nil {
			return nil, err
		}
	}
	if c.unread, c.unplaced, err = e.unreadSites(ctx); err != nil {
		return nil, err
	}
	c.owners, err = e.ownersOf(ctx, c.sites, c.unread)
	return c, err
}

// syncsAfter answers Op.syncs for op node n.
func (e *Engine) syncsAfter(ctx context.Context, n *query.Node, args map[string]any) (any, error) {
	if attr(n, "op") != "Call" {
		return (*obj)(nil), nil
	}
	o := newObj("FileSyncs")
	o.vals["rows"], o.vals["complete"], o.vals["gaps"] = []*obj{}, true, []*obj{}
	if !e.rn.rd.SyncsRecorded() {
		addGaps(o, []*obj{notRecorded(syncsNotRecorded)})
		return o, nil
	}
	of, buffer, err := e.fileOf(ctx, n, args)
	if buffer && err == nil {
		addGaps(o, []*obj{notRecorded("the call writes into a buffer: which file is beneath it is not read")})
		return o, nil
	}
	if err != nil || of == "" {
		return (*obj)(nil), err
	}
	one, err := these(of)
	if err != nil {
		return nil, err
	}
	writes, gaps, err := e.sitesOf(ctx, recipe{one}, map[string]*query.Node{of: n})
	if err != nil {
		return nil, err
	}
	all, err := e.programSyncs(ctx)
	if err != nil {
		return nil, err
	}
	gaps = append(gaps, all.gaps...)
	unread, err := e.unreadGaps(ctx, writes)
	if err != nil {
		return nil, err
	}
	gaps = append(gaps, unread...)
	w, err := these(n.Handle)
	if err != nil {
		return nil, err
	}
	var from, to []string
	for _, x := range writes {
		from = append(from, x.site.Handle)
	}
	for _, x := range all.sites {
		to = append(to, x.site.Handle, x.op.Handle)
	}
	slices.Sort(from)
	slices.Sort(to)
	targets, err := syncsStep() // a program that syncs nothing: what runs after the operation is read all the same
	if len(to) > 0 {
		targets, err = these(slices.Compact(to)...) // the same for every operation, so what runs after them is kept (kept.go)
	}
	if err != nil {
		return nil, err
	}
	p := &stateRecipe{steps: recipe{w, targets}}
	leads := p.comesTo(0, -1)
	st, err := queryStep(afterFrom(), slices.Compact(from), false)
	if err != nil {
		return nil, err
	}
	st.In = map[string]int{"w": 0, "leads": leads, "syncs": 1}
	reached, err := e.perSource(ctx, p, p.add(st))
	if err != nil {
		return nil, err
	}
	directory := boolArg(args, "directory")
	shared, err := e.sharedParts(ctx, writes, all)
	if err != nil {
		return nil, err
	}
	rows := []*obj{}
	for _, a := range writes {
		comes := map[string]bool{}
		for _, r := range reached[a.site.Handle] {
			comes[r.Handle] = true
		}
		for _, b := range all.sites {
			if !comes[b.site.Handle] && (a.site.Handle != b.site.Handle || !comes[b.op.Handle]) {
				continue
			}
			switch a.sameAs(b, directory, shared) {
			case isSame:
				r := newObj("FileSync")
				r.vals["op"], r.vals["calledAt"], r.vals["syncCalledAt"] = e.opRow(b.op, nil), (*obj)(nil), (*obj)(nil)
				if a.site.Handle != a.op.Handle {
					r.vals["calledAt"] = e.opRow(a.site, nil)
				}
				if b.site.Handle != b.op.Handle {
					r.vals["syncCalledAt"] = e.opRow(b.site, nil)
				}
				rows = append(rows, r)
			case mayBeSame, oneOfSeveral:
				says := "this may sync it: whether the two paths are one is not known"
				for _, x := range []struct {
					of  siteOf
					who string
				}{{a, "; the one asked about is given at "}, {b, "; the one synced is given at "}} {
					if x.of.site.Handle != x.of.op.Handle {
						says += x.who + place(x.of.site)
					}
				}
				g := notRecorded(says)
				g.vals["reason"], g.vals["place"], g.vals["at"] = "NoPointsTo", place(b.op), e.short(b.op.Name)
				gaps = append(gaps, g)
			}
		}
	}
	o.vals["rows"] = rows
	s, err := e.rn.run(ctx, p.steps)
	if err != nil {
		return nil, err
	}
	if gaps = append(gaps, e.afterNotRead(wrap(s))...); len(gaps) > 0 {
		addGaps(o, gaps)
	}
	return o, nil
}

// fileOf is the handle of the path or the file Op.syncs asks about: argument args name, the file n writes through, or the path of a file
// it opens; "" where n has none. buffer: n writes into a buffer in the program's memory.
func (e *Engine) fileOf(ctx context.Context, n *query.Node, args map[string]any) (of string, buffer bool, err error) {
	if args["argument"] != nil {
		k, err := intArg(args, "argument", 0)
		if err != nil {
			return "", false, err
		}
		operands, err := e.hopsOf(ctx, []string{n.Handle}, "operand", query.Backward)
		if err != nil {
			return "", false, err
		}
		for _, x := range operands[n.Handle] {
			if x.form == "RoleArg" && int(x.slot) == firstArgument+k {
				return x.node.Handle, false, nil
			}
		}
		return "", false, refuse("argument %d: the call at %s has none", k, place(n))
	}
	operands, err := e.hopsOf(ctx, []string{n.Handle}, "effect-operand", query.Forward)
	if err != nil {
		return "", false, err
	}
	for _, x := range operands[n.Handle] {
		switch x.form {
		case roleThrough:
			return x.node.Handle, false, nil
		case rolePath:
			of = x.node.Handle
		case fillsBuffer:
			buffer = true
		}
	}
	return of, buffer && of == "", nil
}

// sharedNode reports whether a value or a variable, and no constant text, is among both a and b.
func sharedNode(a, b []*query.Node) bool {
	return slices.ContainsFunc(a, func(x *query.Node) bool {
		return notText(x) && slices.ContainsFunc(b, func(y *query.Node) bool { return x.Handle == y.Handle })
	})
}

// ownersOf is the function that owns each of the sites and each value of their paths, by the value's handle.
func (e *Engine) ownersOf(ctx context.Context, xs ...[]siteOf) (map[string]string, error) {
	var hs []string
	for _, sites := range xs {
		for _, x := range sites {
			hs = append(hs, x.site.Handle)
			for _, ns := range x.path {
				for _, n := range ns {
					if attr(n, "op") != "" && notText(n) {
						hs = append(hs, n.Handle)
					}
				}
			}
		}
	}
	slices.Sort(hs)
	of, err := e.hopsOfAnyDir(ctx, slices.Compact(hs), "owns", query.Backward)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(of))
	for h, owners := range of {
		if len(owners) > 0 {
			out[h] = owners[0].node.Handle
		}
	}
	return out, nil
}

// sharedParts says, of a site of writes and one of all, whether a part of a path at one is a part of one at the other: a field or a variable, or a value made in
// the function of one of them. What an operation of a third function makes may be made anew each time that runs.
func (e *Engine) sharedParts(ctx context.Context, writes []siteOf, all *syncCalls) (func(a, b *query.Node) func(a, b []*query.Node) bool, error) {
	of, err := e.ownersOf(ctx, writes)
	if err != nil {
		return nil, err
	}
	owner := func(n *query.Node) string {
		if o, ok := of[n.Handle]; ok {
			return o
		}
		return all.owners[n.Handle]
	}
	return func(a, b *query.Node) func(a, b []*query.Node) bool {
		in, or := owner(a), owner(b)
		return func(x, y []*query.Node) bool {
			own := func(ns []*query.Node) []*query.Node {
				return slices.DeleteFunc(slices.Clone(ns), func(n *query.Node) bool { return attr(n, "op") != "" && owner(n) != in && owner(n) != or })
			}
			return sharedNode(own(x), own(y))
		}
	}, nil
}

// afterNotRead is the one gap of the places after the operation where answer s could not say what runs; none where there are none. Each of
// them says of the program what it says after any operation, and there are thousands in a program: what may be missed by them is alone
// that a sync, which the program or that code has, comes after this one.
func (e *Engine) afterNotRead(s *section) []*obj {
	var at []*query.Node
	for _, b := range s.Breaks {
		if n := s.byID[b.At]; n != nil && place(n) != "" {
			at = append(at, n)
		}
	}
	if len(s.Breaks) == 0 {
		return nil
	}
	n := len(s.Breaks) + s.BreaksLeftOut
	g := notRecorded(fmt.Sprintf("at %d place%s after it, the first by its place here, what runs is not read: a sync that comes by one of them, or of code outside the repository, is not listed",
		n, plural(n)))
	if len(at) > 0 {
		first := slices.MinFunc(at, func(a, b *query.Node) int { return cmp.Compare(place(a), place(b)) })
		g.vals["place"], g.vals["at"] = place(first), e.short(first.Name)
	}
	return []*obj{g}
}
