package across

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Entries by implementation (owners O21-2, O21-4: kept, labelled convention, never exact). A framework
// calls the methods of an interface on the values handed to it; the code handing them over is not in the repository.
// Which repository method a framework call of an interface method reaches, per implementing type, is link's nodes
// step's answer (the candidates of the interface's method nodes, each with its implementer's type key): a part reads
// it from the node portions holding the interface's nodes and records what it read (AcrossNodeReads).
//   - an assertion (any conversion) of a repository type's value to a catalogued entry interface: a row per method
//     node of the interface, the candidate the converted value's type reaches, at the converting body;
//   - a repository interface declared under a convention name, in any file (generated or not: the old code's
//     service entries matched the name alone): a row per candidate whose
//     implementer is declared outside the interface's package (the generator's stub type is no implementer; a stub
//     method promoted into a server is a row), at the interface's file, with no body (Row NoIndex);
//   - a catalogued entry interface by identity that the repository declares (its own path): a row per candidate of
//     every implementer, asserted or not (old L4: the full method set is the evidence; driver, M38-declared-impl),
//     at the interface's file, with no body;
//   - a fork's entry interface the repository declares at the framework's module-relative path, when it declares
//     every identity interface of the framework relative to the same root (old L5): as the item above, for the
//     methods the framework calls, each of its own kind; a framework whose source was not read gives one row per
//     kind naming no callable, Open NotBuilt;
//   - a function declaring a result of a catalogued handler type: the closure each return passes there, at the
//     function's body (owner O21-4);
//   - an assertion to, or a declaration of, a catalogued interface at another major version than its rule was read
//     at, and a file's unresolved import of a package holding catalogued entry interfaces: one row per kind naming
//     no callable, Open (NotBuilt; the import's reason), so no answer resting on the file's entries is complete.
// Every row is basis Convention, Open with ReasonOutsideCode (the wiring is outside the code), Item NoIndex. A method
// node whose candidates the value's type has none of is a row with no callable: OutsideCode when the type's
// candidate is a library declaration (the library's own code), else MissingType; a node portion that is absent is
// one row with no callable and its reason, an interface no unit built nodes of one row NotBuilt.

// conventionNode is one method node of an interface as a node portion states it: its name, its repository
// candidates and the library candidates' implementer types.
type conventionNode struct {
	name    string
	cands   []conventionCand
	libRecv map[model.KeyHash]bool // implementer types whose candidate is a library declaration
}

// conventionCand is a repository candidate: the callable, its implementer's type key and declaring package.
type conventionCand struct {
	key, recv model.KeyHash
	implPkg   string
}

// partialImpl is a type that may implement an interface (Implementers.ImplOpen: its method set holds some of the
// interface's methods and may hold the others) and lacks a candidate at some of its nodes: its package.
type partialImpl struct {
	recv    model.KeyHash
	implPkg string
}

// nodeReader reads the node portions of interfaces for a part, once per interface, and records each read's digest.
type nodeReader struct {
	ctx   context.Context
	rd    store.Reader
	src   Source
	reads map[[2]string]model.KeyHash
	w     *work
	// read are the library candidates of each interface's method nodes, by method name, once read
	// (libraryCandidates)
	read map[[2]string]map[string][]catalog.Callee
	repo map[string]bool // the repository's import paths (StepInput.repoPaths)
}

// nodesDigest is the digest of the node portions holding an interface's nodes (or why one is absent).
func nodesDigest(addrs []store.Addr, absent model.Reason, w *work) model.KeyHash {
	h := sha256.New()
	h.Write([]byte("interface nodes " + absent.String()))
	for _, a := range addrs {
		w.Add(1)
		h.Write(a[:])
	}
	var k model.KeyHash
	copy(k[:], h.Sum(nil))
	return k
}

