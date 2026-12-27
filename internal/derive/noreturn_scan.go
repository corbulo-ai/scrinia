package derive

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// scanPart records the call key, block structure and direct calls of every callable of a body part.
func scanPart(part *store.Blob, unit store.Unit, k int) ([]byte, error) {
	path, _, _, _ := unit.Identity()
	r := &store.NoReturnScan{}
	bodies := map[[2]uint32]int{}
	files := map[uint32]*model.FileFragment{}
	for i, e := range part.Entries() {
		switch e.Kind {
		case store.SecBody:
			bodies[[2]uint32{e.File, e.Key}] = i
		case store.SecFile:
			var f model.FileFragment
			if err := part.View(i, store.SecFile, &f); err != nil {
				return nil, err
			}
			files[e.File] = &f
		}
	}
	closures := closureKeys(files)
	c := &unit.Rec.Callables
	for j := range c.Name {
		if int(c.Part[j]) != k {
			continue
		}
		i, ok := bodies[[2]uint32{c.File[j], c.Row[j]}]
		f := files[c.File[j]]
		if !ok || f == nil || int(c.Row[j]) >= len(f.Callables.Decl) {
			return nil, fmt.Errorf("%w: callable %s has no body or declaration in its part", store.ErrCorrupt, unit.Rec.Strings.At(c.Name[j]))
		}
		var b model.Body
		if err := part.View(i, store.SecBody, &b); err != nil {
			return nil, err
		}
		d := f.Callables.Decl[c.Row[j]]
		str := func(s model.StrIx) string {
			if s == model.NoStr {
				return ""
			}
			return f.Strings.At(s)
		}
		fs := &r.Fns
		key := CallKey(path, str(f.Decls.Recv[d]), str(f.Decls.Name[d]), f.Decls.Ord[d])
		switch {
		case model.CallableKind(f.Decls.Sub[d]) == model.CallableClosure:
			// No static call names a closure: its key is its declaration's, so the n-th closures of two functions
			// stay two callables.
			key = f.Decls.Key[d]
		case overridable(f, d):
			// A call naming an overridable method dispatches: its targets are the method and every override of it,
			// in this unit or in any unit inheriting from its class, which this unit cannot see. That the method's
			// own body never returns says nothing of an override's, so no call is cut by it: its key is one no
			// call names (its own never-returns status stays in the export, by declaration).
			key = overriddenKey(key)
		}
		fs.Key, fs.Decl = append(fs.Key, key), append(fs.Decl, f.Decls.Key[d])
		cond, err := declConjuncts(f, d)
		if err != nil {
			return nil, err
		}
		fs.Cond, r.Conj = conjSpans(fs.Cond, r.Conj, cond)
		if callsRecover(&b) {
			r.Recover = append(r.Recover, uint32(len(fs.Key)-1))
			if recoversAlways(&b) {
				r.RecoverAlways = append(r.RecoverAlways, uint32(len(fs.Key)-1))
			}
		}
		if model.LazyCall(f.Decls.Flags[d]) {
			r.Lazy = append(r.Lazy, uint32(len(fs.Key)-1))
		}
		root := rootDecl(f, d)
		fs.Blocks = append(fs.Blocks, model.Span{Off: uint32(len(r.Blocks.Exit)), N: uint32(len(b.Blocks.Exit))})
		for v, sp := range b.Blocks.Ops {
			ss := b.Blocks.Succs[v]
			bl := &r.Blocks
			bl.Exit = append(bl.Exit, b.Blocks.Exit[v])
			catch := model.NoIndex
			if x := catcher(&b, v); x >= 0 {
				catch = uint32(x)
			}
			bl.Catch = append(bl.Catch, catch)
			bl.Succ = append(bl.Succ, model.Span{Off: uint32(len(r.Succ)), N: ss.N})
			for _, t := range b.Succs.To[ss.Off : ss.Off+ss.N] {
				r.Succ = append(r.Succ, uint32(t))
			}
			first := uint32(len(r.Calls))
			for op := sp.Off; op < sp.Off+sp.N; op++ {
				if ce, pkg, ok := staticCallee(&b, int(op)); ok {
					r.Calls, r.Pkgs = append(r.Calls, ce), append(r.Pkgs, pkg)
				}
			}
			bl.Calls = append(bl.Calls, model.Span{Off: first, N: uint32(len(r.Calls)) - first})
			first = uint32(len(r.Defers))
			for op := sp.Off; op < sp.Off+sp.N; op++ {
				if k, pkg, ok := deferredCallee(&b, int(op), closures[c.File[j]][root]); ok {
					r.Defers, r.DeferPkgs = append(r.Defers, k), append(r.DeferPkgs, pkg)
				}
			}
			bl.Defers = append(bl.Defers, model.Span{Off: first, N: uint32(len(r.Defers)) - first})
		}
	}
	out := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	if err := out.Add(store.SecNoReturnScan, 0, 0, r); err != nil {
		return nil, err
	}
	return out.Bytes()
}

// overridable is whether callable declaration d of f may be replaced by a subtype's member, so that a call naming
// it dispatches (link's DispatchVirtual or nominal node): a member the language marks overridable (DeclVirtual), or
// an interface member with a body (a default an implementation may replace).
func overridable(f *model.FileFragment, d model.DeclIx) bool {
	return f.Decls.Flags[d]&model.DeclVirtual != 0 || model.CallableKind(f.Decls.Sub[d]) == model.CallableInterfaceMethod
}

// overriddenKey is the solve identity of an overridable callable of call key k: a key no call names.
func overriddenKey(k model.KeyHash) model.KeyHash {
	h := sha256.Sum256(append([]byte("overridable callable "), k[:]...))
	var out model.KeyHash
	copy(out[:], h[:])
	return out
}

