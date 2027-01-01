package link

import (
	"bytes"
	"context"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// postingKey is the key of the method postings of (match key, signature key).
func postingKey(match string, sig model.KeyHash) model.KeyHash {
	return digest([]byte("method posting"), []byte(match), sig[:])
}

// ifaceRequestKey is the node-request key of a library interface (package, name): one request for all its methods.
func ifaceRequestKey(pkg, typ string) model.KeyHash { return store.InterfaceRequestKey(pkg, typ) }

// idLess is the canonical order of unit identities: repository units by identity, then external units by kind and
// path (the order of every link output's unit table, canonLess).
func idLess(a, b unitID) bool {
	ar, br := a.kind == model.LinkUnitRepo, b.kind == model.LinkUnitRepo
	if ar != br {
		return ar
	}
	if !ar && a.kind != b.kind {
		return a.kind < b.kind
	}
	for _, p := range [][2]string{{a.path, b.path}, {a.config, b.config}, {a.variant, b.variant}, {a.dir, b.dir}} {
		if p[0] != p[1] {
			return p[0] < p[1]
		}
	}
	return false
}

// unitTable interns unit identities into a LinkUnits table.
type unitTable struct {
	t    *model.LinkUnits
	in   *model.Interner
	rows map[unitID]uint32
}

func newUnitTable(t *model.LinkUnits, in *model.Interner) *unitTable {
	return &unitTable{t: t, in: in, rows: map[unitID]uint32{}}
}

func (u *unitTable) row(id unitID) uint32 {
	if r, ok := u.rows[id]; ok {
		return r
	}
	t := u.t
	r := uint32(len(t.Path))
	t.Path, t.Config, t.Variant = append(t.Path, u.in.Intern(id.path)), append(t.Config, u.in.Intern(id.config)), append(t.Variant, u.in.Intern(id.variant))
	t.Dir, t.Kind = append(t.Dir, u.in.Intern(id.dir)), append(t.Kind, id.kind)
	u.rows[id] = r
	return r
}

// unitAt is the identity of row r of a LinkUnits table.
func unitAt(t *model.LinkUnits, s *model.Strings, r uint32) unitID {
	return unitID{path: s.At(t.Path[r]), config: s.At(t.Config[r]), variant: s.At(t.Variant[r]), dir: s.At(t.Dir[r]), kind: t.Kind[r]}
}

// optStr interns s, or NoStr for the empty string.
func optStr(in *model.Interner, s string) model.StrIx {
	if s == "" {
		return model.NoStr
	}
	return in.Intern(s)
}

func optAt(s *model.Strings, x model.StrIx) string {
	if x == model.NoStr {
		return ""
	}
	return s.At(x)
}

// methodPostings is the unit's method-posting portion: every method of the concrete named types of its scan's
// method sets, with the declaration a call dispatched to it reaches (the first alternative, as the repository
// record resolved it). A method in both the value and pointer sets is one row with Ptr 0.
func (l *linker) methodPostings(scan *model.LinkScan) *model.MethodPostings {
	type row struct {
		key        model.KeyHash
		match      string
		sig        model.KeyHash
		pkg, typ   string
		tkey       model.KeyHash
		tdecl      model.KeyHash
		decl       unitID
		resolved   bool
		key2       model.KeyHash
		recv, name string
		ptr, open  uint8
		tree       string // the generic run's rows: the method's signature pattern
	}
	var rows []row
	ms := &scan.Methods
	str := func(x model.StrIx) string { return scan.Strings.At(x) }
	for t := range ms.Pkg {
		if l.rec != nil && l.rec.Head.Origin == model.CodeOriginLibrary {
			// a library slice's unit posts no implementer: a dispatch's candidates are the types the repository's
			// surfaces name (a library type among them, as before the slice), never every type of the library's
			// packages (library code enters through what the repository calls)
			break
		}
		if ms.Flags[t]&model.SurfaceInterface != 0 {
			continue
		}
		seen := map[string]bool{}
		var open uint8
		if ms.Flags[t]&model.SurfaceOpenMethods != 0 {
			open = 1
		}
		add := func(first, count uint32, ptr uint8) {
			for j := first; j < first+count; j++ {
				match, sig := str(ms.Match[j]), ms.Sig[j]
				mk := methodKey(match, sig)
				if seen[mk] {
					continue
				}
				seen[mk] = true
				r := row{key: postingKey(match, sig), match: match, sig: sig, pkg: str(ms.Pkg[t]), typ: str(ms.Name[t]), tkey: ms.TypeKey[t], tdecl: ms.Decl[t], ptr: ptr,
					open: open}
				// one row per declaration the method resolves to: a method declared once per build condition is
				// each condition's body, every one a candidate (sealCands decides what a view holds)
				ts := l.lk.resolve(nil, sym{kind: model.SymMethod, pkg: str(ms.DeclPkg[j]), recv: str(ms.DeclRecv[j]), name: str(ms.DeclName[j])})
				// a method whose signature names a type parameter is also posted under its match key alone
				// (genericPostingKey): an instance may have it with any signature, and a join unions that run in
				keys := []model.KeyHash{r.key}
				if ms.Shape[j]&model.ShapeTypeParams != 0 {
					keys = append(keys, genericPostingKey(match))
				}
				for n, k := range keys {
					r.key, r.tree = k, ""
					if n == 1 {
						r.tree = str(ms.Tree[j])
					}
					if len(ts) == 0 {
						rows = append(rows, r)
					}
					for _, tg := range ts {
						r.resolved, r.key2, r.recv, r.name = true, tg.key, tg.recv, tg.name
						if tg.repo {
							r.decl = l.lk.unitID(tg.unit)
						} else {
							r.decl = tg.ext
						}
						rows = append(rows, r)
					}
				}
			}
		}
		add(ms.ValueFirst[t], ms.ValueCount[t], 0)
		add(ms.PtrFirst[t], ms.PtrCount[t], 1)
	}
	// An interface is no implementer, but a library interface the unit converts to a repository interface (constructs:
	// worker.Worker handed on as the repository's registry) stands for the library values behind it: its methods, as
	// the record's surfaces list them, are posted as its candidates, each linked as the library's call (ruledStubs),
	// where a catalogue rule of it applies. Its type key is not stated (the record names its declaration only).
	r := l.lk.r
	for _, c := range sortedConverted(l.converted) {
		if l.rec != nil && l.rec.Head.Origin == model.CodeOriginLibrary {
			break
		}
		t, ok := l.lk.typ(c.pkg, c.name)
		if !ok || r.Types.Flags[t]&model.SurfaceInterface == 0 {
			continue
		}
		for m := r.Types.MethFirst[t]; m < r.Types.MethFirst[t]+r.Types.MethCount[t]; m++ {
			match, sig := l.lk.str(r.Methods.Name[m]), r.Methods.Sig[m]
			row0 := row{key: postingKey(match, sig), match: match, sig: sig, pkg: c.pkg, typ: c.name, tdecl: r.Types.Decl[t],
				ptr: r.Methods.Ptr[m]}
			if r.Methods.Unit[m] == model.NoIndex {
				rows = append(rows, row0)
				continue
			}
			s := sym{kind: model.SymMethod, pkg: l.lk.unitID(r.Methods.Unit[m]).path, recv: l.lk.str(r.Methods.Recv[m]), name: l.lk.str(r.Methods.Method[m])}
			ts := l.ruledStubs(l.lk.resolve(nil, s), s)
			if len(ts) == 0 {
				rows = append(rows, row0)
			}
			for _, tg := range ts {
				rw := row0
				rw.resolved, rw.key2, rw.recv, rw.name = true, tg.key, tg.recv, tg.name
				if tg.repo {
					rw.decl = l.lk.unitID(tg.unit)
				} else {
					rw.decl = tg.ext
				}
				rows = append(rows, rw)
			}
		}
	}
	// a function its bodies write to an interface's method: a candidate of that method's calls (memberValue)
	for _, h := range l.memberValues {
		r := row{key: memberValueKey(h.of.pkg, h.of.recv, h.of.name), match: h.of.name, pkg: h.of.pkg, typ: h.of.recv, resolved: true,
			key2: h.to.key, decl: l.lk.unitID(h.to.unit), recv: h.to.recv, name: h.to.name}
		rows = append(rows, r)
	}
	rows = stableSorted(rows, func(a, b *row) int {
		if c := bytes.Compare(a.key[:], b.key[:]); c != 0 {
			return c
		}
		if c := strings.Compare(a.pkg, b.pkg); c != 0 {
			return c
		}
		return strings.Compare(a.typ, b.typ)
	})
	mp := &model.MethodPostings{}
	in := model.NewInterner(&mp.Strings)
	ut := newUnitTable(&mp.Units, in)
	owner := ut.row(l.lk.unitID(l.self))
	for _, r := range rows {
		unit := model.NoIndex
		if r.resolved {
			unit = ut.row(r.decl)
		}
		mp.Key, mp.Match, mp.Sig = append(mp.Key, r.key), append(mp.Match, in.Intern(r.match)), append(mp.Sig, r.sig)
		mp.Owner, mp.Pkg, mp.Type = append(mp.Owner, owner), append(mp.Pkg, in.Intern(r.pkg)), append(mp.Type, in.Intern(r.typ))
		mp.TypeKey, mp.TypeDecl = append(mp.TypeKey, r.tkey), append(mp.TypeDecl, r.tdecl)
		mp.Unit, mp.Decl = append(mp.Unit, unit), append(mp.Decl, r.key2)
		mp.Recv, mp.Name, mp.Ptr = append(mp.Recv, optStr(in, r.recv)), append(mp.Name, optStr(in, r.name)), append(mp.Ptr, r.ptr)
		mp.Open, mp.Tree = append(mp.Open, r.open), append(mp.Tree, optStr(in, r.tree))
	}
	return mp
}

// valuePostings is the unit's value-posting portion — every callable its scan posts (ScanValues), by posting key,
// with every declaration the reference resolves to — and its values-taken portion: the repository callables of
// those rows whose value is taken, by target unit (a method posted by its name only is not taken).
func (l *linker) valuePostings(scan *model.LinkScan) (*model.ValuePostings, *model.ValuesTaken) {
	type row struct {
		sig, key model.KeyHash
		id       unitID
		method   bool
	}
	var rows []row
	v := &scan.Values
	str := func(x model.StrIx) string { return scan.Strings.At(x) }
	for i := range v.Sig {
		s := sym{kind: model.SymFunction, pkg: str(v.Pkg[i]), recv: str(v.Recv[i]), name: str(v.Name[i]), ord: v.Ord[i]}
		for _, t := range l.lk.resolve(nil, s) {
			id := t.ext
			if t.repo {
				id = l.lk.unitID(t.unit)
			}
			rows = append(rows, row{sig: v.Sig[i], key: t.key, id: id, method: v.Method[i] != 0})
		}
	}
	var taken []takenRow
	for _, r := range rows {
		if !r.method && r.id.kind == model.LinkUnitRepo {
			taken = append(taken, takenRow{id: r.id, key: r.key})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if c := bytes.Compare(a.sig[:], b.sig[:]); c != 0 {
			return c < 0
		}
		if idLess(a.id, b.id) || idLess(b.id, a.id) {
			return idLess(a.id, b.id)
		}
		return bytes.Compare(a.key[:], b.key[:]) < 0
	})
	vp := &model.ValuePostings{}
	in := model.NewInterner(&vp.Strings)
	ut := newUnitTable(&vp.Units, in)
	for i, r := range rows {
		if i > 0 && r.sig == rows[i-1].sig && r.key == rows[i-1].key {
			continue // one (signature, callable) once: the first in canonical unit order
		}
		vp.Sig, vp.Unit, vp.Key = append(vp.Sig, r.sig), append(vp.Unit, ut.row(r.id)), append(vp.Key, r.key)
	}
	return vp, valuesTaken(taken)
}

// nodeRequests is the unit's node-request portion: every library interface its scan's method sets list (called or
// not: the caller sets of its implementers' methods depend on it), the library-interface, structural and fallback
// nodes its call rows name, every interface-method node they call through (RequestCalled), and, under its own key
// (takenNodeKey), every interface-method or structural node whose method its creation rows take as a value. A repository
// interface's nodes are its declaring unit's.
func (l *linker) nodeRequests(scan *model.LinkScan) *model.NodeRequests {
	type req struct {
		key      model.KeyHash
		kind     model.NodeRequestKind
		n        nodeRef
		methods  []ifaceMethod
		struc    bool
		fallback fallbackReq
	}
	var rs []req
	seen := map[model.KeyHash]bool{}
	for _, d := range scanIfaces(scan, true) {
		if k := ifaceRequestKey(d.pkg, d.typ); !seen[k] {
			seen[k] = true
			rs = append(rs, req{key: k, kind: model.RequestInterface, n: nodeRef{pkg: d.pkg, typ: d.typ}, methods: d.methods, struc: d.structural})
		}
	}
	for i := range l.out.Nodes.Key {
		n := outputNode(l.out, i)
		if v, ok := l.nominal[n.key]; ok {
			if !seen[n.key] {
				seen[n.key] = true
				rs = append(rs, req{key: n.key, kind: v.mode, n: n})
			}
			continue
		}
		switch n.kind {
		case model.DispatchInterface:
			if !seen[n.key] {
				seen[n.key] = true
				rs = append(rs, req{key: n.key, kind: model.RequestCalled})
			}
			if l.lk.repo[n.pkg] {
				continue
			}
			if k := ifaceRequestKey(n.pkg, n.typ); !seen[k] {
				seen[k] = true
				t, ok := l.lk.typ(n.pkg, n.typ)
				rs = append(rs, req{key: k, kind: model.RequestInterface, n: n, methods: l.ifaceMethods(n.pkg, n.typ),
					struc: ok && l.lk.r.Types.Flags[t]&model.SurfaceStructural != 0})
			}
		case model.DispatchStructural:
			if !seen[n.key] {
				seen[n.key] = true
				rs = append(rs, req{key: n.key, kind: model.RequestStructural, n: n})
			}
		case model.DispatchVirtual:
			if !seen[n.key] {
				seen[n.key] = true
				rs = append(rs, req{key: n.key, kind: model.RequestVirtual, n: n})
			}
		case model.DispatchInvalid, model.DispatchFallback:
		}
	}
	for _, e := range l.edges {
		d := e.dst
		if e.kind == model.EdgeKFallback && !seen[d.Key] {
			seen[d.Key] = true
			rs = append(rs, req{key: d.Key, kind: model.RequestFallback, fallback: l.fallbacks[d.Key]})
		}
		if !callKinds[e.kind] {
			continue
		}
		if k := takenNodeKey(d.Key); l.out.Units.Kind[d.Unit] == model.LinkUnitDispatch && e.aux&model.AuxCreation != 0 && !seen[k] {
			seen[k] = true
			rs = append(rs, req{key: k, kind: model.RequestCalled})
		}
	}
	sort.Slice(rs, func(i, j int) bool { return bytes.Compare(rs[i].key[:], rs[j].key[:]) < 0 })
	nr := &model.NodeRequests{}
	in := model.NewInterner(&nr.Strings)
	for _, r := range rs {
		n := r.n
		nr.Key, nr.Kind = append(nr.Key, r.key), append(nr.Kind, r.kind)
		nr.Pkg, nr.Type = append(nr.Pkg, optStr(in, n.pkg)), append(nr.Type, optStr(in, n.typ))
		first := uint32(len(nr.MName))
		var sig, class, target model.KeyHash
		name, match, seal := "", "", ""
		compl, reason := model.CompletenessInvalid, model.ReasonInvalid
		switch r.kind {
		case model.RequestInterface:
			for _, m := range r.methods {
				nr.MName, nr.MMatch, nr.MSig = append(nr.MName, in.Intern(m.name)), append(nr.MMatch, in.Intern(m.match)), append(nr.MSig, m.sig)
				nr.MTree = append(nr.MTree, optStr(in, m.tree))
			}
		case model.RequestStructural:
			name, match, sig, compl, reason, seal = n.name, n.match, n.sig, n.compl, n.reason, l.seals[r.key]
		case model.RequestVirtual:
			v := l.virtual[r.key]
			name, match, sig, compl, reason, class, target = n.name, n.match, n.sig, n.compl, n.reason, v.class, v.target
		case model.RequestNominal, model.RequestNominalVirtual, model.RequestNominalSuper:
			v := l.nominal[r.key]
			name, match, compl, reason, class, target = n.name, n.match, n.compl, n.reason, v.class, v.target
		case model.RequestFallback:
			name = r.fallback.name
		case model.RequestInvalid, model.RequestCalled:
		}
		var struc uint8
		if r.struc {
			struc = 1
		}
		nr.Class, nr.Target, nr.Structural = append(nr.Class, class), append(nr.Target, target), append(nr.Structural, struc)
		nr.Basis, nr.Arity = append(nr.Basis, r.fallback.basis), append(nr.Arity, r.fallback.arity)
		nr.Name, nr.Match, nr.Sig = append(nr.Name, optStr(in, name)), append(nr.Match, optStr(in, match)), append(nr.Sig, sig)
		nr.Compl, nr.Reason, nr.Seal = append(nr.Compl, compl), append(nr.Reason, reason), append(nr.Seal, optStr(in, seal))
		nr.Methods = append(nr.Methods, model.Span{Off: first, N: uint32(len(nr.MName)) - first})
	}
	return nr
}

// putPortions writes the unit's portion blob — its portions (method postings, value postings, node requests, index
// keys, values taken, their cumulative digests), its tables and its incoming list il — and returns its address.
func (l *linker) putPortions(ctx context.Context, rd store.Reader, scan *model.LinkScan, il *store.IncomingList) (store.Addr, error) {
	b := store.NewBuilder(store.KindPortion, store.NewStamps(0))
	values, taken := l.valuePostings(scan)
	v := &portionView{methods: l.methodPostings(scan), values: values, reqs: l.nodeRequests(scan), keys: l.indexKeys(),
		layouts: l.layouts, consts: l.constPostings(), hier: l.hierarchyPostings()}
	ds := &model.PortionDigests{Methods: cumulative(v, structMethods), Values: cumulative(v, structValues),
		Requests: cumulative(v, structRequests), Index: cumulative(v, structIndex), Layouts: cumulative(v, structLayouts),
		Consts: cumulative(v, structConsts), Hierarchy: cumulative(v, structHierarchy)}
	for _, sec := range []struct {
		kind store.SectionKind
		v    any
	}{{store.SecMethodPostings, v.methods}, {store.SecValuePostings, v.values}, {store.SecConstPostings, v.consts},
		{store.SecNodeRequests, v.reqs},
		{store.SecIndexKeys, v.keys}, {store.SecLayoutPostings, v.layouts}, {store.SecHierarchyPostings, v.hier}, {store.SecValuesTaken, taken}, {store.SecPortionDigests, ds},
		{store.SecLinkTables, l.out}, {store.SecIncoming, il}} {
		if err := b.Add(sec.kind, 0, 0, sec.v); err != nil {
			return store.Addr{}, err
		}
	}
	data, err := b.Bytes()
	if err != nil {
		return store.Addr{}, err
	}
	return l.put(ctx, rd, store.KindPortion, data)
}
