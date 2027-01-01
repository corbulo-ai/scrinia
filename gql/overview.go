package gql

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The effects and panics the overview counts, in the order shown.
var (
	overviewEffects = []string{"Store", "Network", "File", "EnvRead", "ProcExec", "Codec", "Join", "LockAcquire",
		"Transaction", "Spawn", "Publish", "Schedule", "RandomRead", "TimeRead", "Log"}
	overviewPanics = []string{"NilDeref", "IndexRange", "SliceRange", "NilMapWrite", "FailedAssertion", "DivideByZero",
		"MakeSize", "SendOnClosed", "CloseInvalid", "NegativeShift", "Overflow", "PopEmpty", "CorruptEncoding",
		"EnumRange", "Uninitialized"}
)

// entryNames is how many functions of each entry kind the overview names: a glance, the rest a functions(entry:)
// list away.
const entryNames = 8

type keyCount struct {
	key   string
	count int
	// raw is the group's key as the engine stores it (a members step names its group by it)
	raw string
	// exact is whether count is exact, gaps the group answer's breaks (every group's: groups.go)
	exact bool
	gaps  func() []*obj
}

// grouped is (key, count) per group of one find, from the engine's group; r is the recipe of the group answer, s
// the answer.
func (e *Engine) grouped(ctx context.Context, kinds []string, w when, key string) ([]keyCount, recipe, *section, error) {
	f, err := findStep(kinds, w)
	if err != nil {
		return nil, nil, nil, err
	}
	r := recipe{f, {Do: doGroup, Args: []int{0}, Group: groupSpec(key)}}
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, nil, nil, err
	}
	ws := wrap(s)
	gaps := func() []*obj { return e.gaps(ws) }
	var out []keyCount
	for _, n := range ws.results() {
		c, err := groupCount(n)
		if err != nil {
			return nil, nil, nil, err
		}
		exact, err := groupExact(n)
		if err != nil {
			return nil, nil, nil, err
		}
		out = append(out, keyCount{key: e.short(orDefault(orDefault(attr(n, "keyText"), attr(n, "key")), n.Name)), count: c,
			raw: attr(n, query.GroupAttrKey), exact: exact, gaps: gaps})
	}
	return out, r, ws, nil
}

// overview is the repository at a glance: one find of the production functions, grouped by
// language and by entry kind, and one find of the production operations carrying an effect (and one of those that
// may panic), grouped by value; the functions of an entry kind, an effect or a panic are the members of its group.
// Its completeness is that of every answer its numbers come from.
func (e *Engine) overview(ctx context.Context) (any, error) {
	prod := func() when { return production(false) }
	f, err := findStep([]string{"callable"}, prod())
	if err != nil {
		return nil, err
	}
	fns, err := e.rn.run(ctx, recipe{f})
	if err != nil {
		return nil, err
	}
	read := []*section{wrap(fns)}
	o := newObj("Overview")
	o.vals["repository"] = orDefault(strings.TrimSuffix(e.cfg.Module, "/"), "the repository")
	o.vals["functions"] = len(fns.Result)
	o.vals["manifest"] = fns.Query.Generation
	o.vals["commit"], o.vals["generation"], o.vals["formatVersion"], o.vals["modelVersion"] = nil, nil, nil, nil
	if p := e.cfg.Pin; p != nil {
		g := p.Generation()
		if err := samePin(g.Manifest, fns.Query.Generation); err != nil {
			return nil, err
		}
		o.vals["commit"], o.vals["generation"] = g.Commit, g.Generation
		o.vals["formatVersion"], o.vals["modelVersion"] = g.Format, g.Model
	}
	o.lazy["effectCoverage"] = func(ctx context.Context, _ call) (any, error) { return e.overviewCoverage(ctx) }
	o.lazy["otherVersions"] = func(ctx context.Context, _ call) (any, error) { return e.otherVersions(ctx) }
	o.lazy["lists"] = func(ctx context.Context, _ call) (any, error) { return e.listCounts(ctx) }
	o.lazy["languageProfile"] = func(ctx context.Context, _ call) (any, error) { return e.overviewProfile(ctx) }
	langs, _, lsec, err := e.grouped(ctx, []string{"callable"}, prod(), "attr:language")
	if err != nil {
		return nil, err
	}
	read = append(read, lsec)
	var ls []*obj
	for _, l := range langs {
		ls = append(ls, kindCount(l.key, l.count, l.exact, l.gaps))
	}
	o.vals["languages"] = orEmptyObjs(ls)
	entries, er, esec, err := e.grouped(ctx, []string{"callable"}, prod(), "attr:entryKind")
	if err != nil {
		return nil, err
	}
	read = append(read, esec)
	var es []*obj
	for _, k := range entries {
		if k.key == "" || k.key == "(none)" {
			continue
		}
		kind, ok := entryKindOf(k.key)
		if !ok {
			return nil, defect("entry flag %q has no EntryKind", k.key)
		}
		s, err := e.rn.run(ctx, er.then(step{Do: doMembers, Args: []int{len(er) - 1}, Key: k.raw}))
		if err != nil {
			return nil, err
		}
		var names []string
		for _, n := range wrap(s).results()[:min(entryNames, len(s.Result))] {
			names = append(names, e.short(n.Name))
		}
		if k.count > entryNames {
			names = append(names, "…")
		}
		ec := newObj("EntryCount")
		ec.vals["kind"], ec.vals["count"], ec.vals["functions"] = kind, k.count, orEmpty(names)
		es = append(es, ec)
	}
	o.vals["entries"] = orEmptyObjs(es)
	o.lazy["routes"] = func(ctx context.Context, _ call) (any, error) { return e.routes(ctx, map[string]any{}) }
	var sec *section
	if o.vals["effects"], sec, err = e.perKind(ctx, "labels", overviewEffects, "EffectCount", "effect"); err != nil {
		return nil, err
	}
	read = append(read, sec)
	if o.vals["panics"], sec, err = e.perKind(ctx, "mayPanic", overviewPanics, "PanicCount", "panic"); err != nil {
		return nil, err
	}
	read = append(read, sec)
	complete := true
	for _, s := range read {
		complete = complete && s.Complete
	}
	// what is not read of the functions is asked for its own sake: the counts are without it
	unread := sync.OnceValues(func() (*obj, error) { return e.unreadFunctions(ctx, prod()) })
	o.lazy["complete"] = func(context.Context, call) (any, error) {
		gap, err := unread()
		return complete && gap == nil, err
	}
	o.lazy["gaps"] = func(context.Context, call) (any, error) {
		// each break once: the functions, their languages and their entry kinds read the one find, whose breaks
		// every group of it states again
		seen := query.NewBreakSet(nil)
		out := []*obj{}
		for _, s := range read {
			fresh := *s.Section
			fresh.Breaks = nil
			for _, b := range s.Breaks {
				if seen.Add(b) {
					fresh.Breaks = append(fresh.Breaks, b)
				}
			}
			out = append(out, e.gaps(&section{Section: &fresh, byID: s.byID})...)
		}
		gap, err := unread()
		if gap != nil {
			out = append(out, gap)
		}
		return out, err
	}
	return o, nil
}

