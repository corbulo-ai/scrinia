package memgraph

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Routes registered with a router of the program's own, or of a library no rule is of: no rule says that a call registers one, and the
// routes question has none of them. Their form says it: a method that at many places is given a constant path and a function
//
//	router.get({ path: ROUTES.LIST, validate, security: { … } }, handler)
//	router.get("/things", { … }, handler)
//	router.versioned.post({ path, access, security }).addVersion({ version, validate }, handler)
//	createEndpoint("/things", { method: "POST" }, handler)
//
// In the last two the function is given to a later call of the chain, or the method is an option. It is read off the call's own
// operands, through locals set once, module constants written once, the members of constant objects, templates and concatenations; no
// name of a program is known here. It is a form, never proof: each such row, and the list it is in, says so (gql ownRoutesGap).

// ownRoutePlaces is at how many places a method must have the form before its calls are taken for registrations: a call that has it once
// is as likely a request or a check of a path. The calls of a method with fewer are no rows of the routes, and a gap of the list names
// them. A call of a method that has the form at so many places, given a request's method in its options and a path that is no constant, is
// a registration too, with its path not known.
const ownRoutePlaces = 5

// ownRoute is one route registered in the form: at call (the value node of the call that is given the function).
type ownRoute struct {
	call    uint32
	methods []model.RequestMethod // one, or those of the list the registration gives; none: not known which
	path    string
	handler uint32 // the callable that serves it, inside the functions wrapped round it; model.NoIndex: not known which
	options []string
	library string   // the library whose routes it is one of (procedures.go); "": a router of the program's own
	paths   []string // such a route's names, where it has several
	fronts  []front  // what runs in front of it, in order, and why that may not be all
	open    []string
	left    []string // what runs before other routes and not before this one, by the paths it states
	few     bool     // its method has the form at fewer than ownRoutePlaces places: not taken for a route
}

// ownVerbs are the method names that are a request's method.
var ownVerbs = map[string]model.RequestMethod{"get": model.MethodGet, "post": model.MethodPost, "put": model.MethodPut, "patch": model.MethodPatch,
	"delete": model.MethodDelete, "del": model.MethodDelete, "head": model.MethodHead, "options": model.MethodOptions, "all": model.MethodAny, "any": model.MethodAny}

// ownPlace is a value: op x of f, read as call in runs f (nil: f's parameters are not known).
type ownPlace struct {
	f  *fnInfo
	x  model.OpIx
	in *ownCall
}

// ownCall is a call whose callee's returned object is read: call c of f, itself read as call in runs f.
type ownCall struct {
	f  *fnInfo
	c  model.OpIx
	in *ownCall
}

// ownReader reads the values of one registration. left is the work it may still do for the part asked (path, method, handler, options), in values read: what is made of values made of one
// another (const a = { ...a.b, ...a.c }) has no end, and what is not read when it is used up is told as not known.
type ownReader struct {
	*Graph
	left int
}

// ownWork is the allowance for one part. The most a part of 613 registrations of one large program read is 3,129 values.
const ownWork = 20000

// at is value x of the same function, read under the same call.
func (p ownPlace) at(x model.OpIx) ownPlace { return ownPlace{p.f, x, p.in} }

// ownRoutes are the program's routes of the form, by the node of the call given the function; read once.
func (gr *Graph) ownRoutes() map[uint32]*ownRoute {
	gr.wiring.ownOnce.Do(func() {
		var all []ownFound
		places := map[string]int{}
		for _, f := range gr.fns {
			if f == nil || f.absent {
				continue
			}
			for _, r := range gr.ownRoutesOf(f) {
				all = append(all, r)
				if !r.pathless {
					places[r.family]++
				}
			}
		}
		gr.wiring.own = map[uint32]*ownRoute{}
		ps := &procedures{gr: gr, c: gr.newReading()}
		routers, made := ps.endpointRouters(), map[uint32]string{} // made: the library a function makes endpoints with
		for i := range all {
			all[i].few = places[all[i].family] < ownRoutePlaces
			if all[i].few && all[i].pathless {
				continue // nothing says that it registers a route
			}
			gr.wiring.own[all[i].call] = &all[i].ownRoute
			if !all[i].few {
				for _, o := range all[i].given {
					ps.inOptions(o, 0, &all[i].fronts)
				}
				if f, op, ok := gr.opOf(all[i].call); ok {
					l := ps.makes(ownPlace{f: f, x: model.OpIx(op)}, 0)
					for _, t := range ps.c.calleesOf(f, model.OpIx(op)) {
						if l == "" {
							if _, was := made[t]; !was {
								made[t] = ps.libraryOf(t, map[uint32]bool{})
							}
							l = made[t]
						}
					}
					if r := routers[l]; r != nil {
						r.onto(&all[i].ownRoute)
					}
				}
			}
		}
		for _, r := range append(ps.routes(), ps.fileServed()...) {
			gr.wiring.own[r.call] = r
		}
	})
	return gr.wiring.own
}

