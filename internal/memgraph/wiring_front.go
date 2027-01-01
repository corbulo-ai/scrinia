package memgraph

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/fronts"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// front is something that certainly runs in front of a route: a function of the repository, or what a library names.
type front struct {
	fn   uint32 // NoIndex for a library's
	name string
	at   string
	v    verdict
	held string // the variable of the program that holds it, where it has no name of its own
	// reads are the places where it reads the request's path, of one that runs before routes by their paths (pathFront)
	reads []string
}

// written is a write of a module's global (a class attribute is one: p.views.B.permission_classes): op of f.
type written struct {
	f  *fnInfo
	op model.OpIx
}

// globals are the writes of the globals whose name ends in one the frameworks' lists and attributes name, by the global.
func (c *wrapper) globals() map[string][]written {
	if c.writes != nil {
		return c.writes
	}
	c.writes, c.changed = map[string][]written{}, map[string][]written{}
	want := map[string]bool{}
	for _, f := range fronts.Frameworks {
		for _, l := range f.Lists {
			want[l.Global] = true
		}
		for _, a := range f.Attributes {
			want[a.Name] = true
		}
	}
	for _, f := range c.gr.fns {
		if f == nil || f.absent {
			continue
		}
		c.gr.Stats.WrapWork.Add(1)
		for i, k := range f.b.Ops.Kind {
			if k == model.OpCall || k == model.OpOpaqueCall {
				// MIDDLEWARE.append(x), .insert(0, x), .remove(x)
				if r := f.b.Ops.B[i]; r != model.NoOperand && int(r) < len(f.b.Ops.Kind) && f.b.Ops.Kind[r] == model.OpGlobalRead {
					s := model.SymIx(f.b.Ops.A[r])
					if want[lastName(f.b, s)] {
						c.changed[symPkg(f.b, s)+"."+nameOfSym(f.b, s)] = append(c.changed[symPkg(f.b, s)+"."+nameOfSym(f.b, s)], written{f, model.OpIx(i)})
					}
				}
				continue
			}
			if k != model.OpGlobalWrite {
				continue
			}
			s := model.SymIx(f.b.Ops.A[i])
			name := nameOfSym(f.b, s)
			if want[name[strings.LastIndexByte(name, '.')+1:]] && !c.gr.libraryNode(c.idOf(f)) {
				id := symPkg(f.b, s) + "." + name
				c.writes[id] = append(c.writes[id], written{f, model.OpIx(i)})
			}
		}
	}
	return c.writes
}

// element is one entry of a list of classes or functions: its name in the program or in a library ("p.mw.Key"), with the class or
// function where the program declares it; sure: the list has it whatever way the module runs.
type element struct {
	name string // the dotted name; "" where the element is no name (IsAdmin | IsOwner)
	at   string
	sure bool
}

// elements are the elements of the list that value v of f is: written out, added together, or the value of another name.
func (c *wrapper) elements(f *fnInfo, v model.Operand, sure bool, depth int) (out []element, whole bool) {
	if v == model.NoOperand || int(v) >= len(f.b.Ops.Kind) || depth > ownDepth {
		return nil, false
	}
	whole = true
	b := f.b
	xs := valuesIn(b, model.OpIx(v))
	for _, x := range xs {
		c.gr.Stats.WrapWork.Add(1)
		one := sure && len(xs) == 1
		switch k := b.Ops.Kind[x]; {
		case k == model.OpConstructCollection:
			for i := range b.Ops.Kind {
				if w, ok := b.AsElemWrite(model.OpIx(i)); ok && b.Ops.A[i] == model.Operand(x) {
					name, _ := c.dotted(f, model.OpIx(w.Value()))
					out = append(out, element{name, c.place(f.value(uint32(i))), one})
				}
			}
		case k == model.OpOperator && model.OperatorKind(b.Ops.Sub[x]) == model.OperatorAdd:
			for _, o := range []model.Operand{b.Ops.A[x], b.Ops.B[x]} {
				es, all := c.elements(f, o, one, depth+1)
				out, whole = append(out, es...), whole && all
			}
		case k == model.OpGlobalRead:
			s := model.SymIx(b.Ops.A[x])
			ws := c.globals()[symPkg(b, s)+"."+nameOfSym(b, s)]
			if len(ws) == 0 {
				whole = false
			}
			for _, w := range ws {
				if w.f == f && w.op > x {
					continue // written after it is read
				}
				es, all := c.elements(w.f, w.f.b.Ops.B[w.op], one && len(ws) == 1, depth+1)
				out, whole = append(out, es...), whole && all
			}
		default:
			whole = false
		}
	}
	return out, whole
}

// dotted is the name value v of f stands for: a text that is one, or the class or function named there.
func (c *wrapper) dotted(f *fnInfo, v model.OpIx) (name string, ok bool) {
	b := f.b
	for _, x := range valuesIn(b, v) {
		if l, is := b.AsLiteral(x); is {
			if lit := l.Lit(); int(lit) < len(b.Lits.Kind) && b.Lits.Kind[lit] == model.LitString {
				t, _ := litText(&b.Lits, &b.Strings, lit)
				return t, true
			}
			return "", false
		}
		k := b.Ops.Kind[x]
		if k == model.OpGlobalRead || k == model.OpAddrGlobal || k == model.OpFuncRef {
			s := model.SymIx(b.Ops.A[x])
			return libraryName(symPkg(b, s), symRecv(b, s), nameOfSym(b, s)), true
		}
		if k == model.OpOpaqueValue || k == model.OpOpaqueCall { // a class named as a value: its record says which, or its type
			if q := b.Opaques.Sym[b.Ops.A[x]]; q != model.NoSym && b.Syms.Kind[q] == model.SymType {
				return libraryName(symPkg(b, q), symRecv(b, q), nameOfSym(b, q)), true
			}
			if q := b.Opaques.Sym[b.Ops.A[x]]; q != model.NoSym && symPkg(b, q) != "" {
				return libraryName(symPkg(b, q), symRecv(b, q), nameOfSym(b, q)), true
			}
			t := b.Ops.Type[x]
			for steps := 0; t != model.NoType && int(t) < len(b.Types.Kind) && steps < 4; steps++ {
				if b.Types.Kind[t] == model.TypeNamed {
					s := b.Types.Sym[t]
					return libraryName(symPkg(b, s), symRecv(b, s), nameOfSym(b, s)), true
				}
				t = b.Types.Elem[t]
			}
		}
		if k == model.OpConstructObject { // new Guard()
			if t := b.Ops.Type[x]; t != model.NoType && int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypeNamed {
				s := b.Types.Sym[t]
				return libraryName(symPkg(b, s), symRecv(b, s), nameOfSym(b, s)), true
			}
		}
		if k == model.OpCall { // Depends(f), IsOwner("x"): what is called
			if s := calledSym(b, x); s != model.NoSym {
				return libraryName(symPkg(b, s), symRecv(b, s), nameOfSym(b, s)), true
			}
		}
	}
	return "", false
}

