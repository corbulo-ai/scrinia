package gql

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The sync run's objects and locks (memgraph sync_held.go): an operation's events and the objects they act
// on (event), the locks held at an access (held) and at a function's entry (held-entry), and happens-before, the
// control flow extended by spawns (spawn-entry) and by an object from an event giving to it to an event taking from it.

// happensBefore answers Op.happensBefore: whether some path of control, spawned goroutines and synchronisation through
// one object leads from operation h to an operation matching a: then's some-path claim over the control flow, with
// the written sync rules of common.json (sync-rules, sync-breaks): two more steps — a spawn statement to its goroutine's first step, and an event giving to an object (a send, a
// close, a release) to each event taking from it (a receive, an acquire, a join). A step through an object whose
// instance is not decided (a field's declaration) is a candidate: the verdict says so and never holds on it alone.
func (e *Engine) happensBefore(ctx context.Context, n *query.Node, a map[string]any) (any, error) {
	if err := syncComputed(n); err != nil {
		return nil, err
	}
	h := n.Handle
	match, asked, err := e.thenMatch(ctx, a)
	if err != nil {
		return nil, err
	}
	return e.claim(ctx, h, a, happensBeforeQuery(asked.runs(match), asked.breaks(match, nil)), asked.unknown)
}

// happensBeforeQuery is happensBefore's follow onto the operations match names, with may, the breaks at calls that may be one. Control flow steps from a point of
// execution (the start, lane value; a step after it, lanes start-flow and after), never from an object reached in
// lane sync: an object made by an op is not that op running. The start's own flow (lane start-flow, until a sync step
// leaves it) returns from the function it is in to each stored caller's continuation (a return in the start's
// context), and on up: the start is inside every call of its function, so what follows each call follows it. Where
// the function's caller set is open the return is a gap (open_caller_set): code no stored row names may call it and go
// on to a target, so no path found is no proof of absence. A sync step enters code no stored call site entered (a
// goroutine, a callback): a return there leaves only through the rows the sync rules state.
func happensBeforeQuery(match map[string]any, may []any) map[string]any {
	own, flow := []string{"value", "start-flow"}, []string{"value", "start-flow", "after"}
	return map[string]any{"ask": "follow", "direction": "forward", "matchSites": true, "claim": "some-path",
		"lanes": []string{"value", "start-flow", "after", "sync"},
		"rules": []any{map[string]any{"use": "cflow-rules", "set": map[string]any{"lane": "start-flow", "inLanes": own}},
			map[string]any{"use": "cflow-rules", "set": map[string]any{"lane": "after", "inLanes": []string{"after"}}},
			map[string]any{"use": "cflow-return", "set": map[string]any{"context": "entered", "inLanes": flow}},
			map[string]any{"use": "cflow-return", "set": map[string]any{"context": "start", "lane": "start-flow", "inLanes": own}},
			map[string]any{"use": "sync-rules"}},
		"ends": []any{map[string]any{"name": "target", "when": match, "inLanes": []string{"start-flow", "after"}}},
		"breaks": append(may, map[string]any{"use": "cflow-breaks"}, map[string]any{"use": "sync-breaks"},
			// in the start's own flow alone (a lane the list's items name none of)
			map[string]any{"use": "cflow-return-breaks", "lanes": map[string]any{"start-flow": "start-flow"}})}
}

// eventsOf answers Op.events: each event operation h is, with each object it acts on (one row per object; a row with
// no object where the event has none, a spawn statement's, or its objects are not known, with why).
func (e *Engine) eventsOf(ctx context.Context, n *query.Node) ([]*obj, error) {
	if err := syncComputed(n); err != nil {
		return nil, err
	}
	kinds := attrs(n, "events")
	open := attrs(n, "eventOpen")
	out := []*obj{}
	if len(kinds) == 0 {
		return out, nil
	}
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{n.Handle}, Family: "event", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	withObject := map[string]bool{}
	for _, ed := range s.Edges {
		o, ok := w.byID[ed.To]
		if !ok || o.Handle == n.Handle {
			continue
		}
		ev := newObj("Event")
		ev.vals["kind"] = ed.Form
		ev.vals["object"] = e.syncObjectRow(o, w)
		ev.vals["exact"] = ed.Evidence != query.Candidate
		ev.vals["why"] = nil
		if ed.Evidence == query.Candidate {
			ev.vals["why"] = "InstanceNotDecided"
		}
		withObject[ed.Form] = true
		out = append(out, ev)
	}
	why := map[string]string{} // kind → why its objects are not known
	for _, x := range open {
		if k, r, ok := strings.Cut(x, " "); ok {
			why[k] = r
		}
	}
	for _, k := range kinds {
		if withObject[k] {
			continue
		}
		ev := newObj("Event")
		ev.vals["kind"], ev.vals["object"], ev.vals["exact"], ev.vals["why"] = k, (*obj)(nil), false, nilIfEmpty(why[k])
		out = append(out, ev)
	}
	return out, nil
}

