package memgraph

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/fronts"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What a program provides under a token for every route of an application (fronts.Token) is in front of the routes of the applications
// whose modules provide it, and of no other: an API and a maintenance server of one repository have each their own guard.

// appModule is a class made a module: what its decorator's options list.
type appModule struct {
	node        uint32
	controllers map[uint32]bool
	provides    map[callKey]bool // the objects its providers list holds, by where they are made
	imports     []uint32
	whole       bool // each list is read whole
}

// appRoot is a call that makes an application of a module; node NoIndex where the module is not known.
type appRoot struct{ node uint32 }

// modulesOf are the modules and applications framework fw's program declares.
func (c *wrapper) modulesOf(fw fronts.Framework) {
	if c.modules != nil {
		return
	}
	c.modules = map[uint32]*appModule{}
	c.readGlobalWrites()
	is := func(b *model.Body, s model.SymIx, w fronts.Callee) bool {
		return lastName(b, s) == w.Name && strings.HasPrefix(symPkg(b, s), w.Pkg)
	}
	for _, f := range c.gr.fns {
		if f == nil || f.absent || c.gr.libraryNode(c.idOf(f)) {
			continue
		}
		b := f.b
		for i, k := range b.Ops.Kind {
			if k != model.OpCall {
				continue
			}
			op := model.OpIx(i)
			args := callArgs(b, op)
			if len(args) == 0 {
				continue
			}
			if is(b, calledSym(b, op), fw.Modules.Makes) {
				root := appRoot{model.NoIndex}
				if name, _ := c.dotted(f, args[0]); name != "" {
					if n, _, ok := c.classNamed(name); ok {
						root.node = n
					}
				}
				if !slices.Contains(c.roots, root) {
					c.roots = append(c.roots, root)
				}
				continue
			}
			for _, d := range valuesIn(b, model.OpIx(b.Ops.A[i])) { // Module({…})(Class)
				if b.Ops.Kind[d] != model.OpCall || !is(b, calledSym(b, d), fw.Modules.Declares) {
					continue
				}
				name, _ := c.dotted(f, args[0])
				if n, _, ok := c.classNamed(name); ok {
					c.modules[n] = c.moduleAt(f, n, d, fw)
				}
			}
		}
	}
}

// readGlobalWrites holds the writes of every global of the program.
func (c *wrapper) readGlobalWrites() { c.globalWrites = c.pass.writes }

// moduleAt is module n, declared by call d of f.
func (c *wrapper) moduleAt(f *fnInfo, n uint32, d model.OpIx, fw fronts.Framework) *appModule {
	m := &appModule{node: n, controllers: map[uint32]bool{}, provides: map[callKey]bool{}, whole: true}
	args := callArgs(f.b, d)
	if len(args) == 0 {
		return m
	}
	r := &ownReader{Graph: c.gr, left: ownWork}
	o := r.ownSource(ownPlace{f: f, x: args[0]}, 0)
	if o.f == nil || o.f.b.Ops.Kind[o.x] != model.OpConstructObject {
		m.whole = false
		return m
	}
	r.eachMember(o, 0, func(name string, v ownPlace) {
		if name == spreadMember {
			m.whole = false
			return
		}
		if name != fw.Modules.Controllers && name != fw.Modules.Providers && name != fw.Modules.Imports {
			return
		}
		vs, whole := c.listed(v, 0)
		m.whole = m.whole && whole
		for _, v := range vs {
			if name == fw.Modules.Providers {
				m.provides[callKey{c.idOf(v.f), v.x}] = true
				continue
			}
			x := v.x
			b := v.f.b
			if b.Ops.Kind[x] == model.OpCall { // Other.forRoot({…}): the module Other, and what the call adds
				m.whole = false
				if recv := b.Ops.B[x]; recv != model.NoOperand && int(recv) < len(b.Ops.Kind) {
					x = model.OpIx(recv)
				}
			}
			id, _ := c.dotted(v.f, x)
			cl, _, ok := c.classNamed(id)
			switch {
			case !ok && !strings.HasPrefix(id, "npm:") || ok && isLibraryClass(c.typeIdentOf(cl)):
				m.whole = m.whole && ok // a library's module: what it provides is the library's
			case ok && name == fw.Modules.Controllers:
				m.controllers[cl] = true
			case ok:
				m.imports = append(m.imports, cl)
			}
		}
	})
	return m
}

