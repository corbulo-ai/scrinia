package golang

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// closureOrdinals numbers the closures of one top-level callable, which are named after it with these ordinals,
// from 1: the function literals under nodes in source order (preorder), then the go and defer statements whose
// builtin the compiler wraps in a closure (synthesizedBuiltin), in source order, so a literal's number does not
// depend on them. A function's are its view walk's (bodyShape); this walks a file's init scope.
func (t *unitTrans) closureOrdinals(nodes ...ast.Node) map[ast.Node]uint32 {
	return t.shapeOf(nil, nil, nodes...).ords
}

// byOrdinal lists a callable's closure nodes in ordinal order.
func byOrdinal(ords map[ast.Node]uint32) []ast.Node {
	out := make([]ast.Node, len(ords))
	for n, k := range ords {
		out[k-1] = n
	}
	return out
}

// closureFacts are what translating a top-level callable and its closures reads of their bodies beyond the
// statement being translated, found in one walk of the top-level callable's nodes (closureFactsOf): per function
// literal its captures (free) and the variables it may write (written), which callables have a defer statement of
// their own, and where a loop variable may outlive an iteration (escapes). A literal's captures and writes include
// those of the literals nested in it: each nested literal's are merged into its parent's at its end, so a node is
// visited once however deep the literals nest.
type closureFacts struct {
	ords map[ast.Node]uint32 // closure ordinals within the top-level callable (bodyShape, closureOrdinals)
	// free are the local variables a function literal (with the literals nested in it) uses but does not declare, in
	// order of first appearance
	free map[*ast.FuncLit][]types.Object
	// written are the variables a function literal (with the literals nested in it) may write: assigned, stepped,
	// their address taken, a field or array element of theirs stored, or a pointer method called on them
	written map[*ast.FuncLit]map[types.Object]bool
	// defers are the function literals with a defer statement of their own (not one of a literal nested in them);
	// topDefers is whether the top-level callable has one
	defers    map[*ast.FuncLit]bool
	topDefers bool
	// per variable a loop declares (its three-clause init's :=, its range clause's :=), where it may outlive an
	// iteration: the start of each function literal whose body uses it (inLit), and each place its address is taken,
	// written (&x, &x.f, &x[i] of an array) or implicit (a pointer-receiver method value or call on x or on a value held
	// inside it, slicing an array held in x) (addr)
	inLit map[types.Object][]token.Pos
	addr  map[types.Object][]token.Pos
}

// litFrame is the walk inside one function literal's body.
type litFrame struct {
	lit  *ast.FuncLit
	seen map[types.Object]bool // free's members
}

