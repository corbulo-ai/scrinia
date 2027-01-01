package typescript

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// runtimeWorld is the run-time reading of library code for one run's summaries: a second plan over the run's
// manifests and resolvers whose files are the library files the summaries read — whole (no statement narrowed,
// bodies in) and resolved in the run-time view alone. A module is parsed and bound when a summary first reaches it,
// and one callable of it is translated when a summary reads that callable. Nothing of it is a unit of the run or is
// published: no library body enters the graph.
type runtimeWorld struct {
	ctx   context.Context
	p     *plan // the run's plan: its declaration files, its resolutions
	rp    *plan // the run-time plan: its own files, headers and run-time resolutions
	z     *summarizer
	scs   map[int]*surfaces                 // per configuration: the run-time modules read so far and their surfaces
	fail  map[string]model.Reason           // the modules that cannot be read, with why
	code  map[codeKey]*lang.SummaryCode     // the callables translated, per configuration
	slots map[codeKey]map[int]model.LocalIx // each translated callable's slots, by binding
	pairs map[string][]string               // a declaration file an import's type view reached → the run-time files of the same imports
	lib   map[string]bool                   // the packages (by root) some import reaches run-time code of
	reads *fileReads                        // the files parsed and bound, for every configuration
	// exports are the names the entries export a declaration under (declaredAs)
	exports map[[2]string][]exportAt
}

// codeKey names one translated callable: its configuration, module and declaration.
type codeKey struct {
	ci   int
	path string
	decl int
}

// newRuntimeWorld starts the run-time reading over plan p; each summary gives it its context.
func newRuntimeWorld(p *plan, z *summarizer) *runtimeWorld {
	rp := &plan{lang: p.lang, byPath: map[string]int{}, m: p.m, configs: p.configs, resolvers: p.resolvers, unitOf: map[[2]int]int{},
		owner: map[int]int{}, ambient: p.ambient, std: p.std, src: p.src, census: math.MaxInt, needs: newLibNeeds(false),
		libPkg: map[int]*libPackage{}, libWipes: map[int][]span{}, libHash: map[int][32]byte{}}
	for range p.configs {
		rp.members, rp.res = append(rp.members, map[int]how{}), append(rp.res, map[int][]outcome{})
	}
	w := &runtimeWorld{p: p, rp: rp, z: z, scs: map[int]*surfaces{}, fail: map[string]model.Reason{}, code: map[codeKey]*lang.SummaryCode{},
		slots: map[codeKey]map[int]model.LocalIx{},
		pairs: map[string][]string{}, lib: map[string]bool{}, reads: &fileReads{by: map[string]*fileRead{}}}
	set := map[string]map[string]bool{}
	for ci := range p.configs {
		for f, outs := range p.res[ci] {
			for k, o := range outs {
				if o.kind == outExact && len(o.alts) == 1 && p.isLibrary(f) && isDeclarationFile(p.files[f].Path) && isDeclarationFile(o.alts[0].path) {
					// an import of a library declaration file is resolved in the type view alone: the run-time file of
					// the same import is resolved here, for the declarations that entry re-exports
					if rt := p.resolvers[ci].resolveRuntime(p.files[f].Path, p.headers[f].Facts[k]); rt.kind == outExact && len(rt.alts) == 1 {
						o = outcome{kind: outClosed, alts: []alt{o.alts[0], rt.alts[0]}}
					}
				}
				if o.kind != outClosed || len(o.alts) != 2 || p.m.lib.files[o.alts[1].path] == nil || isDeclarationFile(o.alts[1].path) {
					continue
				}
				t, r := o.alts[0].path, o.alts[1].path
				if set[t] == nil {
					set[t] = map[string]bool{}
				}
				set[t][r] = true
			}
		}
	}
	for t, rs := range set {
		w.pairs[t] = sortedKeys(rs)
	}
	w.exports = w.declaredAs()
	return w
}

// configOf is the configuration labelled label (the default configuration when none is).
func (w *runtimeWorld) configOf(label string) int {
	for ci, c := range w.p.configs {
		if c.label == label {
			return ci
		}
	}
	return len(w.p.configs) - 1
}

// surfacesOf are configuration ci's run-time surfaces: its members are read on first use.
func (w *runtimeWorld) surfacesOf(ci int) *surfaces {
	if sc := w.scs[ci]; sc != nil {
		return sc
	}
	sc := &surfaces{p: w.rp, u: &unit{config: ci, name: "run time [" + w.p.configs[ci].label + "]"}, mods: map[string]*mod{},
		deps: map[string]*surface{}, failed: map[string]model.Reason{}, out: map[string]*surface{}}
	sc.load = func(path string) *mod {
		m, _ := w.load(ci, path)
		return m
	}
	w.scs[ci] = sc
	return sc
}