type ownFound struct {
	ownRoute
	family   string     // what is counted over the program: the method that takes the function (verbs are one)
	given    []ownPlace // the options objects it was read from
	pathless bool       // the path is given and is no constant: the call is not counted
}

// ownRoutesOf are the calls of f in the form.
func (gr *Graph) ownRoutesOf(f *fnInfo) []ownFound {
	b := f.b
	var calls []model.OpIx
	for i, k := range b.Ops.Kind {
		if k == model.OpCall {
			calls = append(calls, model.OpIx(i))
		}
	}
	var out []ownFound
	var after map[model.OpIx][]model.OpIx // call → the calls on what it returns
	for _, c := range calls {
		gr := &ownReader{Graph: gr, left: ownWork}
		path, options, ok := gr.ownPath(f, c)
		pathless := !ok && gr.ownPathGiven(f, c, options)
		if !ok && !pathless || gr.wiringCall(f.value(uint32(c))) || slices.ContainsFunc(gr.labels[f.value(uint32(c))], model.LeavesProcess) {
			continue // a registration a rule states, or a request
		}
		name := calledName(b, c)
		var methods []model.RequestMethod
		if m, verb := ownVerbs[strings.ToLower(name)]; verb && !pathless {
			methods = []model.RequestMethod{m}
		}
		verb := len(methods) > 0
		gr.left = ownWork
		if m, has := gr.ownMember(options, "method", 0); has {
			methods, verb = gr.ownMethods(m), true
		}
		if !verb || pathless && len(methods) == 0 {
			continue
		}
		add := func(at model.OpIx, handler uint32, family string, version ownPlace) {
			r := ownFound{ownRoute: ownRoute{call: f.value(uint32(at)), methods: methods, path: path, handler: handler}, family: family, pathless: pathless}
			gr.left = ownWork
			gr.ownOptions(options, "", 0, &r.options)
			r.given = append(r.given, options)
			if version.f != nil {
				gr.left = ownWork
				gr.ownOptions(version, "", 0, &r.options)
				r.given = append(r.given, version)
			}
			slices.Sort(r.options)
			r.options = slices.Compact(r.options)
			out = append(out, r)
		}
		if h, ok := gr.ownHandler(f, c); ok {
			family := name
			if _, plain := ownVerbs[strings.ToLower(name)]; plain {
				family = "a verb"
			}
			add(c, h, family, ownPlace{})
			continue
		}
		if after == nil {
			after = map[model.OpIx][]model.OpIx{}
			for _, d := range calls {
				if v := b.Ops.B[d]; v != model.NoOperand && int(v) < len(b.Ops.Kind) {
					x := source(b, model.OpIx(v))
					after[x] = append(after[x], d)
				}
			}
		}
		todo, seen := slices.Clone(after[c]), map[model.OpIx]bool{c: true}
		for len(todo) > 0 {
			d := todo[0]
			todo = todo[1:]
			if seen[d] {
				continue
			}
			seen[d] = true
			todo = append(todo, after[d]...)
			if h, ok := gr.ownHandler(f, d); ok {
				add(d, h, "."+calledName(b, d), gr.ownObject(f, d))
			}
		}
	}
	return out
}

// ownPathGiven reports whether call c is given its path as a value that is no constant: before the options object with a request's method,
// an argument that is no object and no function.
func (gr *ownReader) ownPathGiven(f *fnInfo, c model.OpIx, options ownPlace) bool {
	args := callArgs(f.b, c)
	if len(args) < 2 || options.f == nil {
		return false
	}
	gr.left = ownWork
	p := gr.ownSource(ownPlace{f: f, x: args[0]}, 0)
	if p.f == nil || p.f.b.Ops.Kind[p.x] == model.OpConstructObject || p.f.b.Ops.Kind[p.x] == model.OpConstructCollection {
		return false
	}
	if _, constant := gr.ownText(p, 0); constant {
		return false // a text that is no path
	}
	_, function := gr.functionValue(p, 0)
	return !function
}

