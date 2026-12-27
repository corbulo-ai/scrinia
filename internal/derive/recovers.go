package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// A panic leaves a callable unless a call it deferred stops it: a deferred callable whose own body calls recover (a
// recover reached through a further call stops nothing). A callable that would only panic but defers such a call
// returns, so the never-returns solve and derive's recover edges read the same fact: per deferred call, whether its
// callee calls recover itself, known for the closures of the deferring function's group and for the callables of
// the build units the solve holds (its own, its group's, the units it names); any other deferred callee (a library
// callee, a function value, a callable of a unit whose never-returns unit failed) may.

// callsRecover reports whether a body calls recover itself.
func callsRecover(b *model.Body) bool {
	for _, k := range b.Ops.Kind {
		if k == model.OpRecover {
			return true
		}
	}
	return false
}

// recoversAlways reports whether a body, deferred, stops every panic: it calls recover in its entry block (which runs
// on every path through it) and has no panic exit of its own (a re-panic passes the panic on). A body whose recover
// is on some paths only, or that panics, calls recover but may let a panic go on.
func recoversAlways(b *model.Body) bool {
	for _, ex := range b.Blocks.Exit {
		if ex == model.ExitPanic {
			return false
		}
	}
	if len(b.Blocks.Ops) == 0 {
		return false
	}
	sp := b.Blocks.Ops[0]
	for i := sp.Off; i < sp.Off+sp.N && int(i) < len(b.Ops.Kind); i++ {
		if b.Ops.Kind[i] == model.OpRecover {
			return true
		}
	}
	return false
}

// rootDecl is the top-level callable declaration a declaration is nested in (itself when it is one).
func rootDecl(f *model.FileFragment, d model.DeclIx) model.DeclIx {
	root := d
	for steps := 0; steps < len(f.Decls.Kind); steps++ {
		p := f.Decls.Parent[root]
		if p == model.NoDecl || int(p) >= len(f.Decls.Kind) || f.Decls.Kind[p] != model.DeclCallable {
			break
		}
		root = p
	}
	return root
}

// closureKeys are, per file and top-level callable declaration, its closures' declaration keys by ordinal.
func closureKeys(files map[uint32]*model.FileFragment) map[uint32]map[model.DeclIx]map[uint32]model.KeyHash {
	out := map[uint32]map[model.DeclIx]map[uint32]model.KeyHash{}
	for file, f := range files {
		byRoot := map[model.DeclIx]map[uint32]model.KeyHash{}
		for d := range f.Decls.Kind {
			if f.Decls.Kind[d] != model.DeclCallable || model.CallableKind(f.Decls.Sub[d]) != model.CallableClosure {
				continue
			}
			root := rootDecl(f, model.DeclIx(d))
			if byRoot[root] == nil {
				byRoot[root] = map[uint32]model.KeyHash{}
			}
			byRoot[root][f.Decls.Ord[d]] = f.Decls.Key[d]
		}
		out[file] = byRoot
	}
	return out
}

// deferredCallee is the callee of op i when it is a deferred call: a named function's call key and package key (a
// method called on a receiver: its call key only), a
// closure literal's declaration key (from closures, the group's closures by ordinal; zero package key), or the zero
// key for a function value. ok is false when op i is no deferred call.
func deferredCallee(b *model.Body, i int, closures map[uint32]model.KeyHash) (k, pkg model.KeyHash, ok bool) {
	o := &b.Ops
	if o.Kind[i] != model.OpCall || model.CallMode(o.Sub[i]) != model.CallDefer {
		return k, pkg, false
	}
	if c, named := deferredStatic(b, i); named {
		if f := uint32(o.A[i]); model.FuncRefForm(o.Sub[f]) == model.FuncRefMethod {
			// A method called on a receiver: through an interface the method that runs is the dynamic type's, any
			// implementation, which may call recover; the body does not say whether the receiver's type is an
			// interface, so only the callable's own key is evidence (a callable the view holds), never its package.
			return c, model.KeyHash{}, true
		}
		return c, namedPkg(b, i), true
	}
	if f := uint32(o.A[i]); f < uint32(len(o.Kind)) && o.Kind[f] == model.OpClosure {
		if s := model.SymIx(o.A[f]); int(s) < len(b.Syms.Kind) {
			return closures[b.Syms.Ord[s]], pkg, true
		}
	}
	return k, pkg, true
}

// deferredStatic is the call key of deferred call op i's callee when it is a named function or method.
func deferredStatic(b *model.Body, i int) (model.KeyHash, bool) {
	o := &b.Ops
	if o.Kind[i] != model.OpCall || model.CallMode(o.Sub[i]) != model.CallDefer {
		return model.KeyHash{}, false
	}
	k, _, ok := funcRefKey(b, uint32(o.A[i]))
	return k, ok
}

// namedPkg is the package key of call op i's named callee.
func namedPkg(b *model.Body, i int) model.KeyHash {
	_, pkg, _ := funcRefKey(b, uint32(b.Ops.A[i]))
	return pkg
}

// funcRefKey is the call key and package key of the named function op f refers to (an OpFuncRef).
func funcRefKey(b *model.Body, f uint32) (k, pkg model.KeyHash, ok bool) {
	o := &b.Ops
	if f >= uint32(len(o.Kind)) || o.Kind[f] != model.OpFuncRef {
		return k, pkg, false
	}
	sym := model.SymIx(o.A[f])
	if int(sym) >= len(b.Syms.Kind) {
		return k, pkg, false
	}
	at := func(s model.StrIx) string {
		if s == model.NoStr {
			return ""
		}
		return b.Strings.At(s)
	}
	p := at(b.Syms.Pkg[sym])
	return CallKey(p, at(b.Syms.Recv[sym]), at(b.Syms.Name[sym]), b.Syms.Ord[sym]), PkgKey(p), true
}

// recoverView is what a never-returns member knows of the callees its callables defer: per known callable whether
// it calls recover itself (its own callables, its group's, the units it names: their Recover rows), and the
// packages of the units it names (a callable of one that is not among their Recover rows does not).
type recoverView struct {
	calls  map[model.KeyHash]bool
	always map[model.KeyHash]bool // among calls: stops every panic when deferred (recoversAlways)
	pkgs   map[model.KeyHash]bool
}

// known is whether the deferred callee k of package pkg calls recover, and whether that is known (a zero key, a
// function value, is not).
func (v recoverView) known(k, pkg model.KeyHash) (calls, ok bool) {
	if k == (model.KeyHash{}) {
		return false, false
	}
	if r, ok := v.calls[k]; ok {
		return r, true
	}
	if pkg != (model.KeyHash{}) && v.pkgs[pkg] {
		return false, true
	}
	return false, false
}

// mayRecover is whether deferred callee k of package pkg may stop a panic.
func (v recoverView) mayRecover(k, pkg model.KeyHash) bool {
	calls, ok := v.known(k, pkg)
	return calls || !ok
}