func symRecv(b *model.Body, s model.SymIx) string {
	if s == model.NoSym || int(s) >= len(b.Syms.Recv) || b.Syms.Recv[s] == model.NoStr {
		return ""
	}
	return b.Strings.At(b.Syms.Recv[s])
}

// libraryName is the name fronts.Library has of a symbol: a Python module without its mark, and the program's own modules without
// the name of their unit.
func libraryName(pkg, recv, name string) string {
	parts := []string{}
	if p, ok := strings.CutPrefix(pkg, "py:"); ok {
		parts = append(parts, p)
	} else if p, ok := strings.CutPrefix(pkg, "java:"); ok {
		parts = append(parts, p)
	} else if !strings.HasPrefix(pkg, "python/") && pkg != "" {
		parts = append(parts, pkg)
	}
	if recv != "" {
		parts = append(parts, recv)
	}
	if name != "__init__" || recv == "" { // a class that is called is the class
		parts = append(parts, name)
	}
	return strings.Join(parts, ".")
}

// libraryClass is a library's type by fronts.Library's name for it; is false, and the name id itself, for the program's own.
func libraryClass(id string) (name string, is bool) {
	if p, ok := strings.CutPrefix(id, "py:"); ok {
		return p, true
	}
	if strings.HasPrefix(id, "npm:") {
		return id, true
	}
	if !strings.HasPrefix(id, "@lib/") {
		return id, false
	}
	for _, ext := range []string{".py", ".pyi", ".d.ts", ".d.mts", ".d.cts", ".ts", ".js", ".mjs", ".cjs"} {
		if i := strings.Index(id, ext+"."); i > 0 {
			return libraryName(catalogued(id[:i+len(ext)]), "", id[i+len(ext)+1:]), true
		}
	}
	return id, true
}

func isLibraryClass(id string) bool {
	_, is := libraryClass(id)
	return is
}

// classNamed is the type declaration of the repository, or of a library held, that dotted name names; ident its full name.
func (c *wrapper) classNamed(name string) (n uint32, ident string, ok bool) {
	if name == "" {
		return 0, "", false
	}
	if c.typeEnds == nil {
		c.typeEnds, c.typeLast = map[string]string{}, map[string][]string{}
		for id, n := range c.gr.typeByKey {
			if n == noType {
				continue
			}
			// the program's own modules are named below their unit: "python/program.p.mw.Key"
			if i := strings.IndexByte(id, '.'); i > 0 && strings.HasPrefix(id, "python/") {
				c.typeEnds[id[i+1:]] = id
			} else {
				end, _ := libraryClass(id)
				c.typeEnds[end] = id
			}
		}
		for end := range c.typeEnds {
			last := end[strings.LastIndexByte(end, '.')+1:]
			c.typeLast[last] = append(c.typeLast[last], end)
		}
	}
	id, ok := c.typeEnds[name]
	if !ok {
		// a source root below the repository's: "paperless.middleware.X" in src/
		for _, end := range c.typeLast[name[strings.LastIndexByte(name, '.')+1:]] {
			c.gr.Stats.WrapWork.Add(1)
			if strings.HasSuffix(end, "."+name) {
				if ok {
					return 0, "", false
				}
				id, ok = c.typeEnds[end], true
			}
		}
		if !ok {
			return 0, "", false
		}
	}
	return c.gr.typeByKey[id], id, true
}

// typeIdentOf is type node n's full name ("": it has none here).
func (c *wrapper) typeIdentOf(n uint32) string {
	if c.typeIdent == nil {
		c.typeIdent = map[uint32]string{}
		for id, n := range c.gr.typeByKey {
			c.typeIdent[n] = id
		}
	}
	return c.typeIdent[n]
}

// bases are class n and those it extends, itself first, nearest first; names are the library classes among them that have no
// declaration here, by fronts' name. all: the ancestry is known to its end.
func (c *wrapper) bases(n uint32) (nodes []uint32, names []string, paths []string) {
	if c.libraryClasses == nil {
		c.libraryClasses = map[DeclKey]string{}
		for _, k := range fronts.Library {
			i := strings.LastIndexByte(k.Name, '.')
			if i > 0 {
				p := "py:" + k.Name[:i]
				c.libraryClasses[DeclKey{Path: p, Key: model.StableKey{Package: p, Name: k.Name[i+1:]}.Hash()}] = k.Name
			}
		}
	}
	seen := map[uint32]bool{n: true}
	for todo := []uint32{n}; len(todo) > 0; {
		d := todo[0]
		todo = todo[1:]
		c.gr.Stats.WrapWork.Add(1)
		nodes = append(nodes, d)
		if id := c.typeIdentOf(d); id != "" {
			name, library := libraryClass(id)
			paths = append(paths, name)
			if library {
				names = append(names, name)
			}
		} else if k, ok := c.gr.Decl(d); ok {
			path := strings.TrimPrefix(catalogued(k.Path), "py:")
			name, known := c.libraryClasses[DeclKey{Path: k.Path, Key: k.Key}]
			if !known && path != "" {
				name = path // the class has no name here, its module does
			}
			paths = append(paths, path)
			if name != "" {
				names = append(names, name)
			}
		}
		c.gr.Fwd.Edges(d, graphaccess.FamLink, func(e uint32) {
			if t := c.gr.Fwd.To[e]; c.gr.Fwd.Kind[e] == model.EdgeTInherits && !seen[t] {
				seen[t] = true
				todo = append(todo, t)
			}
		})
	}
	return nodes, names, paths
}