// scanFn is one scanned callable as the solver reads it.
type scanFn struct {
	id     model.KeyHash
	decl   model.KeyHash   // its declaration key
	conj   []model.KeyHash // its presence condition, as conjuncts
	exit   []model.ExitKind
	succ   [][]uint32
	catch  []int // per block: its catcher, -1 when a raise in it leaves the callable
	calls  [][]model.KeyHash
	pkgs   [][]model.KeyHash  // per call: the callee's package key
	defers [][]model.KeyHash  // per block: the callees of its deferred calls (deferredCallee)
	dpkgs  [][]model.KeyHash  // per deferred call: a named callee's package key
	rec    bool               // its body calls recover itself
	always bool               // and stops every panic when deferred (recoversAlways)
	lazy   bool               // its call runs nothing of its body (model.LazyCall): never a never-returning callee
	kind   model.NoReturnKind // solved
	set    NoReturn           // what Cut reads
	conds  Conds              // what Cut reads: the never-returning callees' conditions
	view   *recoverView       // what Recovers reads
	cost   int                // the work of one examination (examineCost)
	solved bool
}

func (f *scanFn) Blocks() int                  { return len(f.exit) }
func (f *scanFn) Exit(v int) model.ExitKind    { return f.exit[v] }
func (f *scanFn) Succs(v int) []uint32         { return f.succ[v] }
func (f *scanFn) Catch(v int) int              { return f.catch[v] }
func (f *scanFn) Cut(v int) model.NoReturnKind { return firstCut(f.set, f.conds, f.conj, f.calls[v]) }

// Recovers reports whether block v defers a call that may stop a panic.
func (f *scanFn) Recovers(v int) bool {
	for j, k := range f.defers[v] {
		if f.view.mayRecover(k, f.dpkgs[v][j]) {
			return true
		}
	}
	return false
}

// firstCut is the kind of a block's first call that never returns under every configuration that compiles a caller
// under conjuncts caller (a hook cuts nothing and is skipped, and so is a callee whose condition the caller's does
// not imply).
func firstCut(set NoReturn, conds Conds, caller, calls []model.KeyHash) model.NoReturnKind {
	for _, c := range calls {
		if k := set[c]; k != model.LeaveInvalid && k != model.LeaveHook && implies(caller, conds[c]) {
			return k
		}
	}
	return model.LeaveInvalid
}

// readScan views a scan sub-unit's output.
func readScan(out []byte) ([]*scanFn, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecNoReturnScan)
	if !ok {
		return nil, fmt.Errorf("%w: a never-returns scan without its table", store.ErrCorrupt)
	}
	var r store.NoReturnScan
	if err := b.View(i, store.SecNoReturnScan, &r); err != nil {
		return nil, err
	}
	var fns []*scanFn
	rec, always, lazy := map[uint32]bool{}, map[uint32]bool{}, map[uint32]bool{}
	for _, j := range r.Recover {
		rec[j] = true
	}
	for _, j := range r.RecoverAlways {
		always[j] = true
	}
	for _, j := range r.Lazy {
		lazy[j] = true
	}
	for j, sp := range r.Fns.Blocks {
		f := &scanFn{id: r.Fns.Key[j], decl: r.Fns.Decl[j], conj: conjAt(r.Fns.Cond[j], r.Conj), rec: rec[uint32(j)], always: always[uint32(j)],
			lazy: lazy[uint32(j)]}
		for v := sp.Off; v < sp.Off+sp.N; v++ {
			ds := r.Blocks.Defers[v]
			f.defers = append(f.defers, append([]model.KeyHash(nil), r.Defers[ds.Off:ds.Off+ds.N]...))
			f.dpkgs = append(f.dpkgs, append([]model.KeyHash(nil), r.DeferPkgs[ds.Off:ds.Off+ds.N]...))
			f.exit = append(f.exit, r.Blocks.Exit[v])
			c := -1
			if x := r.Blocks.Catch[v]; x != model.NoIndex {
				c = int(x)
			}
			f.catch = append(f.catch, c)
			ss := r.Blocks.Succ[v]
			f.succ = append(f.succ, append([]uint32(nil), r.Succ[ss.Off:ss.Off+ss.N]...))
			cs := r.Blocks.Calls[v]
			f.calls = append(f.calls, append([]model.KeyHash(nil), r.Calls[cs.Off:cs.Off+cs.N]...))
			f.pkgs = append(f.pkgs, append([]model.KeyHash(nil), r.Pkgs[cs.Off:cs.Off+cs.N]...))
		}
		fns = append(fns, f)
	}
	return fns, nil
}

// scanParts settles the scan sub-unit of each body part of u and reads their callables, per part.
func scanParts(ctx context.Context, ru run.Unit, u store.Unit, rd store.Reader, v [32]byte) ([][]*scanFn, error) {
	parts := make([][]*scanFn, len(u.Rec.Parts.Addr))
	for k, a := range u.Rec.Parts.Addr {
		k, a := k, a
		name := fmt.Sprintf("%s#%d", u.Name, k)
		key := run.KeyOf([]byte("noreturn scan"), v[:], a[:])
		res, err := ru.Sub(run.UnitID{Step: model.StageDerive, Kind: run.UnitPart, Name: "noreturn scan " + name}, key,
			func() ([]byte, error) {
				part, release, err := rd.Read(ctx, ru, name, u.Rec.Parts.Key[k], a)
				if err != nil {
					return nil, err
				}
				out, err := scanPart(part, u, k)
				if rerr := release(); err == nil {
					err = rerr
				}
				return out, err
			})
		if err != nil {
			return nil, err
		}
		if res.State == run.StateFailed {
			return nil, res.Err
		}
		fs, err := readScan(res.Output)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		parts[k] = fs
	}
	return parts, nil
}
