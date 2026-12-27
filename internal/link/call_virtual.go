package link

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// virtualNode is what a virtual node's request names: the receiver's class and the method its method set names.
type virtualNode struct {
	class, target model.KeyHash
}

// overridable is the class whose overridable method a method symbol s resolving to ts names: one
// repository method (not a constructor) of a named type the language marks a class (SurfaceClass); its declaration.
// A static method's symbol names the class's static side, no class; a method no subtype can replace (a #private
// one) has no override rows, so its node holds it alone.
func (l *linker) overridable(s sym, ts []target) (model.KeyHash, bool) {
	if len(ts) != 1 || !ts[0].repo {
		return model.KeyHash{}, false
	}
	ex := &l.lk.r.Exports
	if m := ts[0]; ex.Kind[m.row] != model.DeclCallable || model.CallableKind(ex.Sub[m.row]) != model.CallableMethod {
		return model.KeyHash{}, false
	}
	t, ok := l.lk.typ(s.pkg, s.recv)
	if !ok || l.lk.r.Types.Flags[t]&model.SurfaceClass == 0 || l.lk.r.Types.Decl[t] == (model.KeyHash{}) {
		return model.KeyHash{}, false
	}
	if _, nominal := l.nominalType(s.pkg, s.recv); nominal {
		return model.KeyHash{}, false // a nominal class's calls dispatch over its linearisation (nominalCall)
	}
	if !l.inMethodSet(t, ts[0].key) && !l.inherits(s, ts[0].key) {
		// the class the surfaces name s.recv by is another class printing that name (two classes A that two
		// functions declare): the symbol names its own class's member (its ordinal), which that set does not hold
		return model.KeyHash{}, false
	}
	return l.lk.r.Types.Decl[t], true
}

// inherits reports whether method symbol s's type reaches the method declared by key through its extends chain
// beyond its own method set (memberChain: a base of a base its unit's surface did not reach).
func (l *linker) inherits(s sym, key model.KeyHash) bool {
	ts, _ := l.memberChain(s.pkg, s.recv, s.name)
	for _, t := range ts {
		if t.key == key {
			return true
		}
	}
	return false
}

// inMethodSet reports whether type row t's method set holds the method declared by key.
func (l *linker) inMethodSet(t int, key model.KeyHash) bool {
	return l.methodSetOf(t).keys[key]
}

// methodSet indexes one type row's method set: the methods' keys, and its rows by method name in row order.
type methodSet struct {
	keys   map[model.KeyHash]bool
	byName map[string][]uint32
}

// methodSetOf is type row t's method set index, its rows read once per unit (counted).
func (l *linker) methodSetOf(t int) *methodSet {
	if s, ok := l.methodSets[t]; ok {
		return s
	}
	ty, ms := &l.lk.r.Types, &l.lk.r.Methods
	s := &methodSet{keys: map[model.KeyHash]bool{}, byName: map[string][]uint32{}}
	l.lookupRows("method sets", int(ty.MethCount[t]))
	for m := ty.MethFirst[t]; m < ty.MethFirst[t]+ty.MethCount[t]; m++ {
		s.keys[ms.Key[m]] = true
		name := l.lk.str(ms.Method[m])
		s.byName[name] = append(s.byName[name], m)
	}
	if l.methodSets == nil {
		l.methodSets = map[int]*methodSet{}
	}
	l.methodSets[t] = s
	return s
}

// virtualNodeKey is the key of the virtual node of class's method target.
func virtualNodeKey(class, target model.KeyHash) model.KeyHash {
	return digest([]byte("virtual node"), class[:], target[:])
}

// virtualCall links a call of overridable method t of class cls: one row, to the class method's
// virtual node, whose candidates (the method if it has a body, each override of it in a class inheriting from cls)
// and whose completeness (closed only when no class of the subtree can be extended from outside) the node's range unit
// finds once, generation-wide. The row reaches exactly that node; it is Open as the method reference states (a
// receiver whose class the run time does not check).
func (l *linker) virtualCall(f *fn, i int, ref uint32, s sym, cls model.KeyHash, t target, aux uint32) {
	o := &f.body.Ops
	prov, reason, compl := exact, model.ReasonInvalid, model.CompletenessClosedSet
	key := virtualNodeKey(cls, t.key)
	l.virtual[key] = virtualNode{class: cls, target: t.key}
	match := s.match
	if match == "" {
		match = s.name
	}
	n := nodeRef{kind: model.DispatchVirtual, key: key, pkg: s.pkg, typ: s.recv, name: s.name, match: match,
		sig: f.tab.Key(o.Type[ref]), compl: compl, reason: reason}
	l.post(t.key, model.IndexCallee, f, i)
	prov, reason = throughRef(o.Prov[ref], prov, reason)
	l.add(edge{kind: model.EdgeKInterface, src: self(f, uint32(i)), dst: l.dispatchNode(n), aux: aux, prov: prov, reason: reason})
}

