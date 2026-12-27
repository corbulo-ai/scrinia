package gql

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A file, its path or its directory given to code that is not read whole: that code may sync it, now or later, which Op.syncs cannot
// list.

// inStandard is a callable of Go's standard library: the first part of its package's path has no dot. It syncs no file and no directory
// whose path it is given (go1.25.7 src, but for cmd); a program it starts may.
const inStandard = `^\(?\*?[a-z][a-z0-9]*(/[a-z0-9]+)*\.[^/\[]*(\[.*)?$`

var standard = regexp.MustCompile(inStandard)

// maySync is a line of a library summary (libSlice) that says it is not complete, or that the callable comes to a sync, starts a program,
// or puts what it is given where a later call finds it.
var maySync = regexp.MustCompile(`^incomplete|^(reads|stops at|names) .*\.(Sync|Fsync|Fdatasync|Syncfs|SyncFileRange)$|^effect ProcExec|^writes below .* from |^conflict`)

// notReadWhole are the library callables the program calls, but the standard library's, whose summary does not say that they sync
// nothing they are given.
func (e *Engine) notReadWhole(ctx context.Context) ([]string, error) {
	f, err := findStep([]string{"value"}, ofCall(when{"has": []any{map[string]any{"family": "link", "adj": "out", "to": map[string]any{"kinds": []string{"callable"},
		"repo": "no", "not": map[string]any{"name": nameOf("callable", inStandard)}}}}}))
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{f})
	if err != nil {
		return nil, err
	}
	not := map[string]bool{}
	for _, n := range wrap(s).results() {
		facts := attrs(n, "libSlice")
		if slices.Contains(facts, "complete") && !slices.ContainsFunc(facts, maySync.MatchString) {
			continue
		}
		for _, name := range attrs(n, "callee") {
			if !standard.MatchString(name) {
				not[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(not)), nil
}

// unreadUses are the operations that give a value to code of which it is not known what it syncs: the calls of the library callables
// named not, of a function that is not known, and of a program that is started, and the stores in a field a library declares.
func (p *stateRecipe) unreadUses(not []string) int {
	value := func(w when) when { w["repo"] = "yes"; return w }
	of := func(family, kind string, w map[string]any) []any {
		return []any{map[string]any{"family": family, "adj": "out", "edge": map[string]any{"kinds": []string{kind}}, "to": w}}
	}
	uses := []int{
		p.find(value(when{"ops": []string{"OpaqueCall"}, "hasNot": []any{map[string]any{"family": "link", "adj": "out", "to": map[string]any{"name": nameOf("callable", inStandard)}}}}), nil),
		p.find(value(when{"all": []string{"OpenDispatch"}}), nil),
		p.find(value(when{"all": []string{"Indirect"}, "valueCallClosed": []string{"no"}}), nil),
		p.find(value(when{"all": []string{"Absent"}}), nil),
		p.find(ofCall(when{"labels": []string{"ProcExec"}}), nil),
		p.find(value(when{"fieldOutside": []string{"yes"}, "has": of("link", "VFieldWrite", map[string]any{"kinds": []string{"decl"},
			"not": map[string]any{"name": nameOf("decl", inStandard), "not": map[string]any{"name": nameOf("decl", `^os/exec\.Cmd\.`)}}})}), nil)}
	if len(not) > 0 {
		uses = append(uses, p.find(ofCall(when{"callee": literalValues(not)}), nil))
	}
	return p.union(uses...)
}

// givenPaths is the follow of an operation to the texts and the open files it is given: itself, or put in a list or an interface's value
// made for it.
func givenPaths() map[string]any {
	putIn := map[string]any{"ops": []string{"Convert", "ConstructCollection"}}
	end := func(w map[string]any) map[string]any {
		return map[string]any{"name": query.EndTarget, "inLanes": []string{"given"}, "when": w}
	}
	return map[string]any{"name": "what it is given", "ask": "follow", "direction": "backward", "lanes": []string{"value", "given"},
		"ends": []any{end(map[string]any{"opBasic": []string{"String"}}), end(map[string]any{"opType": []string{fileType}})},
		"rules": []any{
			map[string]any{"via": "given", "family": "operand", "adj": "in", "edge": map[string]any{"aux": []string{"RoleArg", "RoleReceiver", "RoleStored"}}, "inLanes": []string{"value"}, "lane": "given"},
			map[string]any{"via": "put in it", "family": "operand", "adj": "in", "from": putIn, "inLanes": []string{"given"}, "lane": "given"}},
		"trajectories": query.GroupPerSourceOf + query.EndTarget, "resultsOnly": true}
}

// unreadSites are the operations of the program that give a path or an open file to code that may sync it, each once per call that gives
// the path; unplaced are the values given at a call that is not found.
func (e *Engine) unreadSites(ctx context.Context) (sites []siteOf, unplaced []*obj, err error) {
	not, err := e.notReadWhole(ctx)
	if err != nil {
		return nil, nil, err
	}
	p := &stateRecipe{}
	uses := p.unreadUses(not)
	given, err := e.perSource(ctx, p, p.from(uses, givenPaths(), nil))
	if err != nil {
		return nil, nil, err
	}
	s, err := e.rn.run(ctx, p.upTo(uses))
	if err != nil {
		return nil, nil, err
	}
	to := map[string][]*query.Node{} // what is given → the operations it is given to
	for _, use := range wrap(s).results() {
		for _, v := range given[use.Handle] {
			to[v.Handle] = append(to[v.Handle], use)
		}
	}
	if len(to) == 0 {
		return nil, nil, nil
	}
	op := map[string]*query.Node{}
	for v, at := range to {
		op[v] = at[0]
	}
	st, err := these(slices.Sorted(maps.Keys(to))...)
	if err != nil {
		return nil, nil, err
	}
	first, unplaced, err := e.sitesOf(ctx, recipe{st}, op)
	if err != nil {
		return nil, nil, err
	}
	for _, x := range first {
		for _, use := range to[x.value] {
			if x.site.Handle == x.op.Handle {
				sites = append(sites, siteOf{op: use, site: use, raw: x.raw, path: x.path, value: x.value})
			} else {
				sites = append(sites, siteOf{op: use, site: x.site, raw: x.raw, path: x.path, value: x.value})
			}
		}
	}
	return sites, unplaced, nil
}

// unreadGaps are the gaps of the writes asked about where code that may sync is given the same file, path or directory: each such place,
// whenever it runs, since what is given may be kept; and one for all that are given a text which may be one of them.
func (e *Engine) unreadGaps(ctx context.Context, writes []siteOf) ([]*obj, error) {
	given, err := e.programSyncs(ctx)
	if err != nil || len(given.unread) == 0 && len(given.unplaced) == 0 {
		return nil, err
	}
	shared, err := e.sharedParts(ctx, writes, given)
	if err != nil {
		return nil, err
	}
	is := map[string]sameAnswer{}
	at := map[string]*query.Node{}
	for _, a := range writes {
		for _, b := range given.unread {
			at[b.op.Handle] = b.op
			for _, directory := range []bool{false, true} {
				is[b.op.Handle] = max(is[b.op.Handle], a.sameAs(b, directory, shared))
			}
		}
	}
	var same, some, maybe []*query.Node
	for _, h := range slices.Sorted(maps.Keys(is)) {
		switch is[h] {
		case isSame:
			same = append(same, at[h])
		case oneOfSeveral:
			some = append(some, at[h])
		case mayBeSame:
			maybe = append(maybe, at[h])
		}
	}
	byPlace := func(a, b *query.Node) int {
		return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(a.Handle, b.Handle))
	}
	slices.SortFunc(same, byPlace)
	slices.SortFunc(some, byPlace)
	slices.SortFunc(maybe, byPlace)
	says := func(read string) rowFunc {
		return func(n *query.Node, _ *section) *obj {
			g := notRecorded(read)
			g.vals["place"], g.vals["at"] = place(n), e.short(n.Name)
			return g
		}
	}
	gaps := headRows(same, says("this gives the file, its path or its directory to code that is not read whole: that code may sync it"))
	gaps = append(gaps, headRows(some, says("this gives code that is not read whole a path of the same parts, which may be the path or its directory: that code may sync it"))...)
	return append(gaps, e.mayBeGiven(maybe, given.unplaced)...), nil
}

// mayBeGiven is the one gap of the operations at, which give a text that may be the path or its directory to code that is not read whole,
// and of the values unplaced; none where there are none.
func (e *Engine) mayBeGiven(at []*query.Node, unplaced []*obj) []*obj {
	n := len(at) + len(unplaced)
	if n == 0 {
		return nil
	}
	g := notRecorded(fmt.Sprintf("%d call%s or store%s give%s code that is not read whole a text which may be the path or its directory, the first by its place here: that code may sync it",
		n, plural(n), plural(n), map[bool]string{true: "s"}[n == 1]))
	if len(at) > 0 {
		g.vals["place"], g.vals["at"] = place(at[0]), e.short(at[0].Name)
	} else {
		g.vals["place"], g.vals["at"] = unplaced[0].vals["place"], unplaced[0].vals["at"]
	}
	return []*obj{g}
}