// methodOf is the function of the repository that method name of class n runs: its own, or the nearest it inherits.
func (c *wrapper) methodOf(n uint32, name string) (uint32, bool) {
	nodes, _, _ := c.bases(n)
	for _, d := range nodes {
		id := c.typeIdentOf(d)
		if id == "" {
			continue
		}
		if h, ok := c.functionsNamed()[id+"."+name]; ok {
			return h, true
		}
	}
	return 0, false
}

// functionsNamed are the repository's functions by name.
func (c *wrapper) functionsNamed() map[string]uint32 {
	if c.named == nil {
		c.named = map[string]uint32{}
		for h, f := range c.gr.fns {
			if f != nil && !f.absent && !c.gr.libraryNode(uint32(h)) {
				c.named[c.gr.keys[uint32(h)]] = uint32(h)
			}
		}
	}
	return c.named
}

// functionNamed is the one function of the program whose full name ends in dotted name name.
func (c *wrapper) functionNamed(name string) (h uint32, ok bool) {
	if name == "" {
		return 0, false
	}
	if c.namedLast == nil {
		c.namedLast = map[string][]string{}
		for id := range c.functionsNamed() {
			last := id[strings.LastIndexByte(id, '.')+1:]
			c.namedLast[last] = append(c.namedLast[last], id)
		}
	}
	for _, id := range c.namedLast[name[strings.LastIndexByte(name, '.')+1:]] {
		c.gr.Stats.WrapWork.Add(1)
		if strings.HasSuffix(id, "."+name) {
			if ok {
				return 0, false
			}
			h, ok = c.functionsNamed()[id], true
		}
	}
	return h, ok
}

