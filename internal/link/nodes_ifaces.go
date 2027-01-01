package link

import (
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// declared is one repository interface a unit's scan lists: its identity, whether the language seals it, and its
// methods by method key.
type declared struct {
	pkg, typ string
	decl     model.KeyHash // its declaration key
	sealed   bool          // no code outside the repository implements it (SurfaceSealed): its implementer set is closed
	closed   bool          // a call through it runs only repository code (callsSealed): its nodes are closed
	// structural: the language satisfies it by method set (SurfaceStructural), so its implementers are stated
	// (Implementers); another interface's are candidates only (a method-set match is no declared fact)
	structural bool
	methods    []ifaceMethod
}

// callsSealed reports whether a call through an interface of surface flags f runs only repository code, as the
// language states it: no code outside the repository implements it (SurfaceSealed), or none declares its methods
// (SurfaceMethodsSealed). Its dispatch nodes are then closed, one per view of its package (sealedView).
func callsSealed(f model.SurfaceFlags) bool {
	return f&model.SurfaceForeign == 0 && f&(model.SurfaceSealed|model.SurfaceMethodsSealed) != 0
}

// scanIfaces are the interfaces of scan sc's method sets with at least one method: the library interfaces it
// mentions (foreign) or the repository interfaces it declares.
func scanIfaces(sc *model.LinkScan, foreign bool) []declared {
	ms := &sc.Methods
	str := func(x model.StrIx) string { return sc.Strings.At(x) }
	var out []declared
	for t := range ms.Pkg {
		f := ms.Flags[t]
		if f&model.SurfaceInterface == 0 || (f&model.SurfaceForeign != 0) != foreign || ms.ValueCount[t] == 0 {
			continue
		}
		d := declared{pkg: str(ms.Pkg[t]), typ: str(ms.Name[t]), decl: ms.Decl[t], sealed: f&model.SurfaceSealed != 0,
			closed: callsSealed(f), structural: f&model.SurfaceStructural != 0}
		for j := ms.ValueFirst[t]; j < ms.ValueFirst[t]+ms.ValueCount[t]; j++ {
			d.methods = append(d.methods, ifaceMethod{name: str(ms.DeclName[j]), match: str(ms.Match[j]), sig: ms.Sig[j],
				tree: optAt(&sc.Strings, ms.Tree[j])})
		}
		sort.Slice(d.methods, func(i, j int) bool {
			return methodKey(d.methods[i].match, d.methods[i].sig) < methodKey(d.methods[j].match, d.methods[j].sig)
		})
		out = append(out, d)
	}
	return out
}

// scanEmpty are the interfaces with no method a unit's scan declares that its language satisfies by method set: every
// type satisfies them, so they have no node and no implementer listed, only their completeness (ReasonByShape).
func scanEmpty(sc *model.LinkScan) []declared {
	ms := &sc.Methods
	var out []declared
	for t := range ms.Pkg {
		f := ms.Flags[t]
		if f&model.SurfaceInterface != 0 && f&model.SurfaceStructural != 0 && f&model.SurfaceForeign == 0 && ms.ValueCount[t] == 0 {
			out = append(out, declared{pkg: sc.Strings.At(ms.Pkg[t]), typ: sc.Strings.At(ms.Name[t]), decl: ms.Decl[t]})
		}
	}
	return out
}

// libraryDecl is the library declaration of method name of interface (pkg, typ) that a unit of library code declares
// (an npm package's interface in the checkout's node_modules, a library slice's): the external declaration of its
// published identity (catalog.Named: the name the catalogue's rules key it by, the stub's), as a direct call of a
// library method names it (libraryTarget).
func libraryDecl(cat *catalog.Catalog, pkg, typ, name string) nodeCand {
	c := catalog.Callee{Pkg: pkg, Recv: typ, Name: name}
	if cat != nil {
		c = cat.Named(c)
	}
	return nodeCand{id: unitID{path: c.Pkg, kind: model.LinkUnitLibrary}, key: externalKey(c.Pkg, c.Recv, c.Name), recv: c.Recv, name: c.Name}
}

// addLibraryDecls lists, at each node of ns (the nodes of interface d's methods, d declared by a unit of library code),
// the library declaration of its method as a candidate: the library's own object implements the interface, so a call
// through the node may run it, and its catalogue rule states what it does (the node's candidate rule, derive across's
// libraryRows, wiring and effect roles). The node's set stays as it is (Open: outside code implements it too).
func addLibraryDecls(ns []builtNode, d declared, cat *catalog.Catalog) {
	for k := range ns {
		c := libraryDecl(cat, d.pkg, d.typ, ns[k].ref.name)
		if !slices.ContainsFunc(ns[k].cands, func(x nodeCand) bool { return x.id == c.id && x.key == c.key }) {
			ns[k].cands = append(ns[k].cands, c)
		}
	}
}

// ifaceMethod is one method of an interface's method set.
type ifaceMethod struct {
	name, match string
	sig         model.KeyHash
	tree        string // its signature tree (sigTree)
}

// ifaceMethods are the methods of interface type (pkg, typ) in the record, sorted by method key.
func (l *linker) ifaceMethods(pkg, typ string) []ifaceMethod {
	r := l.lk.r
	t, ok := l.lk.typ(pkg, typ)
	if !ok {
		return nil
	}
	var out []ifaceMethod
	for m := r.Types.MethFirst[t]; m < r.Types.MethFirst[t]+r.Types.MethCount[t]; m++ {
		out = append(out, ifaceMethod{name: l.lk.str(r.Methods.Method[m]), match: l.lk.str(r.Methods.Name[m]), sig: r.Methods.Sig[m],
			tree: optAt(&r.Strings, r.Methods.Tree[m])})
	}
	sort.Slice(out, func(i, j int) bool { return methodKey(out[i].match, out[i].sig) < methodKey(out[j].match, out[j].sig) })
	return out
}

// interfaceNodes are the nodes of interface d's methods, keyed with view (ifaceNodeKey): its implementers joined
// over its methods' postings and the functions written to a method (memberValue), each node marked called and taken as
// partReader.status says.
func (pr *partReader) interfaceNodes(d declared, view []unitID, compl model.Completeness, reason model.Reason, work *int64) ([]builtNode, []implementer, model.Reason, error) {
	runs := make([]postingRun, len(d.methods))
	called, taken := make([]bool, len(d.methods)), make([]bool, len(d.methods))
	for k, me := range d.methods {
		var err error
		if runs[k], err = pr.methodRun(me.match, me.sig); err != nil {
			return nil, nil, 0, err
		}
		if called[k], taken[k], err = pr.status(ifaceNodeKey(d.pkg, d.typ, me.match, view)); err != nil {
			return nil, nil, 0, err
		}
	}
	nodes, impls, why, err := ifaceSet(d.pkg, d.typ, view, d.methods, runs, compl, reason, called, taken, work)
	if err != nil {
		return nil, nil, 0, err
	}
	for k := range nodes {
		if err := pr.addMemberValues(&nodes[k], d, work); err != nil {
			return nil, nil, 0, err
		}
	}
	return nodes, impls, why, nil
}

// addMemberValues adds to node n, of a method of interface d, the functions written to that method as candidates. A part of
// the postings that is absent opens the node, as an absent run does (ifaceSet).
func (pr *partReader) addMemberValues(n *builtNode, d declared, work *int64) error {
	r, err := pr.run(memberValueKey(d.pkg, d.typ, n.ref.name))
	if err != nil {
		return err
	}
	if r.absent != model.ReasonInvalid {
		n.ref.compl, n.ref.reason = model.CompletenessOpen, model.ReasonInternalFailure
		return nil
	}
	cs := candSet{}
	for _, c := range n.cands {
		cs.add(c)
	}
	for _, x := range r.refs() {
		*work++
		if c, ok := postingCand(x.p, x.i, 0); ok && !slices.ContainsFunc(cs.out, func(h nodeCand) bool { return h.id == c.id && h.key == c.key }) {
			cs.add(c)
		}
	}
	n.cands = cs.out
	return nil
}