// load is run-time module path under configuration ci, read on first use: its whole content parsed and bound, its
// dependencies resolved in the run-time view. reason is why it cannot be read: no library file of the run
// (MissingDependency), a declaration file (DeclarationWithoutBody: it holds no code), or a file that does not parse.
func (w *runtimeWorld) load(ci int, path string) (*mod, model.Reason) {
	sc := w.surfacesOf(ci)
	if m, ok := sc.mods[path]; ok {
		return m, model.ReasonInvalid
	}
	if r, ok := w.fail[path]; ok {
		return nil, r
	}
	refuse := func(r model.Reason) (*mod, model.Reason) {
		w.fail[path] = r
		return nil, r
	}
	lib := w.p.m.lib
	if lib.files[path] == nil {
		return refuse(model.ReasonMissingDependency)
	}
	d, _, _ := dialectOf(path)
	if d == DialectDeclaration {
		return refuse(model.ReasonDeclarationWithoutBody)
	}
	r, err := w.reads.read(w.ctx, w.rp.lang, path, lib.opener(path))
	var pe *capacity.PanicError
	switch {
	case err != nil:
		return nil, model.ReasonParseRecovery // cancelled: the summary ends with the run
	case errors.As(r.err, &pe):
		panic(pe.Value) // as if it were read here: the callable alone is open, and each other that needs the file
	case r.gone:
		return refuse(model.ReasonMissingDependency)
	case r.err != nil:
		return refuse(model.ReasonParseRecovery)
	}
	rp := w.rp
	f, ok := rp.byPath[path]
	if !ok {
		f = len(rp.files)
		rp.files, rp.headers, rp.failed = append(rp.files, lib.file(path, r.data)), append(rp.headers, r.h), append(rp.failed, "")
		rp.byPath[path] = f
	}
	h := rp.headers[f]
	if _, done := rp.res[ci][f]; !done {
		outs := make([]outcome, len(h.Facts))
		for k, fc := range h.Facts {
			outs[k] = rp.resolvers[ci].resolveRuntime(path, fc)
		}
		rp.res[ci][f], rp.members[ci][f], rp.owner[f] = outs, howImport, ci
	}
	m := boundModule(path, f, h, rp.m.formatOf(path), r.s, r.b, rp.res[ci][f], false)
	sc.mods[path] = m
	return m, model.ReasonInvalid
}

// find is the callable of module m with code of its own declared as recv.name (-1: none).
func find(m *mod, recv, name string) int {
	for i := range m.decls {
		d := &m.decls[i]
		if d.kind == model.DeclCallable && d.body != noNode && d.name == name && d.recv == recv && d.sub != uint8(model.CallablePackageInit) {
			return i
		}
	}
	return -1
}

// constructed is the code new runs for recv.constructor when no class recv declares a constructor: the function
// declared as recv itself — a function called with new is what runs (-1: none, or name is no constructor).
func constructed(m *mod, recv, name string) int {
	if name != "constructor" || recv == "" || strings.Contains(recv, ".") {
		return -1
	}
	return find(m, "", recv)
}

// translate is callable i of module m as the summariser reads it: its body and the bodies of the closures it makes,
// translated in memory by the body translator. A body past the op fuse is not read (Budget).
func (w *runtimeWorld) translate(ci int, m *mod, i int) (*lang.SummaryCode, model.Reason, error) {
	key := codeKey{ci, m.path, i}
	if c, ok := w.code[key]; ok {
		return c, model.ReasonInvalid, nil
	}
	sc := w.surfacesOf(ci)
	g := &group{p: w.rp, u: sc.u, m: m, sc: sc, ru: &memUnit{id: run.UnitID{Step: model.StageTranslate, Kind: run.UnitFunction, Name: m.path}, outs: map[run.UnitID][]byte{}},
		st: newBodyStats(), env: w.rp.envFor(ci, map[string]*tindex{}), ctx: map[int][]*ptype{}, slots: map[int]map[int]model.LocalIx{}}
	d := &m.decls[i]
	code := &lang.SummaryCode{Name: lang.CalleeName{Pkg: m.path, Recv: d.recv, Name: d.name}, Closures: map[lang.SummaryClosure]*model.Body{}}
	for _, j := range m.index().order {
		if j != i && !m.closureOf(j, i) {
			continue
		}
		body, err := g.translate(j)
		if err != nil {
			if w.ctx.Err() != nil {
				return nil, model.ReasonInvalid, w.ctx.Err()
			}
			var fe *run.UnitError
			if errors.As(err, &fe) && fe.Reason == model.ReasonBudget {
				return nil, model.ReasonBudget, nil
			}
			return nil, model.ReasonInvalid, err
		}
		if j == i {
			code.Body = body
			continue
		}
		ref := symOf(m.path, &m.decls[j]) // the symbol the op making the closure names (fn.closure)
		code.Closures[lang.SummaryClosure{Pkg: ref.Pkg, Recv: ref.Recv, Name: ref.Name, Ord: ref.Ord}] = body
	}
	if code.Body == nil {
		return nil, model.ReasonDeclarationWithoutBody, nil
	}
	signature(code)
	w.slots[key] = g.slots[i]
	if err := w.bind(ci, m, i, code); err != nil {
		return nil, model.ReasonInvalid, err
	}
	w.code[key] = code
	return code, model.ReasonInvalid, nil
}