// syncObjectRow is the object node n (a value making it, a field or package variable declaration) an event acts on.
func (e *Engine) syncObjectRow(n *query.Node, _ *section) *obj {
	o := newObj("SyncObject")
	o.vals["id"] = n.ID
	o.vals["name"] = e.short(n.Name)
	o.vals["place"] = nilIfEmpty(place(n))
	switch n.Kind {
	case query.NodeField:
		o.vals["kind"], o.vals["grain"] = "Field", "Declaration"
	case query.NodeGlobal:
		o.vals["kind"], o.vals["grain"] = "PackageVariable", "Instance"
	default:
		o.vals["kind"], o.vals["grain"] = "Made", "Instance"
	}
	h := n.Handle
	o.lazy["events"] = func(ctx context.Context, c call) (any, error) {
		q := storedQuery("sync-events")
		if ks := listArg(c.args, "kind"); len(ks) > 0 {
			// the stored question's one rule, narrowed to the kinds asked
			q = map[string]any{"ask": "follow", "direction": "forward", "lanes": []string{"value", "event"},
				"rules": []any{map[string]any{"via": "acted on by", "family": "event", "adj": "in", "edge": map[string]any{"aux": ks},
					"stop": true, "lane": "event"}},
				"ends": []any{map[string]any{"name": "event", "when": map[string]any{"kinds": []string{"value"}}, "inLanes": []string{"event"}}}}
		}
		s, err := queryStep(q, []string{h}, false)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, recipe{s}, "Op", e.opRow)
	}
	return o
}

// syncObjects answers Query.syncObjects: every object an event acts on, of the event kinds asked (all of them by
// default).
func (e *Engine) syncObjects(ctx context.Context, a map[string]any) (any, error) {
	// a generation that stores no sync run holds no object: its files say so (syncOpen)
	open, err := findStep([]string{"file"}, when{"syncOpen": []string{"yes"}})
	if err != nil {
		return nil, err
	}
	opened, err := e.rn.run(ctx, recipe{open})
	if err != nil {
		return nil, err
	}
	if len(opened.Result) > 0 {
		return nil, refuse("%s", syncNotComputed)
	}
	edge := map[string]any{}
	if ks := listArg(a, "kind"); len(ks) > 0 {
		edge["aux"] = ks
	}
	w := when{"has": []any{map[string]any{"family": "event", "adj": "in", "edge": edge}}}
	if s := strArg(a, "in"); s != "" {
		names(w, nameOf("path", "^"+regexp.QuoteMeta(s)))
	}
	s, err := findStep([]string{"value", "decl"}, w)
	if err != nil {
		return nil, err
	}
	o, err := e.list(ctx, recipe{s}, "SyncObject", e.syncObjectRow)
	if err != nil {
		return nil, err
	}
	gaps, err := e.syncGaps(ctx, listArg(a, "kind"), strArg(a, "in"))
	if err != nil {
		return nil, err
	}
	if len(gaps) > 0 {
		addGaps(o, gaps)
	}
	return o, nil
}

// heldLocks are the locks node h holds (an access, or a function at its entry): the stored question held-locks, its held
// or held-entry rows to the events taking each lock, and their event rows to the lock's objects.
func (e *Engine) heldLocks(ctx context.Context, n *query.Node) ([]*obj, error) {
	if err := syncComputed(n); err != nil {
		return nil, err
	}
	h := n.Handle
	st, err := storedStep("held-locks", []string{h}, false)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	out := []*obj{}
	for _, ed := range s.Edges {
		if ed.Family != "held" && ed.Family != "held-entry" {
			continue
		}
		t, ok := w.byID[ed.To]
		if !ok || t.Handle == h {
			continue
		}
		parts := strings.Fields(ed.Form) // the anchor, the same-object answer on an access's row, read or write
		if len(parts) < 2 {
			return nil, defect("held row %s → %s states %q", ed.From, ed.To, ed.Form)
		}
		l := newObj("HeldLock")
		l.vals["takenAt"] = e.opRow(t, w)
		l.vals["anchor"] = parts[0]
		l.vals["position"] = nil
		if parts[0] == "Param" && ed.Slot != ^uint32(0) {
			l.vals["position"] = int(ed.Slot)
		}
		l.vals["read"] = parts[len(parts)-1] == "read"
		l.vals["sameInstance"] = nil
		if len(parts) == 3 {
			l.vals["sameInstance"] = parts[1]
		}
		objs := []*obj{}
		for _, x := range w.edgesFrom(t.ID) {
			if o, ok := w.byID[x.To]; ok && x.Family == "event" {
				objs = append(objs, e.syncObjectRow(o, w))
			}
		}
		l.vals["objects"] = objs
		out = append(out, l)
	}
	return out, nil
}

