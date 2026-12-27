package link

import (
	"context"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// AdvisoryReach adds to advisory record r the repository's calls that reach its advisories, from the
// generation's library summaries at the calls (lc) and its library call rows (the standard library's and those into
// a dependency version the run does not hold among them: directCallReach): a
// call reaches an advisory's affected callable when it is its callee, or its summary read or stopped at it (Reached);
// it may reach it when only the summary's named calls include it, or when the advisory names the package (or the
// module) as a whole and the call's callee or its summary's calls are of it (open). An advisory's callables are never
// where a summary starts reading.
func AdvisoryReach(ctx context.Context, g *store.Generation, r *model.AdvisoryRecord, lc *model.LibraryCallRecord) error {
	type target struct {
		advisory uint32
		module   string // the advisory's module
		pkg, sym string // "" pkg: the module as a whole; "" sym: the package as a whole
	}
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return r.Strings.At(x)
	}
	var ts []target
	t := &r.Targets
	for i, a := range t.Advisory {
		ts = append(ts, target{advisory: a, module: str(r.Module[a]), pkg: str(t.Package[i]), sym: str(t.Symbol[i])})
	}
	lstr := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return lc.Strings.At(x)
	}
	type call struct {
		c    lang.CalleeName
		kind model.LibrarySummaryCallKind
	}
	// per summary: the callee itself (read), then every call it read, stopped at, or named
	calls := make([][]call, lc.Head.Summaries)
	for s := range calls {
		calls[s] = append(calls[s], call{c: lang.CalleeName{Pkg: lstr(lc.Pkg[s]), Recv: lstr(lc.Recv[s]), Name: lstr(lc.Name[s])}, kind: model.LibSumCallRead})
	}
	for i, s := range lc.Calls.Summary {
		x := &lc.Calls
		calls[s] = append(calls[s], call{c: lang.CalleeName{Pkg: lstr(x.Pkg[i]), Recv: lstr(x.Recv[i]), Name: lstr(x.Name[i])}, kind: x.Kind[i]})
	}
	type hit struct {
		advisory, unit uint32
		caller         model.KeyHash
		op             model.OpIx
	}
	best := map[hit]uint8{} // 1 reached, 0 open
	via := map[hit]string{}
	note := func(h hit, reached bool, v string) {
		old, ok := best[h]
		switch {
		case !ok:
			best[h], via[h] = b2u8(reached), v
		case reached && old == 0:
			best[h], via[h] = 1, v
		}
	}
	// The targets by what a call meets them on, each list in target order: a symbol target by its package and symbol,
	// a package target by its package, a module target by its module. A call meets a symbol target when it is that
	// symbol of that package (reached unless only named), a package target when it is of that package, a module target
	// when it is the callee of a summary of that module, or any other call of a package under it (open both). Each
	// call is looked up once, never compared with every target (the site × target × call comparison cost 55 s on
	// a large Go project).
	bySym, byPkg, byMod := map[[2]string][]int{}, map[string][]int{}, map[string][]int{}
	for i, tg := range ts {
		switch {
		case tg.sym != "":
			bySym[[2]string{tg.pkg, tg.sym}] = append(bySym[[2]string{tg.pkg, tg.sym}], i)
		case tg.pkg != "":
			byPkg[tg.pkg] = append(byPkg[tg.pkg], i)
		default:
			byMod[tg.module] = append(byMod[tg.module], i)
		}
	}
	type match struct {
		tg, ci  int // the target and the call: a hit's notes are made in target order, then call order
		reached bool
		via     string
	}
	// meets are the targets call c (call ci of its run; callee: the first of a summary, of module calleeModule) meets;
	// module targets only when modules is set
	meets := func(out []match, ci int, c call, callee bool, calleeModule string, modules bool) []match {
		for _, i := range bySym[[2]string{c.c.Pkg, advisorySymbol(c.c)}] {
			out = append(out, match{tg: i, ci: ci, reached: c.kind != model.LibSumCallNamed, via: advisoryText(c.c)})
		}
		for _, i := range byPkg[c.c.Pkg] {
			out = append(out, match{tg: i, ci: ci, via: ts[i].pkg})
		}
		if !modules {
			return out
		}
		var of []string // the modules the call is of
		if callee {
			of = []string{calleeModule}
		} else {
			for p := c.c.Pkg; ; {
				of = append(of, p) // the package itself, then each directory above it
				k := strings.LastIndexByte(p, '/')
				if k < 0 {
					break
				}
				p = p[:k]
			}
		}
		for _, m := range of {
			for _, i := range byMod[m] {
				out = append(out, match{tg: i, ci: ci, via: ts[i].module})
			}
		}
		return out
	}
	order := func(ms []match) {
		sort.Slice(ms, func(a, b int) bool { return ms[a].tg < ms[b].tg || ms[a].tg == ms[b].tg && ms[a].ci < ms[b].ci })
	}
	// every site of one summary meets the same targets: each summary's are found once
	bySummary := make([][]match, len(calls))
	for s := range calls {
		var ms []match
		for ci, c := range calls[s] {
			ms = meets(ms, ci, c, ci == 0, lstr(lc.Module[s]), true)
		}
		order(ms)
		bySummary[s] = ms
	}
	for si, s := range lc.SiteSummary {
		h := hit{unit: lc.SiteUnit[si], caller: lc.SiteCallable[si], op: lc.SiteOp[si]}
		for _, m := range bySummary[s] {
			h.advisory = ts[m.tg].advisory
			note(h, m.reached, m.via)
		}
	}
	// the repository's own library calls (the standard library's among them): the callee itself, against the symbol
	// and package targets
	if err := directCallReach(ctx, g, func(unit uint32, caller model.KeyHash, op model.OpIx, c lang.CalleeName) {
		ms := meets(nil, 0, call{c: c, kind: model.LibSumCallRead}, false, "", false)
		order(ms)
		for _, m := range ms {
			note(hit{advisory: ts[m.tg].advisory, unit: unit, caller: caller, op: op}, m.reached, m.via)
		}
	}); err != nil {
		return err
	}
	hits := make([]hit, 0, len(best))
	for h := range best {
		hits = append(hits, h)
	}
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.advisory != b.advisory {
			return a.advisory < b.advisory
		}
		if a.unit != b.unit {
			return a.unit < b.unit
		}
		if c := strings.Compare(string(a.caller[:]), string(b.caller[:])); c != 0 {
			return c < 0
		}
		return a.op < b.op
	})
	in := model.NewInterner(&r.Strings)
	for _, h := range hits {
		x := &r.Reach
		x.Advisory, x.Unit, x.Callable, x.Op = append(x.Advisory, h.advisory), append(x.Unit, h.unit), append(x.Callable, h.caller), append(x.Op, h.op)
		x.Reached, x.Via = append(x.Reached, best[h]), append(x.Via, in.Intern(via[h]))
	}
	return nil
}