// ownMethods are the request methods the option at p names: one, or a list; Any for a text that is no method, none where it is no constant.
func (gr *ownReader) ownMethods(p ownPlace) []model.RequestMethod {
	p = gr.ownSource(p, 0)
	if p.f == nil {
		return nil
	}
	elems := []ownPlace{p}
	if b := p.f.b; b.Ops.Kind[p.x] == model.OpConstructCollection {
		elems = nil
		for i := range b.Ops.Kind {
			if w, ok := b.AsElemWrite(model.OpIx(i)); ok && b.Ops.A[i] == model.Operand(p.x) {
				elems = append(elems, p.at(model.OpIx(w.Value())))
			}
		}
	}
	var out []model.RequestMethod
	for _, e := range elems {
		t, constant := gr.ownText(e, 0)
		if !constant {
			return nil
		}
		m, ok := ownVerbs[strings.ToLower(t)]
		if !ok {
			m = model.MethodAny
		}
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// calledName is the name of the method or function call c names; "" for none.
func calledName(b *model.Body, c model.OpIx) string {
	x := b.Ops.A[c]
	if x == model.NoOperand || int(x) >= len(b.Ops.Kind) {
		return ""
	}
	sym := model.NoSym
	if k := b.Ops.Kind[x]; k == model.OpFuncRef {
		sym = model.SymIx(b.Ops.A[x])
	} else if k == model.OpFieldRead {
		sym = model.SymIx(b.Ops.B[x])
	}
	if sym == model.NoSym || int(sym) >= len(b.Syms.Name) || b.Syms.Name[sym] == model.NoStr {
		return ""
	}
	return b.Strings.At(b.Syms.Name[sym])
}

// ownPath is the path call c is given, alone or as a member of the object given, and that object (or the one given beside the path).
func (gr *ownReader) ownPath(f *fnInfo, c model.OpIx) (path string, options ownPlace, ok bool) {
	for _, a := range callArgs(f.b, c) {
		p := gr.ownSource(ownPlace{f: f, x: a}, 0)
		if p.f == nil {
			continue
		}
		if p.f.b.Ops.Kind[p.x] == model.OpConstructObject {
			if options.f != nil {
				continue
			}
			options = p
			for _, n := range []string{"path", "url"} {
				if m, has := gr.ownMember(p, n, 0); has {
					t, _ := gr.ownText(m, 0)
					path, ok = t, true
					break
				}
			}
			continue
		}
		if t, _ := gr.ownText(p, 0); !ok && isPath(t) {
			path, ok = t, true
		}
	}
	if !ok {
		path = model.DynamicPart
	}
	return path, options, ok
}

// isPath reports whether text t alone, no member named path, is a path: it begins with a slash, or with one after a part not known.
func isPath(t string) bool {
	return strings.HasPrefix(strings.TrimPrefix(t, model.DynamicPart), "/") && !strings.ContainsAny(t, " \n\t")
}

// ownObject is the first object written out among the arguments of call c.
func (gr *ownReader) ownObject(f *fnInfo, c model.OpIx) ownPlace {
	for _, a := range callArgs(f.b, c) {
		if p := gr.ownSource(ownPlace{f: f, x: a}, 0); p.f != nil && p.f.b.Ops.Kind[p.x] == model.OpConstructObject {
			return p
		}
	}
	return ownPlace{}
}

// ownHandler is the function call c is given last: itself, or the one inside the calls that wrap it; ok with NoIndex where a function
// is given and which one is not known.
func (gr *ownReader) ownHandler(f *fnInfo, c model.OpIx) (callable uint32, ok bool) {
	gr.left = ownWork
	args := callArgs(f.b, c)
	for i := len(args) - 1; i >= 0; i-- {
		if h, ok := gr.functionValue(ownPlace{f: f, x: args[i]}, 0); ok {
			return h, true
		}
	}
	return model.NoIndex, false
}

// ownDepth is how deep values made of values are followed: a chain of constants or wrappers deeper than this is told as not known.
const ownDepth = 40

func (gr *ownReader) functionValue(p ownPlace, depth int) (callable uint32, ok bool) {
	p = gr.ownSource(p, depth)
	if p.f == nil || depth > ownDepth {
		return model.NoIndex, false
	}
	b := p.f.b
	k := b.Ops.Kind[p.x]
	if k == model.OpClosure || k == model.OpFuncRef {
		n := model.NoIndex
		gr.Fwd.Edges(p.f.value(uint32(p.x)), graphaccess.FamLink, func(e uint32) {
			if to := gr.Fwd.To[e]; n == model.NoIndex && gr.Kinds[to] == KindCallable && gr.Fn(to) {
				n = to
			}
		})
		return n, true
	}
	if k == model.OpCall { // a wrapper round the function
		args := callArgs(b, p.x)
		for i := len(args) - 1; i >= 0; i-- {
			if h, ok := gr.functionValue(p.at(args[i]), depth+1); ok {
				return h, true
			}
		}
		if h, ok := gr.returnedFunction(p, depth); ok { // a function that makes the handler: buildHandler(deps)
			return h, true
		}
	}
	if t := b.Ops.Type[p.x]; t != model.NoType && int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypeFunc {
		return model.NoIndex, true
	}
	return model.NoIndex, false
}

// returnedFunction is the function that the one function of the program call p runs returns at its every return.
func (gr *ownReader) returnedFunction(p ownPlace, depth int) (callable uint32, ok bool) {
	f, one := gr.onlyCallee(p)
	if !one {
		return model.NoIndex, false
	}
	callable = model.NoIndex
	for blk, exit := range f.b.Blocks.Exit {
		if exit != model.ExitReturn {
			continue
		}
		sp := f.b.Blocks.Args[blk]
		if sp.N == 0 || int(f.b.Operands[sp.Off]) >= len(f.b.Ops.Kind) {
			return model.NoIndex, false
		}
		h, is := gr.functionValue(ownPlace{f, model.OpIx(f.b.Operands[sp.Off]), &ownCall{p.f, p.x, p.in}}, depth+1)
		if !is {
			return model.NoIndex, false
		}
		if ok && h != callable {
			h = model.NoIndex // one of several
		}
		callable, ok = h, true
	}
	return callable, ok
}

// ownSource is the value p is made by: through locals set once and conversions, a package variable or constant with one write, a member of an
// object written out, a parameter of the function whose returned object is read, and a function that returns an object.
func (gr *ownReader) ownSource(p ownPlace, depth int) ownPlace {
	if gr.left--; p.f == nil || int(p.x) >= len(p.f.b.Ops.Kind) || depth > ownDepth || gr.left < 0 {
		return ownPlace{}
	}
	p.x = source(p.f.b, p.x)
	b := p.f.b
	k := b.Ops.Kind[p.x] // every other op makes its value itself
	if k == model.OpGlobalRead {
		if w, ok := gr.onlyWrite(p.f.value(uint32(p.x))); ok {
			return gr.ownSource(w, depth+1)
		}
	}
	if k == model.OpFieldRead {
		s := model.SymIx(b.Ops.B[p.x])
		if s == model.NoSym || int(s) >= len(b.Syms.Name) || b.Syms.Name[s] == model.NoStr || b.Ops.A[p.x] == model.NoOperand {
			return p
		}
		if m, ok := gr.ownMember(gr.ownSource(p.at(model.OpIx(b.Ops.A[p.x])), depth+1), b.Strings.At(b.Syms.Name[s]), depth+1); ok {
			return gr.ownSource(m, depth+1)
		}
	}
	if k == model.OpUse && p.in != nil { // of a parameter's local, never set again
		if q, ok := paramOfLocal(b, model.LocalIx(b.Ops.A[p.x])); ok {
			return gr.ownSource(p.at(q), depth+1)
		}
	}
	if k == model.OpParam && p.in != nil && model.ParamKind(b.Ops.Sub[p.x]) == model.ParamPositional {
		if args, n := callArgs(p.in.f.b, p.in.c), int(b.Ops.B[p.x]); n < len(args) {
			return gr.ownSource(ownPlace{p.in.f, args[n], p.in.in}, depth+1)
		}
	}
	if k == model.OpCall {
		if o, ok := gr.returnedObject(p, depth); ok {
			return o
		}
	}
	return p
}

// paramOfLocal is the parameter that gives local l its only value.
func paramOfLocal(b *model.Body, l model.LocalIx) (model.OpIx, bool) {
	param, ok := model.NoOp, false
	for i, k := range b.Ops.Kind {
		if k == model.OpParam && model.LocalIx(b.Ops.A[i]) == l {
			param, ok = model.OpIx(i), true
		}
		if (k == model.OpDefine || k == model.OpAssign) && model.LocalIx(b.Ops.A[i]) == l {
			return model.NoOp, false
		}
	}
	return param, ok
}

// returnedObject is the object written out that the one function of the program call p runs returns, where it has one return
// (routeConfig(permissions) => ({ access, security: { authz: permissions } })), read with the arguments of the call.
func (gr *ownReader) returnedObject(p ownPlace, depth int) (ownPlace, bool) {
	f, ok := gr.onlyCallee(p)
	if !ok {
		return ownPlace{}, false
	}
	out, n := ownPlace{}, 0
	for blk, exit := range f.b.Blocks.Exit {
		if exit != model.ExitReturn {
			continue
		}
		n++
		if sp := f.b.Blocks.Args[blk]; sp.N > 0 && int(f.b.Operands[sp.Off]) < len(f.b.Ops.Kind) {
			out = gr.ownSource(ownPlace{f, model.OpIx(f.b.Operands[sp.Off]), &ownCall{p.f, p.x, p.in}}, depth+1)
		}
	}
	return out, n == 1 && out.f != nil && out.f.b.Ops.Kind[out.x] == model.OpConstructObject
}

// onlyCallee is the one function of the program, with its body, that call p can run.
func (gr *Graph) onlyCallee(p ownPlace) (*fnInfo, bool) {
	callee, several := model.NoIndex, false
	gr.Fwd.Edges(p.f.value(uint32(p.x)), graphaccess.FamLink, func(e uint32) {
		to := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || gr.Kinds[to] != KindCallable {
			return
		}
		several = several || callee != model.NoIndex && callee != to
		callee = to
	})
	if callee == model.NoIndex || several || !gr.Fn(callee) || gr.fns[callee] == nil || gr.fns[callee].absent {
		return nil, false
	}
	return gr.fns[callee], true
}

// onlyWrite is the value the one write of the package variable that value node v reads stores.
func (gr *Graph) onlyWrite(v uint32) (ownPlace, bool) {
	ds := gr.readDecls(v)
	if len(ds) != 1 {
		return ownPlace{}, false
	}
	stored, writes := uint32(0), 0
	gr.Rev.Edges(ds[0], graphaccess.FamLink, func(k uint32) {
		if !declWriteKinds[gr.Rev.Kind[k]] {
			return
		}
		writes++
		if s, ok := gr.storedOperand(gr.Rev.To[k]); ok && gr.Rev.Aux[k]&(model.AuxAddress|model.AuxPart) == 0 {
			stored = s
		} else {
			writes++ // its address or a part of it: not the whole value
		}
	})
	if writes != 1 {
		return ownPlace{}, false
	}
	f, i, ok := gr.opOf(stored)
	return ownPlace{f: f, x: model.OpIx(i)}, ok
}

// ownMember is the value of member name of the object written out at p: the last write of it, or that of an object spread into it. It is
// looked for from the end, so what is spread in before the write is not read.
func (gr *ownReader) ownMember(p ownPlace, name string, depth int) (ownPlace, bool) {
	if p.f == nil || depth > ownDepth || p.f.b.Ops.Kind[p.x] != model.OpConstructObject {
		return ownPlace{}, false
	}
	for i := len(p.f.b.Ops.Kind) - 1; i >= 0; i-- {
		n, v, spread := memberAt(p, model.OpIx(i))
		if n == name {
			return v, true
		}
		if spread {
			if m, ok := gr.ownMember(gr.ownSource(v, depth+1), name, depth+1); ok {
				return m, true
			}
		}
	}
	return ownPlace{}, false
}

// memberAt is what op i writes into the object p makes: the value v of member name, or (spread) the members of v; "" and false for neither.
func memberAt(p ownPlace, i model.OpIx) (name string, v ownPlace, spread bool) {
	b := p.f.b
	if b.Ops.A[i] != model.Operand(p.x) {
		return "", ownPlace{}, false
	}
	if w, ok := b.AsFieldWrite(i); ok {
		if s := w.Field(); s != model.NoSym && int(s) < len(b.Syms.Name) && b.Syms.Name[s] != model.NoStr {
			return b.Strings.At(b.Syms.Name[s]), p.at(model.OpIx(b.Ops.C[i])), false
		}
		return "", ownPlace{}, false
	}
	if b.Ops.Kind[i] == model.OpCopyMembers && b.Ops.B[i] != model.NoOperand {
		return "", p.at(model.OpIx(b.Ops.B[i])), true
	}
	return "", ownPlace{}, false
}

// spreadMember stands for the members of an object spread into another that are not known.
const spreadMember = "..."

// eachMember visits the members written into the object p makes, in order, a later one of a name after an earlier: its own, and those of
// the objects written out that are spread into it.
func (gr *ownReader) eachMember(p ownPlace, depth int, visit func(name string, v ownPlace)) {
	if p.f == nil || depth > ownDepth || p.f.b.Ops.Kind[p.x] != model.OpConstructObject {
		return
	}
	for i := range p.f.b.Ops.Kind {
		n, v, spread := memberAt(p, model.OpIx(i))
		if n != "" {
			visit(n, v)
		}
		if !spread {
			continue
		}
		from := gr.ownSource(v, depth+1)
		if from.f == nil || depth >= ownDepth || from.f.b.Ops.Kind[from.x] != model.OpConstructObject {
			visit(spreadMember, ownPlace{}) // what is spread in is not known: it may hold any member
			continue
		}
		gr.eachMember(from, depth+1, visit)
	}
}

// ownText is the constant text p is, with model.DynamicPart in the place of each part that is none; constant: it has no such part.
func (gr *ownReader) ownText(p ownPlace, depth int) (text string, constant bool) {
	p = gr.ownSource(p, depth)
	if p.f == nil || depth > ownDepth {
		return model.DynamicPart, false
	}
	b := p.f.b
	if l, ok := b.AsLiteral(p.x); ok {
		if v := l.Lit(); int(v) < len(b.Lits.Kind) {
			if t, ok := litText(&b.Lits, &b.Strings, v); ok {
				return t, true
			}
		}
		return model.DynamicPart, false
	}
	if b.Ops.Kind[p.x] == model.OpOperator && model.OperatorKind(b.Ops.Sub[p.x]) == model.OperatorAdd {
		l, lc := gr.ownText(p.at(model.OpIx(b.Ops.A[p.x])), depth+1)
		r, rc := gr.ownText(p.at(model.OpIx(b.Ops.B[p.x])), depth+1)
		if strings.HasSuffix(l, model.DynamicPart) {
			r = strings.TrimPrefix(r, model.DynamicPart)
		}
		return l + r, lc && rc
	}
	return model.DynamicPart, false
}

// ownOptions adds what the options object at p states, one text for each value: its members' names from the outside in, joined by dots,
// "=", and the value ("security.authz.requiredPrivileges=things-all"), but its path and method, which the route has. The elements of a list have the list's name.
func (gr *ownReader) ownOptions(p ownPlace, name string, depth int, out *[]string) {
	p = gr.ownSource(p, depth)
	if p.f == nil || depth > ownDepth {
		if name != "" {
			*out = append(*out, name+"="+model.DynamicPart)
		}
		return
	}
	b := p.f.b
	if b.Ops.Kind[p.x] == model.OpConstructObject {
		last := map[string]ownPlace{}
		var names []string
		gr.eachMember(p, depth, func(n string, v ownPlace) {
			if _, has := last[n]; !has {
				names = append(names, n)
			}
			last[n] = v
		})
		for _, n := range names {
			if depth == 0 && (n == "path" || n == "url" || n == "method") {
				continue // the route's own
			}
			gr.ownOptions(last[n], strings.TrimPrefix(name+"."+n, "."), depth+1, out)
		}
		return
	}
	if name == "" {
		return
	}
	if b.Ops.Kind[p.x] == model.OpConstructCollection {
		for i := range b.Ops.Kind {
			if w, ok := b.AsElemWrite(model.OpIx(i)); ok && b.Ops.A[i] == model.Operand(p.x) {
				gr.ownOptions(p.at(model.OpIx(w.Value())), name, depth+1, out)
			}
		}
		return
	}
	if h, ok := gr.functionValue(p, depth); ok {
		if h == model.NoIndex {
			*out = append(*out, name+"=<function>")
		} else {
			*out = append(*out, name+"=<function "+gr.keys[h]+">")
		}
		return
	}
	t, _ := gr.ownText(p, depth)
	*out = append(*out, name+"="+t)
}

func init() {
	of := func(gr *Graph, n uint32) *ownRoute {
		if gr.Kinds[n] != KindValue && gr.Kinds[n] != KindCallable && gr.Kinds[n] != KindDecl {
			return nil
		}
		return gr.ownRoutes()[n]
	}
	text := func(name string, visit func(gr *Graph, r *ownRoute, visit func(string))) *heldAttr {
		return &heldAttr{Name: name, Carriers: kinds(KindValue, KindCallable, KindDecl), Joined: true, Keys: func(gr *Graph, n uint32, v func(string)) {
			if r := of(gr, n); r != nil {
				visit(gr, r, v)
			}
		}}
	}
	registerAttrs(
		// ownRoute, on a call that registers a route in the form (ownRoutes): yes, or no where its method has
		// it at too few places
		&heldAttr{Name: "ownRoute", Carriers: kinds(KindValue, KindCallable, KindDecl), Joined: true, Vocab: yesNo, Valid: yesNoValid,
			Has: func(gr *Graph, n uint32) bool { return of(gr, n) != nil },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if r := of(gr, n); r != nil && r.few {
					visit(2)
				} else if r != nil {
					visit(1)
				}
			}},
		&heldAttr{Name: "ownRouteMethod", Carriers: kinds(KindValue, KindCallable, KindDecl), Joined: true, Vocab: enumVocab(model.RequestMethodValues()),
			Valid: func(v uint32) bool { return model.RequestMethod(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if r := of(gr, n); r != nil {
					for _, m := range r.methods {
						visit(uint32(m))
					}
				}
			}},
		text("ownRoutePath", func(_ *Graph, r *ownRoute, v func(string)) { v(r.path) }),
		text("ownRouteHandler", func(gr *Graph, r *ownRoute, v func(string)) {
			if r.handler != model.NoIndex {
				v(gr.handle(r.handler).String())
			}
		}),
		text("ownRouteLibrary", func(_ *Graph, r *ownRoute, v func(string)) {
			if r.library != "" {
				v(r.library)
			}
		}),
		text("ownRoutePaths", func(_ *Graph, r *ownRoute, v func(string)) {
			for _, p := range r.paths {
				v(p)
			}
		}),
		text("ownRouteOpen", func(_ *Graph, r *ownRoute, v func(string)) {
			for _, o := range r.open {
				v(o)
			}
		}),
		// ownRouteLeft: what runs before other routes and, by the paths it states, not before this one
		text("ownRouteLeft", func(_ *Graph, r *ownRoute, v func(string)) {
			for _, o := range r.left {
				v(o)
			}
		}),
		// ownRouteFront: as the front attribute of a route a rule states (wiring_chain_attrs.go)
		text("ownRouteFront", func(gr *Graph, r *ownRoute, v func(string)) {
			for k, f := range r.fronts {
				handle := ""
				if f.fn != model.NoIndex {
					handle = gr.handle(f.fn).String()
				}
				v(strings.Join([]string{strconv.Itoa(k), handle, f.name, f.at, f.v.refuses.String(), strings.Join(f.v.at, ", "), f.held, strings.Join(f.reads, ", ")}, query.FrontPart))
			}
		}),
		text("ownRouteOption", func(_ *Graph, r *ownRoute, v func(string)) {
			for _, o := range r.options {
				v(o)
			}
		}),
	)
}

// callArgs are the values call c passes, in order.
func callArgs(b *model.Body, c model.OpIx) []model.OpIx {
	sp := b.Ops.Extra[c]
	out := make([]model.OpIx, 0, sp.N)
	for _, v := range b.Operands[sp.Off : sp.Off+sp.N] {
		if int(v) < len(b.Ops.Kind) {
			out = append(out, model.OpIx(v))
		}
	}
	return out
}
