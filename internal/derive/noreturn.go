package derive

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The never-returns unit of a build unit: before the unit's functions are derived, find its callables
// that never return — those whose every way out is a call that never returns, composed through repository
// wrappers (func die() { log.Fatal() }) — so that every caller's derive cuts control flow at their calls. It reads
// only each callable's block structure and direct calls (a scan per body part, cached by the part's address), the
// catalogue's never-returning callees and the exports of the units its code names (store.UnitRecord.Imports),
// and solves the unit alone by a worklist over its own callers. Units run in import order; nothing is
// repository-wide.

// member is one build unit of a never-returns unit (a strongly connected group of build units, often one): its
// callables and its view, which its callables' cuts read.
type member struct {
	fns       []*scanFn
	ext       NoReturn                    // what it reads from outside the group: the catalogue's and its named units' exports
	set       NoReturn                    // its view: ext, the group members' exports it names, its own callables found
	conds     Conds                       // the conditions of its view's entries
	own       map[model.KeyHash]bool      // its own callables' keys
	byID      map[model.KeyHash][]*scanFn // its own callables by key
	callers   map[model.KeyHash][]*scanFn // its own callables by the keys they call, each once per key
	exporters map[model.KeyHash][]int     // per key it names from the group: the members owning it, in order
	importers []int                       // the members of the group that name it, in order
	found     NoReturn                    // its own callables that never return (its export)
	view      *recoverView                // which callees it defers call recover themselves
}

// newMember is a member with its callables and its view from outside the group: base (the catalogue's
// never-returning callees, which nothing overrides), the exports of the units outside the group it names (imports)
// and their conditions. A named unit's export never overrides one of the member's own callables (a declaration of
// the same name under another configuration is not the one its calls bind).
func newMember(fns []*scanFn, base NoReturn, imports []imported) *member {
	m := &member{fns: fns, ext: NoReturn{}, conds: Conds{}, own: map[model.KeyHash]bool{}, byID: map[model.KeyHash][]*scanFn{},
		callers: map[model.KeyHash][]*scanFn{}, exporters: map[model.KeyHash][]int{}, found: NoReturn{},
		view: &recoverView{calls: map[model.KeyHash]bool{}, always: map[model.KeyHash]bool{}, pkgs: map[model.KeyHash]bool{}}}
	for _, im := range imports {
		m.view.pkgs[im.pkg] = true
		for k := range im.recover {
			m.view.calls[k] = true
		}
		for k := range im.always {
			m.view.always[k] = true
		}
	}
	own := map[model.KeyHash]bool{} // its own callables override what a named unit says of the same key
	ownAlways := map[model.KeyHash]bool{}
	for _, f := range fns {
		_, seen := ownAlways[f.id]
		own[f.id] = own[f.id] || f.rec
		ownAlways[f.id] = (!seen || ownAlways[f.id]) && f.always // every callable of the key stops every panic
	}
	for k, r := range own {
		m.view.calls[k] = r
		m.view.always[k] = ownAlways[k]
	}
	for _, f := range fns {
		m.own[f.id] = true
		if _, known := base[f.id]; !known {
			m.conds[f.id] = unionConj(m.conds[f.id], f.conj)
		}
		m.byID[f.id] = append(m.byID[f.id], f)
		for _, cs := range f.calls {
			for _, c := range cs {
				// once per callee, not per call site: a callable's calls are added together, so a repeat is the last
				if l := m.callers[c]; len(l) == 0 || l[len(l)-1] != f {
					m.callers[c] = append(m.callers[c], f)
				}
			}
		}
	}
	for _, im := range imports {
		for k, x := range im.set {
			if _, cat := base[k]; !cat && !m.own[k] {
				m.ext[k] = mix(m.ext[k], x)
				if c := im.conds[k]; len(c) > 0 {
					m.conds[k] = unionConj(m.conds[k], c)
				}
			}
		}
	}
	for k, x := range base {
		m.ext[k] = x
	}
	return m
}

// link records that member i names member e of the same group: e's own callables are entries of i's view (its
// conditions are i's conditions for them from the start, whether or not they are found, so that a condition never
// changes during the solve).
func link(ms []*member, i, e int, base NoReturn) {
	ms[e].importers = append(ms[e].importers, i)
	for k, gs := range ms[e].byID {
		if !ms[i].own[k] {
			_, seen := ms[i].view.always[k]
			all := !seen || ms[i].view.always[k]
			for _, g := range gs {
				ms[i].view.calls[k] = ms[i].view.calls[k] || g.rec
				all = all && g.always
			}
			ms[i].view.always[k] = all
		}
		if _, cat := base[k]; cat || ms[i].own[k] {
			continue
		}
		ms[i].exporters[k] = append(ms[i].exporters[k], e)
		for _, g := range gs {
			ms[i].conds[k] = unionConj(ms[i].conds[k], g.conj)
		}
	}
}

// prepare starts every member's view from ext and points its callables' cuts at it, and prices each callable's
// examination.
func prepare(ms []*member) {
	for _, m := range ms {
		m.set = NoReturn{}
		for k, x := range m.ext {
			m.set[k] = x
		}
		for _, f := range m.fns {
			f.solved, f.kind, f.set, f.conds, f.view = false, model.LeaveInvalid, m.set, m.conds, m.view
			f.cost = examineCost(f, m.conds)
		}
	}
}