// advisorySymbol is a callable as an OSV record's symbols name it within its package: "F", or "T.M" for a method.
func advisorySymbol(c lang.CalleeName) string {
	if c.Recv != "" {
		return c.Recv + "." + c.Name
	}
	return c.Name
}

// advisoryText is a callable as a reach row names it: its package and its symbol.
func advisoryText(c lang.CalleeName) string { return c.Pkg + "." + advisorySymbol(c) }

func b2u8(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

// directCallReach calls f with every repository static call row that is a library call (a callee outside the
// generation's bodies): its unit, caller, op and callee. The callee is a declared library callable (the standard
// library's, a ruled or summarised library callee), or a package-level function of a package whose import is
// unresolved (a dependency version the run does not hold): the call writes the package's import path and the
// function's name, which is its identity whether or not its declaration was read. A method of a type of an
// unresolved package is not such a callee: its receiver type is not established.
func directCallReach(ctx context.Context, g *store.Generation, f func(unit uint32, caller model.KeyHash, op model.OpIx, c lang.CalleeName)) error {
	units := &g.Manifest.Units
	for u := range units.ImportPath {
		if units.Origin[u] == model.CodeOriginLibrary || g.LinkAbsent(uint32(u)) != model.ReasonInvalid {
			continue
		}
		lts, err := g.Links(ctx, uint32(u))
		if err != nil {
			return err
		}
		for _, tb := range lts {
			names := map[[2]uint32]int{}
			for i := range tb.Names.Unit {
				names[[2]uint32{tb.Names.Unit[i], tb.Names.Key[i]}] = i
			}
			e := &tb.Edges
			for n, k := range e.Kind {
				du := e.Dst[n].Unit
				dk := tb.Units.Kind[du]
				if e.Src[n].Unit != 0 || !libraryCallKinds[k] || (dk != model.LinkUnitLibrary && dk != model.LinkUnitMissing) {
					continue
				}
				x, ok := names[[2]uint32{du, e.Dst[n].Key}]
				if !ok {
					continue
				}
				c := lang.CalleeName{Pkg: tb.Strings.At(tb.Units.Path[du]), Name: tb.Strings.At(tb.Names.Name[x])}
				if rv := tb.Names.Recv[x]; rv != model.NoStr {
					c.Recv = tb.Strings.At(rv)
				}
				if dk == model.LinkUnitMissing && c.Recv != "" {
					continue
				}
				f(uint32(u), tb.Keys[e.Src[n].Key], model.OpIx(e.Src[n].Sub), c)
			}
		}
	}
	return nil
}