// closureFactsOf walks the nodes of a top-level callable whose closures have ordinals ords once for its closureFacts.
func (t *unitTrans) closureFactsOf(ords map[ast.Node]uint32, nodes ...ast.Node) *closureFacts {
	cf := &closureFacts{ords: ords, free: map[*ast.FuncLit][]types.Object{}, written: map[*ast.FuncLit]map[types.Object]bool{},
		defers: map[*ast.FuncLit]bool{}, inLit: map[types.Object][]token.Pos{}, addr: map[types.Object][]token.Pos{}}
	loopVars := map[types.Object]bool{}
	loopVar := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok {
			if o := t.info.Defs[id]; o != nil {
				loopVars[o] = true
			}
		}
	}
	var frames []litFrame // the literals whose bodies enclose the node, innermost last
	var stack []ast.Node  // the nodes enclosing the node, the node last
	in := func(v types.Object, lit *ast.FuncLit) bool { return v.Pos() >= lit.Pos() && v.Pos() < t.end(lit) }
	// end merges the innermost literal's captures and writes into its parent's.
	end := func() {
		fr := frames[len(frames)-1]
		frames = frames[:len(frames)-1]
		if len(frames) == 0 {
			return
		}
		p := frames[len(frames)-1]
		for _, v := range cf.free[fr.lit] {
			if !in(v, p.lit) && !p.seen[v] {
				p.seen[v] = true
				cf.free[p.lit] = append(cf.free[p.lit], v)
			}
		}
		if w := cf.written[fr.lit]; len(w) > 0 {
			pw := cf.written[p.lit]
			if pw == nil {
				pw = map[types.Object]bool{}
				cf.written[p.lit] = pw
			}
			for o := range w {
				pw[o] = true
			}
		}
	}
	var root func(e ast.Expr)
	root = func(e ast.Expr) {
		switch x := unparen(e).(type) {
		case *ast.Ident:
			if o := t.info.Uses[x]; o != nil {
				lit := frames[len(frames)-1].lit
				w := cf.written[lit]
				if w == nil {
					w = map[types.Object]bool{}
					cf.written[lit] = w
				}
				w[o] = true
			}
		case *ast.SelectorExpr:
			if !isPointer(t.info.TypeOf(x.X)) {
				root(x.X)
			}
		case *ast.IndexExpr:
			if isArray(t.info.TypeOf(x.X)) {
				root(x.X)
			}
		}
	}
	addrTaken := func(n ast.Node, e ast.Expr) {
		if o := t.addrRoot(e); o != nil && loopVars[o] {
			cf.addr[o] = append(cf.addr[o], n.Pos())
		}
	}
	for _, n := range nodes {
		ast.Inspect(n, func(m ast.Node) bool {
			if m == nil {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if len(frames) > 0 && top == frames[len(frames)-1].lit.Body {
					end()
				}
				return true
			}
			probeVisit(m)
			if b, ok := m.(*ast.BlockStmt); ok && len(stack) > 0 {
				if lit, ok := stack[len(stack)-1].(*ast.FuncLit); ok && lit.Body == b {
					frames = append(frames, litFrame{lit: lit, seen: map[types.Object]bool{}})
				}
			}
			stack = append(stack, m)
			inside := len(frames) > 0
			switch x := m.(type) {
			case *ast.Ident:
				if !inside {
					break
				}
				fr := frames[len(frames)-1]
				if o := t.info.Uses[x]; o != nil && loopVars[o] {
					cf.inLit[o] = append(cf.inLit[o], fr.lit.Pos())
				}
				v, ok := t.info.Uses[x].(*types.Var)
				if !ok || v.IsField() || v.Pkg() == nil || v.Parent() == v.Pkg().Scope() || fr.seen[v] || in(v, fr.lit) {
					break
				}
				fr.seen[v] = true
				cf.free[fr.lit] = append(cf.free[fr.lit], v)
			case *ast.DeferStmt:
				if inside {
					cf.defers[frames[len(frames)-1].lit] = true
				} else {
					cf.topDefers = true
				}
			case *ast.ForStmt:
				if a, ok := x.Init.(*ast.AssignStmt); ok && a.Tok == token.DEFINE {
					for _, l := range a.Lhs {
						loopVar(l)
					}
				}
			case *ast.RangeStmt:
				if x.Key != nil {
					loopVar(x.Key)
				}
				if x.Value != nil {
					loopVar(x.Value)
				}
				if inside && x.Tok == token.ASSIGN {
					if x.Key != nil {
						root(x.Key)
					}
					if x.Value != nil {
						root(x.Value)
					}
				}
			case *ast.AssignStmt:
				if inside {
					for _, l := range x.Lhs {
						root(l)
					}
				}
			case *ast.IncDecStmt:
				if inside {
					root(x.X)
				}
			case *ast.UnaryExpr:
				if x.Op == token.AND {
					if inside {
						root(x.X)
					}
					addrTaken(x, x.X)
				}
			case *ast.SelectorExpr:
				if inside {
					if sel, ok := t.info.Selections[x]; ok && sel.Kind() == types.MethodVal {
						if r := sel.Obj().(*types.Func).Signature().Recv(); r != nil && isPointer(r.Type()) && !isPointer(t.info.TypeOf(x.X)) {
							root(x.X)
						}
					}
				}
				if len(loopVars) > 0 && t.pointerMethodOnValue(x) {
					addrTaken(x, x.X)
				}
			case *ast.SliceExpr:
				if len(loopVars) > 0 && isArray(t.info.TypeOf(x.X)) {
					addrTaken(x, x.X)
				}
			}
			return true
		})
	}
	return cf
}