// nodes are interface pkg.typ's method nodes, by name, merged over the portions holding them, and its partial
// implementers in key order; absent is why one is missing (no node is then named).
func (nr *nodeReader) nodes(pkg, typ string) ([]conventionNode, []partialImpl, model.Reason, error) {
	addrs, absent := nr.src.InterfaceNodes(pkg, typ)
	nr.reads[[2]string{pkg, typ}] = nodesDigest(addrs, absent, nr.w)
	if absent != model.ReasonInvalid {
		return nil, nil, absent, nil
	}
	byName := map[string]*conventionNode{}
	var names []string
	open := map[model.KeyHash]bool{} // implementer types an Implementers row lists as possible only
	for _, a := range addrs {
		nr.w.Add(1)
		if err := nr.portion(a, pkg, typ, byName, &names, open); err != nil {
			return nil, nil, model.ReasonInvalid, err
		}
	}
	sort.Strings(names)
	out := make([]conventionNode, len(names))
	held := map[model.KeyHash]int{} // per possible implementer, the nodes it has a candidate at
	pkgOf := map[model.KeyHash]string{}
	for i, n := range names {
		nr.w.Add(1)
		out[i] = *byName[n]
		seen := map[model.KeyHash]bool{}
		for _, c := range out[i].cands {
			nr.w.Add(1)
			if open[c.recv] && !seen[c.recv] {
				seen[c.recv] = true
				held[c.recv]++
				pkgOf[c.recv] = c.implPkg
			}
		}
	}
	var part []partialImpl
	for r, k := range held {
		nr.w.Add(1)
		if k < len(out) {
			part = append(part, partialImpl{recv: r, implPkg: pkgOf[r]})
		}
	}
	sort.Slice(part, func(i, j int) bool { return bytes.Compare(part[i].recv[:], part[j].recv[:]) < 0 })
	return out, part, model.ReasonInvalid, nil
}

// libraryCandidates are the library declarations among the candidates of the method node of the interface method
// callee names (its Pkg, its Recv the interface, its Name the method), and the digest of the node portions read (the
// part records the read, nodeReader.reads). An interface whose nodes are absent, or no node of the method, has none.
func (nr *nodeReader) libraryCandidates(callee catalog.Callee) ([]catalog.Callee, model.KeyHash, error) {
	if !nr.repo[callee.Pkg] {
		// a library interface's call: its contract rule, if any, states every implementation (libraryRows); its
		// candidates are not read
		return nil, model.KeyHash{}, nil
	}
	k := [2]string{callee.Pkg, callee.Recv}
	read, ok := nr.read[k]
	if !ok {
		addrs, absent := nr.src.InterfaceNodes(callee.Pkg, callee.Recv)
		nr.reads[k] = nodesDigest(addrs, absent, nr.w)
		read = map[string][]catalog.Callee{}
		for _, a := range addrs {
			nr.w.Add(1)
			if err := nr.libraryPortion(a, callee.Pkg, callee.Recv, read); err != nil {
				return nil, model.KeyHash{}, err
			}
		}
		if nr.read == nil {
			nr.read = map[[2]string]map[string][]catalog.Callee{}
		}
		nr.read[k] = read
	}
	return read[callee.Name], nr.reads[k], nil
}

// libraryPortion adds to byName the library candidates of the method nodes of interface pkg.typ the node portion at
// a holds, by method name, each once in portion order.
func (nr *nodeReader) libraryPortion(a store.Addr, pkg, typ string, byName map[string][]catalog.Callee) (err error) {
	m, err := nr.rd.Source.Open(nr.ctx, nr.rd.Project, a)
	if err != nil {
		return fmt.Errorf("opening node portion %s: %w", a, err)
	}
	defer func() { err = errors.Join(err, m.Close()) }()
	i, ok := m.First(store.SecNodePortion)
	if !ok {
		return fmt.Errorf("%w: blob %s holds no node portion", store.ErrCorrupt, a)
	}
	p := &model.NodePortion{}
	if err := m.View(i, store.SecNodePortion, p); err != nil {
		return err
	}
	if err := store.CheckWrittenNodePortion(p); err != nil {
		return err
	}
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return p.Strings.At(x)
	}
	nd, c := &p.Nodes, &p.Candidates
	for n := range nd.Key {
		nr.w.Add(1)
		if nd.Kind[n] != model.DispatchInterface || str(nd.Pkg[n]) != pkg || str(nd.Type[n]) != typ {
			continue
		}
		name := str(nd.Name[n])
		for j := nd.Cand[n].Off; j < nd.Cand[n].Off+nd.Cand[n].N; j++ {
			nr.w.Add(1)
			if c.Rule[j] == model.RuleNone && p.Units.Kind[c.Unit[j]] == model.LinkUnitRepo {
				continue
			}
			lc := catalog.Callee{Pkg: str(p.Units.Path[c.Unit[j]]), Recv: str(p.CandRecv[j]), Name: str(p.CandName[j])}
			if !slices.Contains(byName[name], lc) {
				byName[name] = append(byName[name], lc)
			}
		}
	}
	return nil
}

