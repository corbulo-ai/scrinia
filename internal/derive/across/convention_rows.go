package across

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// unresolvedImports adds, per import of file f (at file) that did not resolve, one row per kind of each entry
// interface and handler type the catalogue holds of the imported package, at any major version, naming no callable,
// Open with the import's reason: the file's assertions to the interface and its handler factories are not stated
// (no type of the package is known, so neither is a conversion to it nor a result of it).
func (po *partOutput) unresolvedImports(f *model.FileFragment, file uint32, lib *Library) {
	u := &f.Unresolveds
	for i, k := range u.Kind {
		po.w.Add(1)
		if k != model.UnresolvedImport || u.Name[i] == model.NoStr {
			continue
		}
		for _, rule := range lib.PackageInterfaces(f.Strings.At(u.Name[i])) {
			po.w.Add(1)
			po.addOpenKinds(rule, u.Reason[i], file, model.NoIndex)
		}
	}
}

// declaredRows adds the rows of entry interface rule declared by the repository in package pkg, at file: a row per
// candidate of each method node the framework calls (rule.MethodEntry), of each implementer (of another package than
// the interface's in the convention form).
func (po *partOutput) declaredRows(nr *nodeReader, rule *catalog.EntryInterface, pkg string, file uint32) error {
	nodes, part, absent, err := nr.nodes(pkg, rule.Name)
	if err != nil {
		return err
	}
	if absent != model.ReasonInvalid {
		po.addOpenKinds(rule, absent, file, model.NoIndex)
		return nil
	}
	implements := func(implPkg string) bool { return !rule.Convention || implPkg != pkg }
	for _, n := range nodes {
		po.w.Add(1)
		entry, called := rule.MethodEntry(n.name)
		if !called {
			continue
		}
		for _, c := range n.cands {
			po.w.Add(1)
			if !implements(c.implPkg) {
				continue
			}
			reason := model.ReasonOutsideCode
			if isPartial(part, c.recv, po.w) {
				reason = model.ReasonMissingType // the type may not implement the interface
			}
			po.addConvention(rule, entry, c.key, reason, file, model.NoIndex)
		}
		for _, p := range part {
			po.w.Add(1)
			if implements(p.implPkg) && !n.hasCand(p.recv, po.w) {
				// the method may be one the type's embedded unknown type has: no callable is named
				po.addConvention(rule, entry, model.KeyHash{}, model.ReasonMissingType, file, model.NoIndex)
			}
		}
	}
	return nil
}

// forkRows adds the rows of interface pkg.name declared at file when it is a fork entry interface of a framework the
// repository is, or forks: every identity interface of the framework is declared at the same paths relative to the
// root pkg is at. A read framework's rows are declaredRows; an unread one's name no callable (Open NotBuilt); an
// identity interface whose nodes are absent makes the rows Open with that reason.
func (po *partOutput) forkRows(nr *nodeReader, pkg, name string, file uint32, lib *Library) error {
	for _, m := range lib.Forks(pkg, name) {
		po.w.Add(1)
		held, absent, err := forkHeld(nr, m)
		switch {
		case err != nil:
			return err
		case absent != model.ReasonInvalid:
			po.addOpenKinds(m.Rule, absent, file, model.NoIndex)
		case !held:
		case m.Rule.Fork.Unread:
			po.addOpenKinds(m.Rule, model.ReasonNotBuilt, file, model.NoIndex)
		default:
			if err := po.declaredRows(nr, m.Rule, pkg, file); err != nil {
				return err
			}
		}
	}
	return nil
}

// forkHeld reports whether the repository declares every identity interface of m's framework relative to m's root;
// absent is why one's nodes are missing.
func forkHeld(nr *nodeReader, m catalog.ForkMatch) (held bool, absent model.Reason, err error) {
	for _, id := range m.Rule.Fork.Identity {
		nr.w.Add(1)
		nodes, _, absent, err := nr.nodes(m.Root+"/"+id.Rel, id.Name)
		switch {
		case err != nil:
			return false, model.ReasonInvalid, err
		case absent != model.ReasonInvalid:
			return false, absent, nil
		case len(nodes) == 0:
			return false, model.ReasonInvalid, nil
		}
	}
	return true, model.ReasonInvalid, nil
}

// resultDecls are file f's result declarations by their callable.
func resultDecls(f *model.FileFragment, w *work) map[model.DeclIx][]model.DeclIx {
	out := map[model.DeclIx][]model.DeclIx{}
	for i, k := range f.Decls.Kind {
		w.Add(1)
		if p := f.Decls.Parent[i]; k == model.DeclResult && p != model.NoDecl {
			out[p] = append(out[p], model.DeclIx(i))
		}
	}
	return out
}

// handlerFactory adds the rows of body b (at file, row) when its callable declares a result of a catalogued handler
// type (catalog.HandlerTypeOf; results are its result declarations in file f): the function value each return
// passes at that result is handed over as the handler. A closure of the group (closures, by ordinal) is the entry;
// any other value is one row naming no callable, Open NotBuilt: which function it holds is not traced here.
func (po *partOutput) handlerFactory(b *model.Body, f *model.FileFragment, results []model.DeclIx, closures map[uint32]model.KeyHash,
	file, row uint32, lib *Library) error {
	for _, r := range results {
		po.w.Add(1)
		t := f.Decls.Type[r]
		if t == model.NoType || int(t) >= len(f.Types.Kind) || f.Types.Kind[t] != model.TypeNamed {
			continue
		}
		s := f.Types.Sym[t]
		// a symbol with no package or no name (a module namespace in a type position: the package alone) names no
		// catalogued type
		if s == model.NoSym || int(s) >= len(f.Syms.Kind) || f.Syms.Recv[s] != model.NoStr || f.Syms.Pkg[s] == model.NoStr ||
			f.Syms.Name[s] == model.NoStr {
			continue
		}
		rule, _ := lib.Interface(f.Strings.At(f.Syms.Pkg[s]), f.Strings.At(f.Syms.Name[s]))
		if rule == nil || !rule.Func {
			continue
		}
		slot := f.Decls.Order[r]
		bl := &b.Blocks
		for k, exit := range bl.Exit {
			po.w.Add(1)
			if exit != model.ExitReturn {
				continue
			}
			a := bl.Args[k]
			if slot >= a.N || int(a.Off+a.N) > len(b.Operands) {
				return fmt.Errorf("%w: return of block %d passes %d values, not result %d", store.ErrCorrupt, k, a.N, slot)
			}
			x := b.Operands[a.Off+slot]
			key := model.KeyHash{}
			if int(x) < len(b.Ops.Kind) && b.Ops.Kind[x] == model.OpClosure {
				if c := model.SymIx(b.Ops.A[x]); int(c) < len(b.Syms.Ord) {
					key = closures[b.Syms.Ord[c]]
				}
			}
			if key == (model.KeyHash{}) {
				po.addConvention(rule, rule.Entry, key, model.ReasonNotBuilt, file, row)
				continue
			}
			po.addConvention(rule, rule.Entry, key, model.ReasonOutsideCode, file, row)
		}
	}
	return nil
}