// bind states code's captures bound once (summary_bound.go): each is the slot of the variable in the code of the
// callable declaring it.
func (w *runtimeWorld) bind(ci int, m *mod, i int, code *lang.SummaryCode) error {
	for p, k := range m.captures(i) {
		if k.kind != keyBinding || !m.boundOnce(k.id, i) {
			continue
		}
		owner := m.ownerOf(k.id)
		oc, reason, err := w.translate(ci, m, owner)
		if err != nil {
			return err
		}
		if reason != model.ReasonInvalid {
			continue // the declaring code is not read: the value is not established
		}
		l, ok := w.slots[codeKey{ci, m.path, owner}][k.id]
		if !ok {
			continue
		}
		if code.Bound == nil {
			code.Bound = map[uint32]lang.SummaryCapture{}
		}
		code.Bound[uint32(p)] = lang.SummaryCapture{Owner: oc, Local: l}
	}
	return nil
}

// closureOf reports whether callable j is a closure made inside callable i, at any depth: a closure whose source lies
// inside i's own (a function expression in a statement, an argument, or a member of an object literal the callable
// builds). A callable the class does not write (a synthesised constructor) makes none.
func (m *mod) closureOf(j, i int) bool {
	d, in := &m.decls[j], &m.decls[i]
	if d.kind != model.DeclCallable || d.sub != uint8(model.CallableClosure) || d.node == noNode || in.node == noNode || in.synth {
		return false
	}
	s := m.s
	return s.start[d.node] >= s.start[in.node] && s.end[d.node] <= s.end[in.node]
}

// runtimeSource gives the neutral summariser the code of library callables under one configuration
// (lang.SummarySource).
type runtimeSource struct {
	w  *runtimeWorld
	ci int
}

// SummaryCode is callee's code: a callable declared in a run-time library module is translated; a callee of a package that
// is in no library of the run (an identity of the stub artifact or of a package not held) is a missing dependency;
// a callee no module declares under its name (a member installed at run time) is an open dispatch; a callee of the
// language's standard library that no rule states is StdUnruled.
func (s *runtimeSource) SummaryCode(callee lang.CalleeName) (*lang.SummaryCode, model.Reason, error) {
	w := s.w
	switch {
	case callee.Pkg == "":
		return nil, model.ReasonOpenDispatch, nil
	case strings.HasPrefix(callee.Pkg, "npm:"):
		return nil, model.ReasonMissingDependency, nil
	case w.p.m.lib.files[callee.Pkg] == nil:
		if _, ok := w.p.byPath[callee.Pkg]; ok {
			return nil, model.ReasonOpenDispatch, nil // the repository's own code: never read as library code
		}
		return nil, model.ReasonStdUnruled, nil
	}
	m, reason := w.load(s.ci, callee.Pkg)
	if reason != model.ReasonInvalid {
		return nil, reason, nil
	}
	i := find(m, callee.Recv, callee.Name)
	if i < 0 {
		i = constructed(m, callee.Recv, callee.Name)
	}
	if i < 0 {
		return nil, model.ReasonOpenDispatch, nil
	}
	return w.translate(s.ci, m, i)
}

// Version is the version of the library package holding module pkg ("" for a module of no library).
func (s *runtimeSource) Version(pkg string) string {
	if lp := s.w.p.m.lib.packageOf(pkg); lp != nil {
		return lp.lib.Version
	}
	return ""
}

// entries are the declaration files that are entries of imports with run-time files, in order.
func (w *runtimeWorld) entries() []string {
	out := make([]string, 0, len(w.pairs))
	for t := range w.pairs {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// signature reads a callable's parameters and results off its body: a parameter op per parameter the code binds (the
// last one variadic when it takes the remaining arguments), a result when a return hands a value back.
func signature(code *lang.SummaryCode) {
	b := code.Body
	for i := range b.Ops.Kind {
		p, ok := b.AsParam(model.OpIx(i))
		if !ok || p.Sub() == model.ParamReceiver {
			continue
		}
		code.Params = max(code.Params, int(p.Position())+1)
		if p.Sub() == model.ParamVariadic || p.Sub() == model.ParamRest {
			code.Variadic = true
		}
	}
	for blk, exit := range b.Blocks.Exit {
		if exit == model.ExitReturn {
			code.Results = max(code.Results, int(b.Blocks.Args[blk].N))
		}
	}
}