// listed are the elements of list v: written out, spread from another, or the value of a global; whole false when some are not read.
func (c *wrapper) listed(v ownPlace, depth int) (out []ownPlace, whole bool) {
	if v.f == nil || depth > ownDepth {
		return nil, false
	}
	whole = true
	b := v.f.b
	more := func(o model.Operand) {
		es, all := c.listed(v.at(model.OpIx(o)), depth+1)
		out, whole = append(out, es...), whole && all
	}
	for _, x := range valuesIn(b, v.x) {
		c.gr.Stats.WrapWork.Add(1)
		switch k := b.Ops.Kind[x]; {
		case k == model.OpConstructCollection:
			for i, k := range b.Ops.Kind {
				if k == model.OpCopyElems && b.Ops.A[i] == model.Operand(x) {
					more(b.Ops.B[i])
					continue
				}
				w, ok := b.AsElemWrite(model.OpIx(i))
				if !ok || b.Ops.A[i] != model.Operand(x) {
					continue
				}
				for _, e := range valuesIn(b, model.OpIx(w.Value())) {
					if b.Ops.Kind[e] == model.OpIterElem { // […list]
						if n := b.Ops.A[e]; int(n) < len(b.Ops.Kind) && b.Ops.Kind[n] == model.OpIterNext {
							more(b.Ops.A[n])
							continue
						}
					}
					out = append(out, v.at(e))
				}
			}
		case k == model.OpGlobalRead:
			s := model.SymIx(b.Ops.A[x])
			ws := c.globalWrites[symPkg(b, s)+"."+nameOfSym(b, s)]
			whole = whole && len(ws) == 1
			for _, w := range ws {
				es, all := c.listed(ownPlace{f: w.f, x: model.OpIx(w.f.b.Ops.B[w.op])}, depth+1)
				out, whole = append(out, es...), whole && all
			}
		default:
			whole = false
		}
	}
	return out, whole
}

// reached are the modules application root r holds, whole when each was read.
func (c *wrapper) reached(r appRoot) (in map[uint32]bool, whole bool) {
	in, whole = map[uint32]bool{}, true
	for todo := []uint32{r.node}; len(todo) > 0; {
		n := todo[0]
		todo = todo[1:]
		if in[n] {
			continue
		}
		in[n] = true
		m := c.modules[n]
		if m == nil {
			whole = false
			continue
		}
		whole = whole && m.whole
		todo = append(todo, m.imports...)
	}
	return in, whole
}

// providedBy reports whether an application that serves class n has object o among its providers: always, and, where not always,
// whether one may.
func (c *wrapper) providedBy(n uint32, o callKey) (always, may bool) {
	serving, providing := map[uint32]bool{}, map[uint32]bool{}
	for k, m := range c.modules {
		if m.controllers[n] {
			serving[k] = true
		}
		if m.provides[o] {
			providing[k] = true
		}
	}
	has := func(in, of map[uint32]bool) bool {
		for k := range of {
			if in[k] {
				return true
			}
		}
		return false
	}
	apps, with, unsure := 0, 0, len(c.roots) == 0 || len(serving) == 0 || len(providing) == 0
	for _, r := range c.roots {
		in, whole := c.reached(r)
		unsure = unsure || !whole && !(has(in, serving) && has(in, providing))
		if has(in, serving) {
			apps++
			if has(in, providing) {
				with++
			}
		}
	}
	if apps > 0 && with == apps {
		return true, true
	}
	same := len(serving) > 0
	for k := range serving { // the module that has the class provides it
		same = same && providing[k]
	}
	return same, unsure || with > 0
}

