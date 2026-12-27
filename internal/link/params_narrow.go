package link

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// callOp is one call op of the unit's bodies: its body's key and the op.
type callOp struct {
	body model.KeyHash
	op   uint32
}

// narrowedSites indexes a unit's narrowed calls (ParamStep) by call op.
func narrowedSites(sites []NarrowedSite) map[callOp][]NarrowedTarget {
	out := make(map[callOp][]NarrowedTarget, len(sites))
	for _, s := range sites {
		out[callOp{body: s.Body, op: s.Op}] = s.Targets
	}
	return out
}

// narrowedCall links call op i of body f, a call of a member named on a parameter whose classes its callers fix
// (ParamStep), to the methods those classes run for the name: per class its target's rows, exactly as a typed call of
// the method has them, marked AuxNarrowed, in place of the fallback node the name alone would name. false (nothing
// linked) for a call the step did not narrow, or one of whose targets this unit's lookup cannot name (a repository
// method of a package outside the unit's touches, or not found; a library class's method no declaration or rule
// names: libraryMember): the call keeps its fallback.
func (l *linker) narrowedCall(f *fn, i int, args []model.Operand, aux uint32) bool {
	nts, ok := l.narrowed[callOp{body: f.key, op: uint32(i)}]
	if !ok {
		return false
	}
	_, recv, ok := memberCallSite(f, i)
	if !ok {
		return false
	}
	var ts []target
	for _, nt := range nts {
		s := sym{kind: model.SymMethod, pkg: nt.Pkg, recv: nt.Recv, name: nt.Name, ord: nt.Ord}
		if !nt.Repo {
			lt, ok := l.libraryMember(s, func(c catalog.Callee) bool { return len(l.rules(c).Entries) > 0 })
			if !ok {
				return false
			}
			ts = append(ts, lt...)
			continue
		}
		if !l.lk.touched(nt.Pkg) {
			return false
		}
		rs := l.lk.resolve(nil, s)
		found := false
		for _, t := range rs {
			if t.repo && t.key == nt.Key {
				ts, found = append(ts, t), true
				break
			}
		}
		if !found {
			return false
		}
	}
	l.counts.Add(run.CountNarrowedCalls, "", 1)
	l.narrowedRows(f, i, ts, args, recv, aux)
	return true
}

// narrowedRead links member read op i of body f, a read of a member named on a parameter whose classes the step
// fixed to library classes (params_rules.go), to each class's field of that name, exactly as a typed read of it is
// linked (its member rule's input and labels, the field's read row), the rows marked AuxNarrowed. false (nothing
// linked) for a read the step did not narrow, or one of whose classes' fields no declaration or member rule names
// (libraryMember): the read stays a read by name.
func (l *linker) narrowedRead(f *fn, i int) bool {
	nts, ok := l.narrowed[callOp{body: f.key, op: uint32(i)}]
	if !ok {
		return false
	}
	type read struct {
		s  sym
		ts []target
	}
	var rs []read
	for _, nt := range nts {
		s := sym{kind: model.SymField, pkg: nt.Pkg, recv: nt.Recv, name: nt.Name}
		ts, ok := l.libraryMember(s, func(catalog.Callee) bool {
			return l.cat != nil && l.cat.Member(catalog.Member{Pkg: s.pkg, Type: s.recv, Name: s.name}) != nil
		})
		if !ok {
			return false
		}
		rs = append(rs, read{s: s, ts: ts})
	}
	l.counts.Add(run.CountNarrowedReads, "", 1)
	for _, r := range rs {
		l.member(f, i, r.s)
		for _, t := range r.ts {
			l.add(edge{kind: model.EdgeVFieldRead, src: l.ref(t, 0), dst: self(f, uint32(i)), aux: model.AuxNarrowed, prov: exact})
			l.post(t.key, model.IndexMember, f, i)
		}
	}
	return true
}

// libraryMember are the declarations member s of a library class names on a narrowed row: when the unit's lookup
// holds the class's package (a stub; a library slice the unit touches), those it resolves to — a field, never a
// callable, for a field symbol (fieldTargets); a slice's callable the catalogue rules as the library's declaration
// (ruledStubs) for a method; when it resolves none (a slice that did not import the member) or the unit does not
// touch the package (a lookup there is outside its key), the library's declaration of the member's identity when
// the catalogue rules it (ruled), as a stub of the library names it. ok false: what the member is is not known.
func (l *linker) libraryMember(s sym, ruled func(catalog.Callee) bool) ([]target, bool) {
	if l.lk.touched(s.pkg) {
		var ts []target
		if s.kind == model.SymField {
			ts = l.fieldTargets(s)
		} else {
			ts = l.ruledStubs(l.lk.resolve(nil, s), s)
		}
		if len(ts) > 0 {
			return ts, true
		}
	}
	if !ruled(catalog.Callee{Pkg: s.pkg, Recv: s.recv, Name: s.catalogueName()}) {
		return nil, false
	}
	return []target{libraryTarget(s.pkg, s)}, true
}

// narrowedRows writes a narrowed call's rows to its targets ts.
func (l *linker) narrowedRows(f *fn, i int, ts []target, args []model.Operand, recv, aux uint32) {
	ref := uint32(f.body.Ops.A[i]) // the callee value of a call through a member; an opaque call has none: itself
	if f.body.Ops.Kind[i] == model.OpOpaqueCall {
		ref = uint32(i)
	}
	l.callRows(f, i, ref, exact, ts, args, recv, aux|model.AuxNarrowed, model.EdgeKStatic)
}