// escapes reports whether loop variable obj may outlive one iteration of a loop whose body is body: a closure in
// body uses it, or body takes its address.
func (cf *closureFacts) escapes(body ast.Node, obj types.Object) bool {
	within := func(ps []token.Pos) bool {
		for _, p := range ps {
			if p >= body.Pos() && p < body.End() {
				return true
			}
		}
		return false
	}
	return within(cf.inLit[obj]) || within(cf.addr[obj])
}

// closure translates a function literal: a closure value capturing, by reference, the enclosing variables it
// uses; its body is translated as a callable of its own after this one.
func (f *fn) closure(lit *ast.FuncLit) model.ValIx {
	ord := f.facts.ords[lit]
	caps := f.facts.free[lit]
	w := f.facts.written[lit]
	var locals []model.LocalIx
	for _, obj := range caps {
		l, ok := f.local(obj)
		if !ok {
			f.fail("%s: captured %s has no slot", f.t.fset.Position(lit.Pos()), obj.Name())
			return model.NoOp
		}
		flags := model.LocalCaptured
		if w[obj] {
			flags |= model.LocalCapturedWritten
		}
		f.b.Mark(l, flags)
		locals = append(locals, l)
	}
	f.jobs = append(f.jobs, closureJob{lit: lit, ord: ord, captures: caps})
	return f.b.Ops().Closure(f.refHead(lit, f.t.info.TypeOf(lit)), f.b.Sym(f.t.closureSym(f.top, ord)), locals...)
}

func (t *unitTrans) closureSym(top string, ord uint32) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymFunction, Pkg: t.u.pkgID, Recv: top, Ord: ord}
}

// closureName is a closure's callable name in fixtures and -explain: top.funcN.
func closureName(top string, ord uint32) string { return top + ".func" + itoa(ord) }

func itoa(n uint32) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// closures translates the closures a callable met, and theirs, in ordinal order.
func (t *unitTrans) closures(parent *fn, st *stats) ([]lang.NamedBody, error) {
	var out []lang.NamedBody
	queue := parent.jobs
	for len(queue) > 0 {
		job := queue[0]
		queue = queue[1:]
		if job.lit == nil {
			cf := t.newFn(t.offset(job.stmt.Pos()), parent.file, parent.top, parent.facts, st)
			cf.b.Start(cf.b.Block())
			cf.synthesizedBody(job)
			body, err := cf.finish(job.stmt)
			if err != nil {
				return nil, err
			}
			out = append(out, lang.NamedBody{Name: closureName(parent.top, job.ord), Body: body})
			continue
		}
		cf := t.newFn(t.offset(job.lit.Pos()), parent.file, parent.top, parent.facts, st)
		cf.b.Start(cf.b.Block())
		for i, obj := range job.captures {
			l := cf.b.Local(obj, obj.Name(), cf.typ(obj.Type()), model.LocalCapture, cf.site(job.lit))
			cf.ltypes[l] = cf.typ(obj.Type())
			cf.captures[obj] = l
			cf.b.Ops().CaptureIn(cf.useHead(job.lit, l, obj.Type()), model.CaptureByReference, l, uint32(i))
		}
		sig, _ := t.info.TypeOf(job.lit).(*types.Signature)
		if sig == nil {
			sig = types.NewSignatureType(nil, nil, nil, nil, nil, false)
		}
		cf.defers = parent.facts.defers[job.lit]
		cf.entry(nil, job.lit.Type, sig)
		cf.stmts(job.lit.Body.List)
		body, err := cf.finish(job.lit.Body)
		if err != nil {
			return nil, err
		}
		out = append(out, lang.NamedBody{Name: closureName(parent.top, job.ord), Body: body})
		queue = append(queue, cf.jobs...)
	}
	sort.Slice(out, func(i, j int) bool {
		return len(out[i].Name) < len(out[j].Name) || len(out[i].Name) == len(out[j].Name) && out[i].Name < out[j].Name
	})
	return out, nil
}