// tokenUse is an object { provide: TOKEN, … } of the program: the object, and the class it provides, as front.
type tokenUse struct {
	o      callKey
	at     string
	fronts []front
}

// tokensOf are the objects the program writes token t into.
func (c *wrapper) tokensOf(fw fronts.Framework, t fronts.Token) []tokenUse {
	if us, ok := c.tokens[t.Name]; ok {
		return us
	}
	var out []tokenUse
	for _, f := range c.gr.fns {
		if f == nil || f.absent || c.gr.libraryNode(c.idOf(f)) {
			continue
		}
		b := f.b
		for i, k := range b.Ops.Kind {
			if k != model.OpFieldWrite {
				continue
			}
			c.gr.Stats.WrapWork.Add(1)
			w, ok := b.AsFieldWrite(model.OpIx(i))
			if !ok || int(w.Value()) >= len(b.Ops.Kind) || !slices.ContainsFunc(valuesIn(b, model.OpIx(w.Value())), func(v model.OpIx) bool {
				return b.Ops.Kind[v] == model.OpGlobalRead && lastName(b, model.SymIx(b.Ops.A[v])) == t.Name && strings.HasPrefix(symPkg(b, model.SymIx(b.Ops.A[v])), fw.Modules.Makes.Pkg)
			}) {
				continue
			}
			use := tokenUse{o: callKey{c.idOf(f), model.OpIx(w.Base())}, at: c.place(f.value(uint32(i)))}
			r := &ownReader{Graph: c.gr, left: ownWork}
			for _, m := range []string{"useClass", "useExisting", "useValue"} {
				v, has := r.ownMember(ownPlace{f: f, x: model.OpIx(w.Base())}, m, 0)
				if !has || v.f == nil {
					continue
				}
				name, _ := c.dotted(v.f, v.x)
				if n, _, is := c.classNamed(name); is {
					for _, m := range t.Methods {
						if h, ok := c.methodOf(n, m.Name); ok {
							use.fronts = append(use.fronts, front{fn: h, at: use.at, v: c.refuses(h, fw, m.Form)})
						}
					}
				}
				if len(use.fronts) == 0 && name != "" {
					use.fronts = append(use.fronts, c.libraryFront(name, use.at))
				}
			}
			out = append(out, use)
		}
	}
	c.tokens[t.Name] = out
	return out
}

// classServing is the class a method of serves route x: NoIndex where the program declares none.
func (c *wrapper) classServing(x uint32) uint32 {
	if c.classKey == nil {
		c.classKey = map[model.KeyHash]uint32{}
		for _, n := range c.gr.typeByKey {
			if n != noType {
				c.classKey[c.gr.declKey(n)] = n
			}
		}
	}
	if aw, i, ok := c.row(x); ok && aw.Type[i] != (model.KeyHash{}) {
		if n, ok := c.classKey[aw.Type[i]]; ok {
			return n
		}
	}
	for _, h := range c.handlersOf(x) {
		k := c.gr.keys[h]
		if n, ok := c.gr.typeByKey[k[:max(0, strings.LastIndexByte(k, '.'))]]; ok && n != noType {
			return n
		}
	}
	return model.NoIndex
}

// provided are what the application of route x provides under token t.
func (c *wrapper) provided(x uint32, fw fronts.Framework, t fronts.Token) (out []front, open []string) {
	uses := c.tokensOf(fw, t)
	if len(uses) == 0 {
		return nil, nil
	}
	c.modulesOf(fw)
	n := c.classServing(x)
	for _, u := range uses {
		always, may := c.providedBy(n, u.o)
		switch {
		case always && len(u.fronts) > 0:
			out = append(out, u.fronts...)
		case always || may:
			open = append(open, u.at+": what is provided under "+t.Name+" here runs in front of every route of the application that has it; whether that is the application of this route, or what it is, is not read")
		}
	}
	return out, open
}