// frontsOf are what element l of a list puts in front: the methods of its class, the function, or what is known of a library's.
func (c *wrapper) frontsOf(l element, methods []fronts.Method, fw fronts.Framework) []front {
	if n, id, ok := c.classNamed(l.name); ok && !isLibraryClass(id) {
		var out []front
		for _, m := range methods {
			if h, ok := c.methodOf(n, m.Name); ok {
				out = append(out, front{fn: h, at: l.at, v: c.refuses(h, fw, m.Form)})
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if h, ok := c.functionNamed(l.name); ok {
		return []front{{fn: h, at: l.at, v: c.refuses(h, fw, fronts.Next)}}
	}
	return []front{c.libraryFront(l.name, l.at)}
}

func (c *wrapper) libraryFront(name, at string) front {
	f := front{fn: model.NoIndex, name: name, at: at, v: verdict{refuses: model.FrontUnknown}}
	if refuses, known := fronts.Says(name); known && refuses {
		f.v.refuses = model.FrontYes
	} else if known {
		f.v.refuses = model.FrontNo
	}
	return f
}

// listOf is list l of framework fw as the program writes it, once: what it puts in front, and what is open about it.
func (c *wrapper) listOf(fw fronts.Framework, l fronts.List) (out []front, open []string) {
	key := l.Global + "\x00" + l.Setting
	if v, ok := c.lists[key]; ok {
		return v.fronts, v.open
	}
	per := [][]element{}
	var ids []string
	for id := range c.globals() {
		if strings.HasSuffix(id, "."+l.Global) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		ws := c.globals()[id]
		for _, w := range c.changed[id] {
			open = append(open, c.place(w.f.value(uint32(w.op)))+": "+l.Global+" is changed here by a call; what it then holds is not read")
		}
		var es []element
		for _, w := range ws {
			v := w.f.b.Ops.B[w.op]
			if l.Setting != "" {
				v = c.settingIn(w.f, v, l.Setting)
				if v == model.NoOperand {
					continue
				}
			}
			whole := !c.reaches(w.f, model.NoIndex, model.NoIndex, uint32(w.op))
			got, all := c.elements(w.f, v, whole && (len(ws) == 1 || w.op == ws[0].op || c.keeps(w)), 0)
			if !all {
				open = append(open, c.place(w.f.value(uint32(w.op)))+": "+l.Global+" is put together here from parts that are not read")
			}
			es = append(es, got...)
		}
		per = append(per, es)
	}
	count := map[string]int{}
	for _, es := range per {
		names := map[string]bool{}
		for _, e := range es {
			if e.sure && !names[e.name] {
				names[e.name] = true
				count[e.name]++
			}
		}
	}
	seen := map[string]bool{}
	for _, es := range per {
		for _, e := range es {
			if e.name != "" && seen[e.name] {
				continue
			}
			seen[e.name] = true
			switch {
			case e.name == "":
				open = append(open, e.at+": an element of "+l.Global+" that is no name")
			case count[e.name] == len(per):
				out = append(out, c.frontsOf(e, l.Methods, fw)...)
			default:
				open = append(open, e.at+": "+e.name+" is in "+l.Global+" on some of the ways the settings are made, not on all")
			}
		}
	}
	if len(ids) == 0 && l.Setting == "" {
		open = append(open, "no "+l.Global+" was found in the program: what stands there runs in front of every route")
	}
	c.lists[key] = madeList{out, open}
	return out, open
}

type madeList struct {
	fronts []front
	open   []string
}

// keeps reports whether write w of a global adds to what it was: its value reads it.
func (c *wrapper) keeps(w written) bool {
	b := w.f.b
	s := model.SymIx(b.Ops.A[w.op])
	for todo := []model.Operand{b.Ops.B[w.op]}; len(todo) > 0; {
		v := todo[0]
		todo = todo[1:]
		if v == model.NoOperand || int(v) >= len(b.Ops.Kind) {
			continue
		}
		for _, x := range valuesIn(b, model.OpIx(v)) {
			if b.Ops.Kind[x] == model.OpGlobalRead && nameOfSym(b, model.SymIx(b.Ops.A[x])) == nameOfSym(b, s) {
				return true
			}
			if b.Ops.Kind[x] == model.OpOperator && int(b.Ops.A[x]) < int(x) {
				todo = append(todo, b.Ops.A[x], b.Ops.B[x])
			}
		}
	}
	return false
}

// settingIn is the value under key of the dictionary value v of f is.
func (c *wrapper) settingIn(f *fnInfo, v model.Operand, key string) model.Operand {
	b := f.b
	if v == model.NoOperand || int(v) >= len(b.Ops.Kind) {
		return model.NoOperand
	}
	for _, x := range valuesIn(b, model.OpIx(v)) {
		if b.Ops.Kind[x] != model.OpConstructCollection {
			continue
		}
		for i := range b.Ops.Kind {
			w, ok := b.AsElemWrite(model.OpIx(i))
			if !ok || b.Ops.A[i] != model.Operand(x) {
				continue
			}
			if l, is := b.AsLiteral(model.OpIx(b.Ops.B[i])); is {
				if t, _ := litText(&b.Lits, &b.Strings, l.Lit()); t == key {
					return model.Operand(w.Value())
				}
			}
		}
	}
	return model.NoOperand
}

// frontOf is what certainly runs in front of route x, in the order it runs: what stands in front of every route of its framework,
// what the wrapped-by rows out name, what its options do, what its class and its handler's decorators do. What may run and may
// not is stated in facts.
func (c *wrapper) frontOf(x uint32, out []wrapped, facts *chainFacts) []front {
	aw, i, _ := c.row(x)
	fw := fronts.Of(aw.Framework[i])
	var rows []front
	open := func(notes []string) {
		for _, n := range notes {
			facts.add(model.CompletenessOpen, n)
		}
	}
	for _, l := range fw.Lists {
		if l.Only == "" {
			fs, notes := c.listOf(fw, l)
			rows = append(rows, fs...)
			open(notes)
		}
	}
	for _, t := range fw.Tokens {
		fs, notes := c.provided(x, fw, t)
		rows = append(rows, fs...)
		open(notes)
	}
	fs, notes := c.ruledFronts(x, fw)
	rows = append(rows, fs...)
	open(notes)
	for _, u := range out {
		if u.compl == model.CompletenessExact {
			if fs, notes, is := c.checkFront(u.x, fw); is {
				rows = append(rows, fs...)
				open(notes)
				continue
			}
			for _, r := range c.itemFronts(u.x, fw) {
				rows = append(rows, c.needed(r, fw, map[uint32]bool{})...)
				rows = append(rows, r)
			}
		}
	}
	fs, notes = c.optionFronts(x, fw)
	rows = append(rows, fs...)
	open(notes)
	if n, ok := c.classOf(x, fw); ok {
		fs, notes := c.classFronts(n, fw)
		rows = append(rows, fs...)
		open(notes)
	}
	rows = append(rows, c.objectsAround(x, fw)...)
	fs, notes = c.madeElsewhere(x, fw)
	rows = append(rows, fs...)
	open(notes)
	for _, r := range rows {
		if r.fn != model.NoIndex {
			continue
		}
		switch {
		case r.v.refuses == model.FrontYes && len(r.v.at) > 0: // what the program itself asks
		case r.v.refuses == model.FrontYes:
			facts.add(model.CompletenessOpen, r.at+": "+r.name+", a library's: it can refuse the request")
		case r.v.refuses != model.FrontNo && r.name != "":
			facts.add(model.CompletenessOpen, r.at+": "+r.name+": whether it can refuse the request is not known")
		case r.v.refuses != model.FrontNo:
			facts.add(model.CompletenessOpen, r.at+": in front of the route, and no function of the repository: a library's, or an object's method; what it checks is not listed")
		}
	}
	return rows
}

// needed are what runs before r for it: what is written in the declaration of a dependency (def user(t = Depends(token))).
func (c *wrapper) needed(r front, fw fronts.Framework, seen map[uint32]bool) []front {
	if r.fn == model.NoIndex || seen[r.fn] {
		return nil
	}
	seen[r.fn] = true
	var out []front
	for _, u := range c.hereIn[r.fn] {
		for _, s := range c.itemFronts(u, fw) {
			out = append(append(out, c.needed(s, fw, seen)...), s)
		}
	}
	return out
}

// itemFronts are what middleware item u puts in front.
func (c *wrapper) itemFronts(u uint32, fw fronts.Framework) []front {
	aw, i, _ := c.row(u)
	made := aw.Scope[i] == model.UseScopeCall && aw.HandlerOp[i] != aw.Op[i] // a function around the handler
	form := fw.Use
	switch {
	case made:
		form = fronts.Next
	case aw.Scope[i] == model.UseScopeHere:
		form = fw.Here
	case aw.Scope[i] == model.UseScopeDecorated || aw.Scope[i] == model.UseScopeAll && aw.HandlerOp[i] != aw.Op[i]:
		form = fw.Decorated
	}
	at := c.place(c.node[u])
	if f, op := c.opOfItem(u); len(fw.OptionHooks) > 0 && aw.Scope[i] == model.UseScopeAll {
		// addHook("onResponse", f) runs after the handler
		if args := callArgs(f.b, op); len(args) > 0 {
			if name, ok := c.dotted(f, args[0]); ok && !slices.Contains(fw.OptionHooks, name) {
				return nil
			}
		}
	}
	if out := c.stacked(u, fw, form); len(out) > 0 {
		return out
	}
	var out []front
	for _, h := range c.handlersOf(u) {
		if !c.gr.libraryNode(h) && !slices.ContainsFunc(out, func(f front) bool { return f.fn == h }) {
			out = append(out, front{fn: h, at: at, v: c.refuses(h, fw, form)})
		}
	}
	if len(out) > 0 {
		return out
	}
	f := c.gr.fns[c.w.Fn[u]]
	name := ""
	if aw.Scope[i] == model.UseScopeHere && f.b.Ops.Kind[aw.Op[i]] == model.OpCall && len(callArgs(f.b, aw.Op[i])) == 0 {
		return []front{{fn: model.NoIndex, at: at, v: verdict{refuses: model.FrontUnknown}}} // Depends(): the parameter's own type
	}
	if v, ok := f.b.CallOperand(aw.HandlerOp[i], aw.HandlerSlot[i]); ok && model.OpIx(v) != aw.Op[i] && v != model.NoOperand && int(v) < len(f.b.Ops.Kind) {
		name, _ = c.dotted(f, model.OpIx(v))
		if n, is := c.classTyped(f, model.OpIx(v)); is && fw.Here == fronts.Raises { // an object of a class: what runs is its __call__
			if h, ok := c.methodOf(n, "__call__"); ok {
				return []front{{fn: h, at: at, v: c.refuses(h, fw, form)}}
			}
		}
	}
	if n, id, ok := c.classNamed(name); ok { // a class, or an object of one
		for _, m := range fw.Classes {
			if h, ok := c.methodOf(n, m.Name); ok {
				return []front{{fn: h, at: at, v: c.refuses(h, fw, m.Form)}}
			}
		}
		if c.gr.isTypeDecl(n) && !isLibraryClass(id) { // an object of it is made for the request
			if h, ok := c.methodOf(n, "__init__"); ok {
				return []front{{fn: h, at: at, v: c.refuses(h, fw, fronts.Raises)}}
			}
			return []front{{fn: model.NoIndex, name: id, at: at, v: verdict{refuses: model.FrontUnknown}}}
		}
	}
	if v, ok := f.b.CallOperand(aw.HandlerOp[i], aw.HandlerSlot[i]); ok && len(fw.Askers) > 0 && v != model.NoOperand && int(v) < len(f.b.Ops.Kind) {
		if r, ok := c.asker(f, model.OpIx(v), fw); ok {
			r.at = at
			return []front{r}
		}
	}
	return []front{c.libraryFront(name, at)}
}

// asker is the row of value v of f where it is an object of a library's class that asks for something of the request (fronts.Askers).
func (c *wrapper) asker(f *fnInfo, v model.OpIx, fw fronts.Framework) (front, bool) {
	c.readGlobalWrites()
	for steps := 0; steps < ownDepth; steps++ {
		xs := valuesIn(f.b, v)
		if len(xs) != 1 {
			return front{}, false
		}
		x := xs[0]
		if f.b.Ops.Kind[x] == model.OpGlobalRead {
			s := model.SymIx(f.b.Ops.A[x])
			ws := c.globalWrites[symPkg(f.b, s)+"."+nameOfSym(f.b, s)]
			if len(ws) != 1 {
				return front{}, false
			}
			f, v = ws[0].f, model.OpIx(ws[0].f.b.Ops.B[ws[0].op])
			continue
		}
		if f.b.Ops.Kind[x] == model.OpConstructObject { // a class that is held: its constructor is the call
			for i, k := range f.b.Ops.Kind {
				if k == model.OpCall && f.b.Ops.B[i] == model.Operand(x) {
					x = model.OpIx(i)
					break
				}
			}
		}
		if f.b.Ops.Kind[x] != model.OpCall {
			return front{}, false
		}
		s := calledSym(f.b, x)
		name := libraryName(symPkg(f.b, s), symRecv(f.b, s), nameOfSym(f.b, s))
		if !slices.Contains(fw.Askers, name[strings.LastIndexByte(name, '.')+1:]) {
			return front{}, false
		}
		r := front{fn: model.NoIndex, name: name, v: verdict{refuses: model.FrontYes}}
		args := callArgs(f.b, x)
		if j, ok := f.b.KeywordArg(x, fw.Quiet); ok && int(j) < len(args) {
			r.v.refuses = model.FrontUnknown
			if l, is := f.b.AsLiteral(args[j]); is {
				switch t, _ := litText(&f.b.Lits, &f.b.Strings, l.Lit()); {
				case strings.EqualFold(t, "false"):
					r.v.refuses = model.FrontNo
				case strings.EqualFold(t, "true"):
					r.v.refuses = model.FrontYes
				}
			}
		}
		return r, true
	}
	return front{}, false
}

// stacked are what the value item u registers was put together from (fronts.Stack), in the order they run.
func (c *wrapper) stacked(u uint32, fw fronts.Framework, form fronts.Form) []front {
	if fw.Stack.Method == "" {
		return nil
	}
	aw, i, _ := c.row(u)
	f := c.gr.fns[c.w.Fn[u]]
	b := f.b
	v, ok := operandAt(b, aw.HandlerOp[i], aw.HandlerSlot[i])
	if !ok {
		return nil
	}
	calls, root := chainOf(b, v)
	if s := calledSym(b, root); !strings.HasPrefix(symPkg(b, s), fw.Stack.Maker.Pkg) || !strings.HasSuffix(strings.TrimPrefix(symRecv(b, s)+"::", "::")+nameOfSym(b, s), fw.Stack.Maker.Name) {
		return nil
	}
	var out []front
	for _, x := range slices.Backward(calls) {
		c.gr.Stats.WrapWork.Add(1)
		at := c.place(f.value(uint32(x)))
		args := callArgs(b, x)
		if lastName(b, calledSym(b, x)) != fw.Stack.Method || len(args) != 1 {
			out = append(out, c.libraryFront(strings.TrimSuffix(fw.Stack.Maker.Name, "::new")+"."+lastName(b, calledSym(b, x)), at))
			continue
		}
		found := false
		_, made := chainOf(b, args[0])
		if b.Ops.Kind[made] == model.OpCall {
			for _, a := range callArgs(b, made) { // from_fn(f), from_fn_with_state(state, f)
				for _, y := range valuesIn(b, a) {
					if b.Ops.Kind[y] != model.OpFuncRef && b.Ops.Kind[y] != model.OpClosure {
						continue
					}
					for _, g := range c.closureOf(f, y) {
						if h := c.idOf(g); !c.gr.libraryNode(h) {
							out, found = append(out, front{fn: h, at: at, v: c.refuses(h, fw, form)}), true
						}
					}
				}
			}
		}
		if !found {
			name := ""
			if b.Ops.Kind[made] == model.OpCall {
				s := calledSym(b, made)
				name = libraryName(symPkg(b, s), symRecv(b, s), nameOfSym(b, s))
			}
			out = append(out, c.libraryFront(name, at))
		}
	}
	return out
}

// chainOf are the calls made on one another that end in value v of b, the last first, and the one they start with (v itself where it
// is no such call).
func chainOf(b *model.Body, v model.OpIx) (calls []model.OpIx, root model.OpIx) {
	for root = v; ; {
		xs := valuesIn(b, root)
		if len(xs) != 1 || b.Ops.Kind[xs[0]] != model.OpCall {
			return calls, root
		}
		root = xs[0]
		recv := b.Ops.B[root]
		if recv == model.NoOperand || int(recv) >= int(root) {
			return calls, root
		}
		calls = append(calls, root)
		root = model.OpIx(recv)
	}
}

// opOfItem is the function and op of item x's registration.
func (c *wrapper) opOfItem(x uint32) (*fnInfo, model.OpIx) {
	aw, i, _ := c.row(x)
	return c.gr.fns[c.w.Fn[x]], aw.Op[i]
}

// classOf is the class whose method serves route x, where a method of it makes the handler (path("a", views.A.as_view())).
func (c *wrapper) classOf(x uint32, fw fronts.Framework) (n uint32, ok bool) {
	if len(fw.ClassMakers) == 0 {
		return 0, false
	}
	f, op := c.opOfItem(x)
	b := f.b
	calls := []model.OpIx{op}
	for _, a := range callArgs(b, op) {
		calls = append(calls, valuesIn(b, a)...)
	}
	for _, m := range calls {
		s := model.NoSym
		if k := b.Ops.Kind[m]; k == model.OpCall {
			s = calledSym(b, m)
		} else if k == model.OpOpaqueCall {
			s = b.Opaques.Sym[b.Ops.A[m]]
		}
		if !slices.Contains(fw.ClassMakers, lastName(b, s)) {
			continue
		}
		recv := b.Ops.B[m]
		if recv == model.NoOperand {
			if t := b.Ops.A[m]; int(t) < len(b.Ops.Kind) && b.Ops.Kind[t] == model.OpFuncRef {
				recv = b.Ops.B[t]
			}
		}
		if recv == model.NoOperand || int(recv) >= len(b.Ops.Kind) {
			continue
		}
		name, named := c.dotted(f, model.OpIx(recv))
		if n, _, is := c.classNamed(name); named && is {
			return n, true
		}
		if n, is := c.classTyped(f, model.OpIx(recv)); is {
			return n, true
		}
	}
	return 0, false
}

// classTyped is the class that value v of f is, by its type (views.A, a member of a module).
func (c *wrapper) classTyped(f *fnInfo, v model.OpIx) (uint32, bool) {
	t := f.b.Ops.Type[v]
	for steps := 0; t != model.NoType && int(t) < len(f.b.Types.Kind) && steps < 4; steps++ {
		if n, ok := c.gr.typeByKey[f.typeKeys()[t]]; ok && n != noType && f.b.Types.Kind[t] == model.TypeNamed {
			return n, true
		}
		t = f.b.Types.Elem[t]
	}
	return 0, false
}

// classFronts are what class n of a route puts in front of its methods: the attribute of the nearest class that has one, the
// mixins, the methods that run before, the decorators around it.
func (c *wrapper) classFronts(n uint32, fw fronts.Framework) (out []front, open []string) {
	nodes, names, paths := c.bases(n)
	where := c.place(n)
	for _, p := range paths {
		switch own := slices.ContainsFunc(fw.Own, func(o string) bool { return p == o || strings.HasPrefix(p, o+".") }); {
		case p == "":
			open = append(open, where+": the class of the route extends one that is not read; what that puts in front is not listed")
		case !own && slices.Contains(names, p):
			if _, known := fronts.Says(p); !known {
				open = append(open, where+": the class of the route extends "+p+", a library's; whether it puts something in front is not known")
			}
		}
	}
	if len(fw.ClassWrappers) > 0 {
		out = append(out, c.classWrapped(n, fw)...)
		for _, w := range c.decorated[n] {
			b := w.f.b
			s := calledSym(b, w.op)
			name := libraryName(symPkg(b, s), symRecv(b, s), nameOfSym(b, s))
			if _, known := fronts.Says(name); !known && !slices.ContainsFunc(fw.ClassWrappers, func(k fronts.Callee) bool { return k.Pkg+"."+k.Name == name }) {
				open = append(open, c.place(w.f.value(uint32(w.op)))+": "+name+" decorates the class of the route; whether it puts something in front is not read")
			}
		}
	}
	for _, name := range names {
		if refuses, known := fronts.Says(name); known && refuses {
			out = append(out, c.libraryFront(name, where))
		}
	}
	for _, d := range nodes {
		id := c.typeIdentOf(d)
		if id == "" {
			continue
		}
		for _, m := range fw.ClassMethods {
			if h, ok := c.functionsNamed()[id+"."+m.Name]; ok {
				out = append(out, front{fn: h, at: c.place(h), v: c.refuses(h, fw, m.Form)})
			}
		}
	}
	for _, a := range fw.Attributes {
		if !slices.ContainsFunc(paths, func(p string) bool { return p == a.Base || strings.HasPrefix(p, a.Base+".") }) {
			continue
		}
		if h, ok := c.methodOf(n, a.Overrides); ok {
			open = append(open, c.place(h)+": "+a.Overrides+" decides what is in front of the route and is not read")
			continue
		}
		set := false
		for _, d := range nodes {
			ws := c.globals()[c.typeIdentOf(d)+"."+a.Name]
			if len(ws) == 0 {
				continue
			}
			set = true
			for _, w := range ws {
				es, all := c.elements(w.f, w.f.b.Ops.B[w.op], len(ws) == 1, 0)
				if !all {
					open = append(open, c.place(w.f.value(uint32(w.op)))+": "+a.Name+" is put together here from parts that are not read")
				}
				for _, e := range es {
					if e.name == "" || !e.sure {
						open = append(open, e.at+": an element of "+a.Name+" that is not read")
						continue
					}
					out = append(out, c.frontsOf(e, a.Methods, fw)...)
				}
			}
			break
		}
		for _, l := range fw.Lists {
			if !set && l.Global == a.Default {
				fs, notes := c.listOf(fw, l)
				out, open = append(out, fs...), append(open, notes...)
			}
		}
	}
	return out, open
}

// classWrapped are the decorators the framework's class wrappers put around class n: @method_decorator(login_required, name="dispatch").
func (c *wrapper) classWrapped(n uint32, fw fronts.Framework) []front {
	if c.around == nil {
		c.around, c.decorated = map[uint32][]written{}, map[uint32][]written{}
		for _, f := range c.gr.fns {
			if f == nil || f.absent {
				continue
			}
			b := f.b
			for i, k := range b.Ops.Kind {
				if k != model.OpCall {
					continue
				}
				args := callArgs(b, model.OpIx(i))
				if len(args) != 1 {
					continue
				}
				for _, v := range valuesIn(b, model.OpIx(b.Ops.A[i])) {
					if b.Ops.Kind[v] != model.OpCall {
						continue
					}
					sym := calledSym(b, v)
					if name, _ := c.dotted(f, args[0]); sym != model.NoSym && name != "" {
						if m, _, ok := c.classNamed(name); ok {
							c.decorated[m] = append(c.decorated[m], written{f, v})
						}
					}
					if !slices.ContainsFunc(fw.ClassWrappers, func(w fronts.Callee) bool {
						return lastName(b, sym) == w.Name && strings.TrimPrefix(symPkg(b, sym), "py:") == w.Pkg
					}) {
						continue
					}
					for _, x := range valuesIn(b, args[0]) {
						name, _ := c.dotted(f, x)
						if m, _, ok := c.classNamed(name); ok {
							c.around[m] = append(c.around[m], written{f, v})
						}
					}
				}
			}
		}
	}
	var out []front
	for _, w := range c.around[n] {
		b := w.f.b
		args := callArgs(b, w.op)
		if len(args) == 0 {
			continue
		}
		at := c.place(w.f.value(uint32(w.op)))
		es, _ := c.elements(w.f, model.Operand(args[0]), true, 0)
		if len(es) == 0 {
			name, _ := c.dotted(w.f, args[0])
			es = []element{{name, at, true}}
		}
		for _, e := range es {
			out = append(out, c.frontsOf(e, nil, fw)...)
		}
	}
	return out
}

// callsAround are the calls that made what the name read at op x of f stands for of the function or class of that name, the outermost
// first (a decorator is one: b = login_required(b)).
func (c *wrapper) callsAround(f *fnInfo, x model.OpIx) []written {
	gr := c.gr
	type value struct {
		written
		named bool
	}
	todo := []value{{written{f, x}, false}}
	var out []written
	seen := map[uint32]bool{}
	for len(todo) > 0 {
		v := todo[0]
		todo = todo[1:]
		b := v.f.b
		for _, y := range valuesIn(b, v.op) {
			n := v.f.value(uint32(y))
			if seen[n] {
				continue
			}
			seen[n] = true
			gr.Stats.WrapWork.Add(1)
			switch k := b.Ops.Kind[y]; {
			case k == model.OpGlobalRead || k == model.OpAddrGlobal:
				ds := gr.readDecls(n)
				if k == model.OpAddrGlobal && len(ds) == 0 {
					continue
				}
				for _, d := range ds {
					gr.Rev.Edges(d, graphaccess.FamLink, func(e uint32) {
						if !declWriteKinds[gr.Rev.Kind[e]] {
							return
						}
						if s, ok := gr.storedOperand(gr.Rev.To[e]); ok {
							if g, i, ok := gr.opOf(s); ok {
								todo = append(todo, value{written{g, model.OpIx(i)}, true})
							}
						}
					})
				}
			case k == model.OpCall && v.named:
				args := callArgs(b, y)
				if len(args) != 1 {
					continue // no decorator's application
				}
				for _, a := range valuesIn(b, args[0]) {
					if ak := b.Ops.Kind[a]; ak == model.OpFuncRef || ak == model.OpClosure || ak == model.OpCall || ak == model.OpAddrGlobal || ak == model.OpGlobalRead || ak == model.OpOpaqueValue {
						out = append(out, written{v.f, y})
						todo = append(todo, value{written{v.f, args[0]}, true})
						break
					}
				}
			}
		}
	}
	return out
}

// objectsAround are the objects around the handler of route x where it is given as one: Route(path, endpoint=RequireAuth(app)).
func (c *wrapper) objectsAround(x uint32, fw fronts.Framework) (out []front) {
	if fw.Object == "" {
		return nil
	}
	aw, i, _ := c.row(x)
	f := c.gr.fns[c.w.Fn[x]]
	b := f.b
	v, ok := operandAt(b, aw.HandlerOp[i], aw.HandlerSlot[i])
	if !ok {
		return nil
	}
	seen := map[model.OpIx]bool{}
	for todo := valuesIn(b, v); len(todo) > 0; {
		y := todo[0]
		todo = todo[1:]
		if seen[y] || b.Ops.Kind[y] != model.OpConstructObject {
			continue
		}
		seen[y] = true
		n, is := c.classTyped(f, y)
		if !is {
			continue
		}
		h, is := c.methodOf(n, fw.Object)
		if !is || c.gr.fns[h] == nil || c.gr.fns[h].absent {
			continue
		}
		if pass, _, _ := c.passing(c.gr.fns[h], fw); len(pass) == 0 {
			continue // the object is the handler
		}
		out = append(out, front{fn: h, at: c.place(f.value(uint32(y))), v: c.refuses(h, fw, fronts.Next)})
		for i, k := range b.Ops.Kind { // what it was made with
			if k == model.OpCall && b.Ops.B[i] == model.Operand(y) && lastName(b, calledSym(b, model.OpIx(i))) == "__init__" {
				for _, a := range callArgs(b, model.OpIx(i)) {
					todo = append(todo, valuesIn(b, a)...)
				}
			}
		}
	}
	return out
}

// madeElsewhere are the functions around the handler of route x that another place put there: views.py has @login_required, urls.py
// names views.b.
func (c *wrapper) madeElsewhere(x uint32, fw fronts.Framework) (out []front, open []string) {
	c.gr.Fwd.Edges(c.node[x], FamHandlerOperand, func(e uint32) {
		f, i, ok := c.gr.opOf(c.gr.Fwd.To[e])
		if !ok {
			return
		}
		for _, call := range c.callsAround(f, model.OpIx(i)) {
			b := call.f.b
			at := c.place(call.f.value(uint32(call.op)))
			s := calledSym(b, call.op)
			if s != model.NoSym {
				out = append(out, c.frontsOf(element{libraryName(symPkg(b, s), symRecv(b, s), nameOfSym(b, s)), at, true}, nil, fw)...)
				continue
			}
			named := false
			for _, v := range valuesIn(b, model.OpIx(b.Ops.A[call.op])) { // a decorator with arguments: permission_classes([A])(b)
				if b.Ops.Kind[v] == model.OpGlobalRead {
					d, _ := c.dotted(call.f, v)
					out, named = append(out, c.frontsOf(element{d, at, true}, nil, fw)...), true
				}
				if b.Ops.Kind[v] != model.OpCall {
					continue
				}
				t := calledSym(b, v)
				pkg, name := strings.TrimPrefix(symPkg(b, t), "py:"), nameOfSym(b, t)
				at := c.place(call.f.value(uint32(v)))
				named = true
				listing := false
				for _, d := range fw.Decorators {
					if d.Callee.Name != name || pkg != d.Callee.Pkg && !strings.HasPrefix(pkg, d.Callee.Pkg+".") {
						continue
					}
					listing = true
					if args := callArgs(b, v); len(args) > 0 {
						es, all := c.elements(call.f, model.Operand(args[0]), true, 0)
						if !all {
							open = append(open, at+": "+name+" is given what is not read")
						}
						for _, e := range es {
							out = append(out, c.frontsOf(e, d.Methods, fw)...)
						}
					}
				}
				if !listing {
					out = append(out, c.frontsOf(element{libraryName(symPkg(b, t), symRecv(b, t), name), at, true}, nil, fw)...)
				}
			}
			if !named {
				open = append(open, at+": the handler is what a function called there made of another; it runs first, and what it checks is not listed")
			}
		}
	})
	return out, open
}

// optionFronts are what the options object of route x names to run before its handler ({ preHandler: f }).
func (c *wrapper) optionFronts(x uint32, fw fronts.Framework) (out []front, open []string) {
	if len(fw.OptionHooks) == 0 {
		return nil, nil
	}
	f, op := c.opOfItem(x)
	r := &ownReader{Graph: c.gr, left: ownWork}
	o := r.ownObject(f, op)
	if o.f == nil {
		return nil, nil
	}
	at := c.place(c.node[x])
	r.eachMember(o, 0, func(name string, v ownPlace) {
		if name == spreadMember {
			open = append(open, at+": an object that is not read is spread into the options; it may name a hook")
			return
		}
		if !slices.Contains(fw.OptionHooks, name) {
			return
		}
		vs := []ownPlace{v}
		if s := r.ownSource(v, 0); s.f != nil && s.f.b.Ops.Kind[s.x] == model.OpConstructCollection {
			vs = nil
			for i := range s.f.b.Ops.Kind {
				if w, ok := s.f.b.AsElemWrite(model.OpIx(i)); ok && s.f.b.Ops.A[i] == model.Operand(s.x) {
					vs = append(vs, s.at(model.OpIx(w.Value())))
				}
			}
		}
		for _, v := range vs {
			h, ok := r.functionValue(v, 0)
			if ok && h != model.NoIndex && !c.gr.libraryNode(h) {
				out = append(out, front{fn: h, at: at, v: c.refuses(h, fw, fw.Use)})
				continue
			}
			open = append(open, at+": "+name+" names what is not read")
		}
	})
	return out, open
}

// operandAt is the value operand slot of op names.
func operandAt(b *model.Body, op model.OpIx, slot uint32) (model.OpIx, bool) {
	if b.Ops.Kind[op] != model.OpCall {
		return model.OpIx(model.NoOperand), false
	}
	v, ok := b.CallOperand(op, slot)
	return model.OpIx(v), ok && v != model.NoOperand && int(v) < len(b.Ops.Kind)
}