// everyClosure reports a closure ordinal of top-level callable top with no translated body: the bodies are stored in
// rows by position after the callable's (lang.AddBodies), and the declarations name every ordinal, so a missing one
// gives the next closure's body the missing one's row.
func everyClosure(top string, ords map[ast.Node]uint32, cls []lang.NamedBody) error {
	if len(cls) == len(ords) {
		return nil
	}
	have := map[string]bool{}
	for _, b := range cls {
		have[b.Name] = true
	}
	for k := range len(ords) {
		if n := closureName(top, uint32(k+1)); !have[n] {
			return fmt.Errorf("%s: closure %s was not translated (%d of %d closures have a body)", top, n, len(cls), len(ords))
		}
	}
	return fmt.Errorf("%s: %d closure bodies for %d closures", top, len(cls), len(ords))
}

// translateFunc translates a function or method body and its closures (a sub-unit's work).
func (t *unitTrans) translateFunc(fd *ast.FuncDecl, shape *bodyShape, file *ast.File, name string, row uint32) ([]byte, error) {
	st := newStats()
	sig := t.signatureOf(fd)
	f := t.newFn(t.offset(fd.Pos()), file, name, t.closureFactsOf(shape.ords, fd.Body), st)
	f.b.Start(f.b.Block())
	if fd.Recv != nil {
		f.typeExprs(fd.Recv)
	}
	f.defers = f.facts.topDefers
	f.entry(sig.Recv(), fd.Type, sig)
	f.stmts(fd.Body.List)
	body, err := f.finish(fd.Body)
	if err != nil {
		return nil, lang.Fused(t.ru, name, err)
	}
	cls, err := t.closures(f, st)
	if err != nil {
		return nil, lang.Fused(t.ru, name, err)
	}
	if st.Truncated > 0 {
		// A fuse trip: the sub-unit fails alone (internal, Budget); the unit stores an Absent body (absentFunc).
		return nil, lang.FuseFailure(name, maxOps)
	}
	if err := everyClosure(name, f.facts.ords, cls); err != nil {
		return nil, err
	}
	bodies := append([]lang.NamedBody{{Name: name, Body: body}}, cls...)
	return t.fragmentBlob(st, func(b *store.Builder) error { return lang.AddBodies(b, row, bodies) })
}

// absentFunc is the fragment of a function whose translation passed the MaxOpsPerCallable fuse: the function and
// each of its closures an Absent body (absentBody), in the rows translateFunc would give them; no partial ops.
func (t *unitTrans) absentFunc(fd *ast.FuncDecl, shape *bodyShape, name string, row uint32) ([]byte, error) {
	st := newStats()
	st.Truncated++
	body, err := t.absentBody(fd, st)
	if err != nil {
		return nil, err
	}
	bodies := []lang.NamedBody{{Name: name, Body: body}}
	for k, n := range byOrdinal(shape.ords) {
		b, err := t.absentBody(n, st)
		if err != nil {
			return nil, err
		}
		bodies = append(bodies, lang.NamedBody{Name: closureName(name, uint32(k+1)), Body: b})
	}
	return t.fragmentBlob(st, func(b *store.Builder) error { return lang.AddBodies(b, row, bodies) })
}

// embedded reports whether a //go:embed directive binds vs: one in its doc comment, or in its declaration's when
// the declaration holds only vs.
func embedded(file *ast.File, vs *ast.ValueSpec) bool {
	docs := []*ast.CommentGroup{vs.Doc}
	for _, d := range file.Decls {
		if g, ok := d.(*ast.GenDecl); ok && len(g.Specs) == 1 && g.Specs[0] == vs {
			docs = append(docs, g.Doc)
		}
	}
	for _, g := range docs {
		if g == nil {
			continue
		}
		for _, c := range g.List {
			if fs := strings.Fields(c.Text); len(fs) > 0 && fs[0] == "//go:embed" {
				return true
			}
		}
	}
	return false
}