// isPartial reports whether recv is one of part's types.
func isPartial(part []partialImpl, recv model.KeyHash, w *work) bool {
	for _, p := range part {
		w.Add(1)
		if p.recv == recv {
			return true
		}
	}
	return false
}

// hasCand reports whether node n has a candidate of implementer recv.
func (n *conventionNode) hasCand(recv model.KeyHash, w *work) bool {
	for _, c := range n.cands {
		w.Add(1)
		if c.recv == recv {
			return true
		}
	}
	return false
}

// portion adds the nodes of pkg.typ that the node portion at a holds.
func (nr *nodeReader) portion(a store.Addr, pkg, typ string, byName map[string]*conventionNode, names *[]string,
	open map[model.KeyHash]bool) (err error) {
	m, err := nr.rd.Source.Open(nr.ctx, nr.rd.Project, a)
	if err != nil {
		return fmt.Errorf("opening node portion %s: %w", a, err)
	}
	defer func() { err = errors.Join(err, m.Close()) }()
	i, ok := m.First(store.SecNodePortion)
	if !ok {
		return fmt.Errorf("%w: blob %s holds no node portion", store.ErrCorrupt, a)
	}
	p := &model.NodePortion{}
	if err := m.View(i, store.SecNodePortion, p); err != nil {
		return err
	}
	if err := store.CheckWrittenNodePortion(p); err != nil {
		return err
	}
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return p.Strings.At(x)
	}
	implPkg := map[model.KeyHash]string{} // implementer type key → its declaring package
	im := &p.Implementers
	for j := range im.ImplType {
		nr.w.Add(1)
		implPkg[im.ImplType[j]] = str(p.Units.Path[im.ImplUnit[j]])
		if im.ImplOpen[j] != 0 {
			open[im.ImplType[j]] = true
		}
	}
	nd, c := &p.Nodes, &p.Candidates
	for n := range nd.Key {
		nr.w.Add(1)
		if nd.Kind[n] != model.DispatchInterface || str(nd.Pkg[n]) != pkg || str(nd.Type[n]) != typ {
			continue
		}
		name := str(nd.Name[n])
		cn, ok := byName[name]
		if !ok {
			cn = &conventionNode{name: name, libRecv: map[model.KeyHash]bool{}}
			byName[name] = cn
			*names = append(*names, name)
		}
		for j := nd.Cand[n].Off; j < nd.Cand[n].Off+nd.Cand[n].N; j++ {
			nr.w.Add(1)
			if c.Rule[j] != model.RuleNone || p.Units.Kind[c.Unit[j]] != model.LinkUnitRepo {
				cn.libRecv[c.Recv[j]] = true
				continue
			}
			ip, ok := implPkg[c.Recv[j]]
			if !ok {
				return fmt.Errorf("%w: candidate %x of %s.%s names an implementer the portion does not list", store.ErrCorrupt, c.Key[j][:4], typ, name)
			}
			cand := conventionCand{key: c.Key[j], recv: c.Recv[j], implPkg: ip}
			if !containsCand(cn.cands, cand, nr.w) {
				cn.cands = append(cn.cands, cand)
			}
		}
	}
	return nil
}

func containsCand(cs []conventionCand, c conventionCand, w *work) bool {
	for _, x := range cs {
		w.Add(1)
		if x.key == c.key && x.recv == c.recv {
			return true
		}
	}
	return false
}