// unreadFunctions is the gap of the functions of w with a part that was not read for want of what it needs (a header, in
// C and C++), nil for none: what they do there is in no count.
func (e *Engine) unreadFunctions(ctx context.Context, w when) (*obj, error) {
	w["has"] = []any{map[string]any{"family": "owns", "adj": "out",
		"to": map[string]any{"kinds": []string{"value"}, "callsUnknown": []string{"MissingDependency"}}}}
	f, err := findStep([]string{"callable"}, w)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{f})
	if err != nil {
		return nil, err
	}
	n := len(s.Result)
	if n == 0 {
		return nil, nil
	}
	g := newObj("Gap")
	g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "not_modelled", "MissingDependency", nil, nil
	g.vals["read"] = fmt.Sprintf("%d function%s with a part that was not read, as a header it needs was not found: their callees say where", n, plural(n))
	return g, nil
}

// perKind counts the production operations carrying each value of attr: one find of the operations carrying any of
// values, grouped by attr. Each value's operations are its group's members, and its functions their owners: lists
// paged as every list (their totals state them all).
func (e *Engine) perKind(ctx context.Context, attr string, values []string, typ, field string) ([]*obj, *section, error) {
	w := production(false)
	w[attr] = values
	ks, r, sec, err := e.grouped(ctx, []string{"value"}, w, "attr:"+attr)
	if err != nil {
		return nil, nil, err
	}
	out := []*obj{}
	for _, k := range ks {
		if !hasValue(values, k.key) {
			continue // a value carrying several labels is counted under each; only the asked ones are shown
		}
		members := r.then(step{Do: doMembers, Args: []int{len(r) - 1}, Key: k.raw})
		c := newObj(typ)
		c.vals[field], c.vals["count"] = k.key, k.count
		c.lazy["ops"] = func(ctx context.Context, _ call) (any, error) { return e.list(ctx, members, "Op", e.opRow) }
		c.lazy["functions"] = func(ctx context.Context, _ call) (any, error) {
			owners, err := queryStep(ownersQuery, nil, false)
			if err != nil {
				return nil, err
			}
			owners.Do, owners.Args = doFrom, []int{len(members) - 1}
			return e.list(ctx, members.then(owners), "Function", e.functionRow)
		}
		out = append(out, c)
	}
	return out, sec, nil
}

// samePin is a defect when the manifest the pin names is not the one the answer was read from: the commit and the
// number the overview states would be another generation's.
func samePin(pinned, read string) error {
	if pinned != read {
		return defect("the pin names manifest %s, the answer was read from %s", pinned, read)
	}
	return nil
}

func orEmptyObjs(xs []*obj) []*obj {
	if xs == nil {
		return []*obj{}
	}
	return xs
}