// initBody translates a file's package-variable initialisers, in source order of their specs (the file init
// scope): each initialiser runs and its value is written to its variable; a variable without one takes its zero
// value; a blank variable's initialiser still runs. What sets a variable with no Go code is written here too
// (unseenWriters).
func (t *unitTrans) initBody(file *ast.File, vars []*ast.ValueSpec, st *stats) (*model.Body, []lang.NamedBody, error) {
	var nodes []ast.Node
	for _, v := range vars {
		nodes = append(nodes, v)
	}
	top := "init:" + t.fileBase(file) // the scope's callable name, as its closures' symbols name it
	tripped := st.Truncated           // fuse trips before this scope (other bodies of the file's sub-unit)
	f := t.newFn(0, file, top, t.closureFactsOf(t.closureOrdinals(nodes...), nodes...), st)
	f.b.Start(f.b.Block())
	for _, vs := range vars {
		objs := make([]*types.Var, len(vs.Names))
		for i, n := range vs.Names {
			objs[i], _ = t.info.Defs[n].(*types.Var)
		}
		write := func(i int, v model.ValIx) {
			if vs.Names[i].Name == "_" {
				f.b.Ops().AddDiscard(v) // var _ = f(): its value is discarded by name
				return
			}
			if objs[i] == nil {
				return
			}
			sem, p := f.semantics(objs[i].Type())
			f.b.Ops().GlobalWrite(model.OpHead{Site: f.site(vs.Names[i]), Prov: p, Type: model.NoType}, sem, f.b.Sym(t.objSym(objs[i])), v)
		}
		typeOf := func(i int) types.Type {
			if objs[i] == nil {
				return nil
			}
			return objs[i].Type()
		}
		switch {
		case len(vs.Values) == 0 && embedded(file, vs):
			// the variable's content before any write is the checkout files its patterns match, never a
			// zero value. File cells are not built: the content is an Open value.
			f.row(rD05)
			for i := range vs.Names {
				if vs.Names[i].Name != "_" && objs[i] != nil {
					write(i, f.b.OpaqueValue(translate.OpaqueSpec{Row: rowByNo(rD05), Kind: model.OpaqueValue,
						Reason: model.ReasonNotBuilt, Open: model.LayerValue, Site: f.site(vs.Names[i]),
						Sym: model.NoSym, Type: f.typ(objs[i].Type())}, typedOpen))
				}
			}
		case len(vs.Values) == 0:
			for i := range vs.Names {
				if vs.Names[i].Name != "_" && objs[i] != nil {
					write(i, f.b.Ops().Zero(f.head(vs.Names[i], objs[i].Type())))
				}
			}
		case len(vs.Values) == len(vs.Names):
			for i, e := range vs.Values {
				write(i, f.exprTo(e, typeOf(i)))
			}
		default:
			vals, ts := f.multi(vs.Values[0], len(vs.Names))
			for i, v := range vals {
				write(i, f.convertTo(vs.Values[0], v, ts[i], typeOf(i)))
			}
		}
		for i, n := range vs.Names {
			if n.Name != "_" && objs[i] != nil {
				f.unseenWriters(file, vs, i, objs[i], write)
			}
		}
	}
	f.b.Ensure()
	body, err := f.finish(file)
	if err != nil {
		return nil, nil, err
	}
	cls, err := t.closures(f, st)
	if err != nil {
		return nil, nil, err
	}
	if st.Truncated == tripped {
		if err := everyClosure(top, f.facts.ords, cls); err != nil {
			return nil, nil, err
		}
		return body, cls, nil
	}
	// A fuse trip (reported by overBudget): the init scope and its closures are Absent bodies, never partial. The
	// file's declarations stay; its sub-unit does not fail.
	if body, err = t.absentBody(file, st); err != nil {
		return nil, nil, err
	}
	cls = cls[:0]
	for k, n := range byOrdinal(f.facts.ords) {
		b, err := t.absentBody(n, st)
		if err != nil {
			return nil, nil, err
		}
		cls = append(cls, lang.NamedBody{Name: closureName(top, uint32(k+1)), Body: b})
	}
	return body, cls, nil
}