// conventionEntries adds the part's entries by implementation: assertions and handler factories in its bodies, and
// the convention, identity and fork interfaces its files declare (unit path pkg); a convention interface only when
// the part's files import (imports) a package the rule names. The part records the entry interfaces' digest once (a
// miss included).
func (po *partOutput) conventionEntries(nr *nodeReader, groups []derive.FunctionGroup, body *store.Blob,
	files map[uint32]*model.FileFragment, imports []string, pkg string, lib *Library) error {
	_, d := lib.Interface("", "")
	po.lookups[catalog.InterfacesKey()] = d
	results := map[uint32]map[model.DeclIx][]model.DeclIx{} // per file, each callable's result declarations
	for _, g := range groups {
		po.w.Add(1)
		f, ok := files[g.File]
		if !ok {
			return fmt.Errorf("%w: group %s names file %d the part does not hold", store.ErrCorrupt, g.Label, g.File)
		}
		if _, ok := results[g.File]; !ok {
			results[g.File] = resultDecls(f, po.w)
		}
		closures := map[uint32]model.KeyHash{} // the group's closures by ordinal (as groupInputs keys them)
		for _, row := range g.Rows {
			po.w.Add(1)
			if int(row) >= len(f.Callables.Decl) {
				return fmt.Errorf("%w: group %s names callable %d of %d", store.ErrCorrupt, g.Label, row, len(f.Callables.Decl))
			}
			if d := f.Callables.Decl[row]; f.Decls.Kind[d] == model.DeclCallable && model.CallableKind(f.Decls.Sub[d]) == model.CallableClosure {
				closures[f.Decls.Ord[d]] = f.Decls.Key[d]
			}
		}
		for i, row := range g.Rows {
			po.w.Add(1)
			b := &model.Body{}
			if err := body.View(g.Secs[i], store.SecBody, b); err != nil {
				return err
			}
			if err := po.assertions(nr, b, g.File, row, lib); err != nil {
				return fmt.Errorf("%s: %w", g.Label, err)
			}
			if err := po.handlerFactory(b, f, results[g.File][f.Callables.Decl[row]], closures, g.File, row, lib); err != nil {
				return fmt.Errorf("%s: %w", g.Label, err)
			}
		}
	}
	ords := make([]uint32, 0, len(files))
	for k := range files {
		po.w.Add(1)
		ords = append(ords, k)
	}
	sort.Slice(ords, func(i, j int) bool { return ords[i] < ords[j] })
	for _, k := range ords {
		f := files[k]
		po.w.Add(1)
		po.unresolvedImports(f, k, lib)
		dc := &f.Decls
		for i, kind := range dc.Kind {
			po.w.Add(1)
			if kind != model.DeclTypeDecl || model.TypeDeclKind(dc.Sub[i]) != model.TypeDeclInterface || dc.Parent[i] != model.NoDecl ||
				dc.Name[i] == model.NoStr {
				continue
			}
			name := f.Strings.At(dc.Name[i])
			if rule := lib.Convention(name); rule != nil {
				// a convention's name is any code's without the framework's import: no entry
				if slices.ContainsFunc(imports, rule.Imported) {
					if err := po.declaredRows(nr, rule, pkg, k); err != nil {
						return err
					}
				}
				continue
			}
			if rule, _ := lib.Interface(pkg, name); rule != nil && rule.Fork == nil && !rule.Func {
				// a catalogued entry interface by identity, declared by the repository at its own path (ibc-go's
				// IBCModule in ibc-go): its implementers by method set are its entries, asserted or not (old L4)
				if err := po.declaredRows(nr, rule, pkg, k); err != nil {
					return err
				}
				continue
			}
			if rule := lib.OtherMajor(pkg, name); rule != nil {
				// the library itself at another major version than its rule was read at: what it calls is not read
				po.addOpenKinds(rule, model.ReasonNotBuilt, k, model.NoIndex)
				continue
			}
			if err := po.forkRows(nr, pkg, name, k, lib); err != nil {
				return err
			}
		}
	}
	return nil
}