// examineCost is the work one examination of f (Leave) may do: one, its blocks, and per call the call and the
// conjuncts implies compares (the caller's and the callee's). The conditions are fixed before the solve (link), so
// the price is too.
func examineCost(f *scanFn, conds Conds) int {
	n := 1 + len(f.exit)
	for _, cs := range f.calls {
		for _, c := range cs {
			n += 1 + len(f.conj) + len(conds[c])
		}
	}
	return n
}

// solveGroup finds the never-returning callables of every member of a group: one worklist over the members'
// callables in member order, re-examining the callers of each identity found, in its own member and in the members
// that name it. A callable is examined against its member's view only. An identity several callables of a member
// share never returns only when all of them do, by the mix of their kinds; an entry several members of the group
// export to one importer is the mix of theirs. The order of the worklist is fixed by the members' order and their
// callables' order, so the result is deterministic.
func solveGroup(ms []*member, base NoReturn, w *work) {
	var queue []*scanFn
	owner := map[*scanFn]int{}
	for i, m := range ms {
		for _, f := range m.fns {
			owner[f] = i
		}
		queue = append(queue, m.fns...)
	}
	for len(queue) > 0 && !w.Over() {
		f := queue[0]
		queue = queue[1:]
		if f.solved || f.lazy {
			w.Add(1)
			continue // a lazy callable's call returns whatever its body does
		}
		w.Add(f.cost)
		k := Leave(f).Never()
		if k == model.LeaveInvalid {
			continue
		}
		f.solved, f.kind = true, k
		m := ms[owner[f]]
		all, kind := true, model.LeaveInvalid
		for _, g := range m.byID[f.id] {
			all = all && g.solved
			kind = mix(kind, g.kind)
		}
		if _, known := base[f.id]; known || !all {
			continue
		}
		m.set[f.id], m.found[f.id] = kind, kind
		queue = append(queue, m.callers[f.id]...)
		for _, i := range m.importers {
			im := ms[i]
			if im.own[f.id] {
				continue
			}
			x := im.ext[f.id]
			for _, e := range im.exporters[f.id] {
				if y := ms[e].found[f.id]; y != model.LeaveInvalid {
					x = mix(x, y)
				}
			}
			if x != im.set[f.id] {
				im.set[f.id] = x
				queue = append(queue, im.callers[f.id]...)
			}
		}
	}
}

// groupPass is the never-returns unit's work for a group of build units (one unit, or a cycle of units naming each
// other's declarations, solved as one): a scan sub-unit per body part of each member, then one solve
// over the members' callables, each against its own view: the catalogue's never-returning callees (base), the
// exports of the units outside the group it names (imports[i]) and the members of the group it names (internal[i]).
// A named unit whose never-returns unit failed has no export: a call into its package (failed[i], by package key)
// that nothing else decides has an unknown status, with that failure's reason, and cuts nothing. It writes each
// member's export and one NoReturnPartFacts per part of each member, keyed by the member's position.
func groupPass(ctx context.Context, ru run.Unit, us []store.Unit, rd store.Reader, base NoReturn, ruled Ruled, imports [][]imported,
	internal [][]int, failed []map[model.KeyHash]model.Reason, v [32]byte) ([]byte, error) {
	ms := make([]*member, len(us))
	parts := make([][][]*scanFn, len(us))
	for i, u := range us {
		ps, err := scanParts(ctx, ru, u, rd, v)
		if err != nil {
			return nil, err
		}
		var fns []*scanFn
		for _, fs := range ps {
			fns = append(fns, fs...)
		}
		parts[i], ms[i] = ps, newMember(fns, base, imports[i])
	}
	for i := range ms {
		for _, e := range internal[i] {
			link(ms, i, e, base)
		}
	}
	prepare(ms)
	w := &work{max: noReturnWork}
	solveGroup(ms, base, w)
	name := us[0].Name
	if w.Over() {
		// A fuse trip is a defect of the index: the unit fails alone and its callers' calls into it have an unknown
		// status.
		ru.LimitHit(capacity.NoReturnWork, run.OutcomeFuseDefect)
		return nil, run.Fail(run.ClassInternal, model.ReasonBudget, "%s: the never-returns solve passed the NoReturnWork fuse", name)
	}
	out := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	for i, m := range ms {
		if err := out.Add(store.SecNoReturnExport, uint32(i), 0, export(m.found, m.fns)); err != nil {
			return nil, err
		}
		for k, fs := range parts[i] {
			named := newFacts()
			for _, f := range fs {
				for b, ds := range f.defers {
					for j, d := range ds {
						if r, ok := m.view.known(d, f.dpkgs[b][j]); ok {
							named.recover[d] = r
							named.always[d] = r && m.view.always[d]
						} else if ruled[d] {
							named.recover[d] = false // a library callee with a rule: no rule states that it recovers
						}
					}
				}
				for b, cs := range f.calls {
					for j, c := range cs {
						if x := m.set[c]; x != model.LeaveInvalid {
							named.known[c] = x
							if cd := m.conds[c]; len(cd) > 0 {
								named.cond[c] = cd
							}
						} else if r, bad := failed[i][f.pkgs[b][j]]; bad && !m.own[c] {
							named.unknown[c] = r
						}
					}
				}
			}
			pf, err := named.partRecord(k)
			if err != nil {
				return nil, err
			}
			if err := out.Add(store.SecNoReturnPartFacts, uint32(i), uint32(k), pf); err != nil {
				return nil, err
			}
		}
	}
	return out.Bytes()
}