// syncNotComputed is the gap of a generation that stores no sync run.
const syncNotComputed = "this generation stores no sync run (it was published before the run, or the run failed): its " +
	"synchronisation events, objects, held locks and happens-before are not computed"

// syncComputed refuses a sync field of node n when its generation stores no sync run (syncOpen): a stated gap, never
// an empty answer.
func syncComputed(n *query.Node) error {
	if attr(n, "syncOpen") == "yes" {
		return refuse("%s", syncNotComputed)
	}
	return nil
}

// callbacksOf are the repository functions library call n invokes (its callback-entry rows to each one's entry
// block), each with when the library runs it, as its rule states (null where the rule states no time).
// Read with the rows of batch b (nil: n alone), the owners of what they begin too.
func (e *Engine) callbacksOf(ctx context.Context, b *hopBatch, n *query.Node) ([]*obj, error) {
	if b == nil {
		b = &hopBatch{}
	}
	k := hopKey{"callback-entry", query.Forward}
	_, known := b.read[k][n.Handle]
	entries, err := e.hopEdges(ctx, b, n.Handle, k.family, k.dir)
	if err != nil {
		return nil, err
	}
	if b.far == nil {
		b.far = &hopBatch{}
	}
	if !known { // the batch was read just now: once, not for each of its rows
		for _, h := range b.rows {
			for _, x := range b.read[k][h] {
				b.far.add(x.node.Handle)
			}
		}
	}
	out := []*obj{}
	seen := map[[2]string]bool{}
	for _, x := range entries {
		fn, err := e.ownerNode(ctx, b.far, x.node.Handle)
		if err != nil {
			return nil, err
		}
		if fn == nil {
			return nil, fmt.Errorf("callback entry %s has no owning function", x.node.Handle)
		}
		k := [2]string{fn.Handle, x.form}
		if seen[k] {
			continue
		}
		seen[k] = true
		o := newObj("Callback")
		o.vals["function"] = e.functionRow(fn, nil)
		o.vals["when"] = any(nil)
		if x.form != "" && x.form != "Invalid" {
			o.vals["when"] = x.form
		}
		out = append(out, o)
	}
	return out, nil
}

// syncGaps are the gaps of a synchronisation answer: one per language of the files in its scope (path prefix in) whose
// catalogue and own constructs state none of the event kinds asked (all kinds when none is asked) — not_modelled,
// LanguageStatesNone: its code is not looked at for synchronisation, never "no concurrency" — or whose coverage the
// generation did not record (NotBuilt).
func (e *Engine) syncGaps(ctx context.Context, kinds []string, in string) ([]*obj, error) {
	w := when{}
	if in != "" {
		names(w, nameOf("path", "^"+regexp.QuoteMeta(in)))
	}
	cov, err := e.effectCoverage(ctx, w)
	if err != nil {
		return nil, err
	}
	langs := make([]string, 0, len(cov))
	for l := range cov {
		langs = append(langs, l)
	}
	slices.Sort(langs)
	var out []*obj
	for _, l := range langs {
		c := cov[l]
		if !c.code {
			continue // a data format's files hold no operation
		}
		g := newObj("Gap")
		g.vals["kind"], g.vals["place"], g.vals["at"] = "not_modelled", nil, l
		switch {
		case !c.eventsRecorded:
			g.vals["reason"] = "NotBuilt"
			g.vals["read"] = fmt.Sprintf("the generation does not record which synchronisation events %s's catalogue and constructs state", l)
		case len(kinds) == 0 && len(c.events) == 0:
			g.vals["reason"] = "LanguageStatesNone"
			g.vals["read"] = fmt.Sprintf("%s's catalogue and constructs state no synchronisation event: its code is not looked at for synchronisation (not seen, not \"no concurrency\")", l)
		default:
			var missing []string
			for _, k := range kinds {
				if !slices.Contains(c.events, k) {
					missing = append(missing, k)
				}
			}
			if len(missing) == 0 {
				continue
			}
			g.vals["reason"] = "LanguageStatesNone"
			g.vals["read"] = fmt.Sprintf("%s's catalogue and constructs state no %s event: its code is not looked at for it (not seen, not absent)", l, strings.Join(missing, ", "))
		}
		out = append(out, g)
	}
	return out, nil
}