// superTargets are the declarations a super call names: the member of the enclosing class's extends
// base — a method by the base's method set (its own or one it inherits), the constructor by the base's own — never
// the enclosing class's. A class whose base is not known (computed at run time, a name nothing declares) has one row,
// to the opaque sink (computed) or the missing member, Open for that reason: then done is true and the rows are
// written.
func (l *linker) superTargets(f *fn, i int, ref uint32, s sym, aux uint32) (ts []target, done bool) {
	base, found := l.bases[s.recv]
	if s.pkg != l.lk.unitID(l.self).path {
		found = false // a super call names its own module's class
	}
	gap := func(reason model.Reason, dst model.FullRef) {
		l.add(edge{kind: model.EdgeKStatic, src: self(f, uint32(i)), dst: dst, aux: aux, prov: open, reason: reason})
	}
	switch {
	case !found:
		gap(model.ReasonMissingType, l.ref(target{ext: unitID{path: s.pkg, kind: model.LinkUnitMissing}, key: externalKey(s.pkg, s.recv, s.name),
			recv: s.recv, name: s.name}, 0))
		return nil, true
	case len(base.targets) == 0:
		why := base.reason
		if p := f.body.Ops.Prov[ref]; p.Compl == model.CompletenessOpen && p.Why != model.ReasonInvalid {
			why = p.Why
		}
		gap(why, model.FullRef{Unit: l.unitRow(unitID{kind: model.LinkUnitOpaque})})
		return nil, true
	}
	for _, b := range base.targets {
		bpkg := b.ext.path
		if b.repo {
			bpkg = l.lk.unitID(b.unit).path
		}
		if s.name == "constructor" || !b.repo {
			ts = append(ts, l.lk.resolve(nil, sym{kind: model.SymMethod, pkg: bpkg, recv: joinOwner(b.recv, b.name), name: s.name})...)
			continue
		}
		mt := l.memberOf(bpkg, joinOwner(b.recv, b.name), s.name)
		if len(mt) == 0 {
			gap(model.ReasonMissingType, l.ref(target{ext: unitID{path: bpkg, kind: model.LinkUnitMissing},
				key: externalKey(bpkg, joinOwner(b.recv, b.name), s.name), recv: joinOwner(b.recv, b.name), name: s.name}, 0))
			continue
		}
		ts = append(ts, mt...)
	}
	return ts, len(ts) == 0
}

// memberOf is the declaration method name of named type (pkg, typ) reaches by its method set (the type's own or one
// it inherits: the surface's Decl). A class whose method set lacks it (its unit's surface reached its chain only as
// far as that unit's declarations go) reads on through its extends base's (RepoTypes.BasePkg), whatever the depth:
// memberPackages touched each package of the chain.
func (l *linker) memberOf(pkg, typ, name string) []target {
	out, _ := l.memberChain(pkg, typ, name)
	return out
}

// memberChain is memberOf's answer, and whether an empty one is known: the chain was read to a class with no base,
// each a type of the record (a member none of them holds is no member of the type's). A type whose method set may
// hold methods its surface does not list (SurfaceOpenMethods: Python's class whose MRO reaches a base the language
// cannot fix, which may precede its other bases') ends the chain unknown where its set lacks the name.
func (l *linker) memberChain(pkg, typ, name string) ([]target, bool) {
	seenType := map[[2]string]bool{}
	for {
		t, ok := l.lk.typ(pkg, typ)
		if !ok || seenType[[2]string{pkg, typ}] {
			return nil, false
		}
		seenType[[2]string{pkg, typ}] = true
		if out := l.ownMemberOf(t, name); len(out) > 0 {
			return out, true
		}
		r := l.lk.r
		if r.Types.Flags[t]&model.SurfaceOpenMethods != 0 {
			return nil, false
		}
		if t >= len(r.Types.BasePkg) || r.Types.BasePkg[t] == model.NoStr {
			return nil, true
		}
		pkg, typ = l.lk.str(r.Types.BasePkg[t]), l.lk.str(r.Types.BaseName[t])
	}
}

// ownMemberOf is the declaration method name reaches by type row t's own method set.
func (l *linker) ownMemberOf(t int, name string) []target {
	r := l.lk.r
	var out []target
	seen := map[model.KeyHash]bool{}
	for _, m := range l.methodSetOf(t).byName[name] {
		if seen[r.Methods.Key[m]] || r.Methods.Unit[m] == model.NoIndex {
			continue
		}
		seen[r.Methods.Key[m]] = true
		dpath := l.lk.unitID(r.Methods.Unit[m]).path
		for _, x := range l.lk.resolve(nil, sym{kind: model.SymMethod, pkg: dpath, recv: l.lk.str(r.Methods.Recv[m]), name: name}) {
			if x.key == r.Methods.Key[m] {
				out = append(out, x)
			}
		}
	}
	return out
}
