package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The objects of the program's classes that reach code outside the repository. That code may call a method of such an object, and no row
// states the call: a filter given to a logger, a handler given to a server. So the callers of the methods are not all named.
// It holds of every class, also one of which no method is a dispatch candidate: its objects are one creation, of
// which only the class is known (classObject). A class handed over itself counts as an object of it: that code may make one. Only
// the languages whose calls find a method by its name are asked (model.SubtypesByShape). In another, code that does not know the class
// calls what its own types declare, and link opens the methods that override those.

// vfClasses are the program's classes, by the declaration the supertype chains name.
type vfClasses struct {
	methods map[model.KeyHash][]uint32 // declaration → the callables it declares
	some    map[model.KeyHash]bool     // declaration → hasMethods
	private map[model.KeyHash]bool     // the declarations that are private, with all their methods
	object  map[model.KeyHash]uint32   // declaration → the one creation its objects are
	itself  map[model.KeyHash]uint32   // declaration → the one creation the class itself is, as a value
	of      map[uint32][]model.KeyHash // creation → the classes with methods it is an object of
	handed  map[vfHanded]model.Reason  // declaration → why an object of it reached outside code
}

// vfHanded is a class of which an object is handed out, or the class itself.
type vfHanded struct {
	class  model.KeyHash
	itself bool
}

// loadClasses reads which class declares which callable.
func (vf *valueFlow) loadClasses() {
	cs := &vf.classes
	*cs = vfClasses{some: map[model.KeyHash]bool{}, private: map[model.KeyHash]bool{}, methods: map[model.KeyHash][]uint32{}, object: map[model.KeyHash]uint32{}, itself: map[model.KeyHash]uint32{}, of: map[uint32][]model.KeyHash{}, handed: map[vfHanded]model.Reason{}}
	for k, n := range vf.gr.Decls {
		if vf.gr.visibility[n] == model.VisibilityPrivate {
			cs.private[k.Key] = true
		}
	}
	for c, f := range vf.gr.fns {
		if f == nil || f.absent || vf.gr.isSynthetic(uint32(c)) || vf.gr.madeByIndex[uint32(c)] { // no method that code could name
			continue
		}
		if l, known := vf.gr.languageOf(uint32(c)); !known || vf.gr.langProfiles[l].Subtypes != model.SubtypesByShape {
			continue
		}
		owners := vf.chains.ownerOf[vf.gr.cl.Nodes.Key[c]]
		if len(owners) == 0 && f.recv != model.NoIndex { // no row names the class: its receiver's type does
			var keys *model.TypeKeys
			if t, ok := viewKey(f.b, &keys, f.b.Ops.Type[f.recv]); ok {
				if d, ok := vf.chains.declOf[t]; ok {
					owners = []model.KeyHash{d}
				}
			}
		}
		for _, o := range owners {
			cs.methods[o] = append(cs.methods[o], uint32(c))
			if vf.gr.visibility[uint32(c)] != model.VisibilityPrivate {
				delete(cs.private, o)
			}
		}
	}
}

// classOfType is the class of the program with methods, its own or those of a class above it, that type t is.
func (vf *valueFlow) classOfType(t model.KeyHash) (model.KeyHash, bool) {
	d, ok := vf.chains.declOf[t]
	return d, ok && vf.hasMethods(d)
}

func (vf *valueFlow) hasMethods(d model.KeyHash) bool {
	has, decided := vf.classes.some[d]
	if !decided {
		has = vf.chains.reachesAny(d, func(x model.KeyHash) bool { return len(vf.classes.methods[x]) > 0 })
		vf.classes.some[d] = has
	}
	return has
}

// classObject is the creation that stands for every object of class d, one no dispatch candidate is stored for; n makes one.
func (vf *valueFlow) classObject(n uint32, d model.KeyHash) uint32 {
	return vf.standFor(vf.classes.object, n, d)
}

// standFor is the creation that stands for class d in of, its objects or itself: n where there is none yet.
func (vf *valueFlow) standFor(of map[model.KeyHash]uint32, n uint32, d model.KeyHash) uint32 {
	cs := &vf.classes
	if c, ok := of[d]; ok {
		return c
	}
	of[d] = n
	cs.of[n] = append(cs.of[n], d)
	vf.untyped[n] = true // everywhere else it is as vfOther
	vf.bytes += 96
	return n
}

// classAt records that creation n, told apart for another reason, is an object of type t.
func (vf *valueFlow) classAt(n uint32, t model.KeyHash) {
	if d, ok := vf.classOfType(t); ok && !slices.Contains(vf.classes.of[n], d) {
		vf.classes.of[n] = append(vf.classes.of[n], d)
		vf.bytes += 48
	}
}

// namedClass is the class that op i of f is as a value, where the language's package names it so (Opaques.Sym).
func (vf *valueFlow) namedClass(f *fnInfo, i uint32) (model.KeyHash, bool) {
	o, q := &f.b.Ops, &f.b.Opaques
	if a := o.A[i]; o.Kind[i] == model.OpOpaqueValue && int(a) < len(q.Sym) && q.Sym[a] != model.NoSym {
		d := symbolKey(f.b, q.Sym[a])
		return d, vf.hasMethods(d)
	}
	return model.KeyHash{}, false
}

// standsForClass reports whether creation c is the one of a class: no node of the record.
func (vf *valueFlow) standsForClass(c uint32) bool {
	ts := vf.classes.of[c]
	if len(ts) == 0 {
		return false
	}
	o, made := vf.classes.object[ts[0]]
	i, named := vf.classes.itself[ts[0]]
	return made && o == c || named && i == c
}

// bareCreation reports whether call op i of f, which has no callee, calls a method on an object made for it, of a class whose bases are all
// of the program: none of them has the method (a constructor that nobody wrote), so no code runs on the object there.
func (vf *valueFlow) bareCreation(f *fnInfo, i uint32) bool {
	o := &f.b.Ops
	ref, r := o.A[i], o.B[i]
	if o.Kind[i] != model.OpCall || ref == model.NoOperand || r == model.NoOperand || int(ref) >= len(o.Kind) || int(r) >= len(o.Kind) ||
		o.Kind[r] != model.OpConstructObject || o.Kind[ref] != model.OpFuncRef || model.FuncRefForm(o.Sub[ref]) != model.FuncRefMethod {
		return false
	}
	var keys *model.TypeKeys
	t, ok := viewKey(f.b, &keys, f.b.Ops.Type[r])
	if !ok {
		return false
	}
	d, ok := vf.chains.declOf[t]
	return ok && !vf.chains.open(d)
}

// own reports whether method m of class x is the class's own by what its declaration states: code outside does not call it by its name. Where
// the class and all its methods are private, that m is may say no more than where it stands (a module that is private), so it is not known to be.
// One for the types derived from it alone is called by a base too, so not where a base is a library's.
func (vf *valueFlow) own(m uint32, x model.KeyHash) bool {
	v := vf.gr.visibility[m]
	return v == model.VisibilityInternal && !vf.chains.open(x) || v == model.VisibilityPrivate && !vf.classes.private[x]
}

// handOutOf hands out the classes creation c is an object of, or is itself. A class that is only kept where the run does not follow it, as
// each is that a name is bound to, is not handed out by it.
func (vf *valueFlow) handOutOf(c uint32, why model.Reason) {
	if c >= vfHeld {
		return // no node, and no class is known of it
	}
	k := vf.gr.Op[c]
	itself := k == model.OpFuncRef || k == model.OpOpaqueValue
	if why == model.ReasonNoPointsTo && itself {
		return
	}
	for _, t := range vf.types[c] {
		if d, ok := vf.classOfType(t); ok {
			vf.handOut(d, itself, why)
		}
	}
	for _, d := range vf.classes.of[c] {
		vf.handOut(d, itself, why)
	}
}

// handOut opens the methods that outside code can call on an object of class d, which reached it for why: of each name the first its chain
// of bases declares. A constructor runs only where the class itself is handed out.
func (vf *valueFlow) handOut(d model.KeyHash, itself bool, why model.Reason) {
	k := vfHanded{d, itself}
	if was, done := vf.classes.handed[k]; done && !reasonBefore(why, was) {
		return
	}
	vf.classes.handed[k] = why
	named := map[string]bool{}
	vf.chains.reachesAny(d, func(x model.KeyHash) bool {
		for _, m := range vf.classes.methods[x] {
			if named[methodName(vf.gr.keys[m])] || vf.own(m, x) || !itself && vf.gr.kindOf(m) == model.CallableConstructor {
				continue
			}
			vf.openCallable(m, why)
		}
		for _, m := range vf.classes.methods[x] { // after the class: one name may be declared more than once in it (a getter and a setter)
			named[methodName(vf.gr.keys[m])] = true
		}
		return false
	})
}

// handOutMethods opens the methods of names alone of the object in operand slot of call op i of f, for why, where the object can only be one
// that f makes there or before, of a class of the program: what the callee calls on it is said by its declaration. false where it is not so.
func (vf *valueFlow) handOutMethods(f *fnInfo, i, slot uint32, names []string, why model.Reason) bool {
	if f.x == nil {
		return false
	}
	set, ok := cellbind.OriginSet(f.x, i, slot)
	if !ok || f.x.Sets.Reason[set] != model.ReasonInvalid {
		return false
	}
	var classes []model.KeyHash
	for _, m := range cellbind.Members(f.x, set) {
		op := f.x.Objects.Op[m]
		if cellbind.Foreign(f.x, m) || int(op) >= len(f.b.Ops.Kind) || f.b.Ops.Kind[op] != model.OpConstructObject {
			return false
		}
		d, ok := vf.classOf(f.b, f.b.Ops.Type[op])
		if !ok {
			return false
		}
		classes = append(classes, d)
	}
	for _, d := range classes {
		found := map[string]bool{}
		vf.chains.reachesAny(d, func(x model.KeyHash) bool {
			for _, m := range vf.classes.methods[x] {
				if n := methodName(vf.gr.keys[m]); slices.Contains(names, n) && !found[n] {
					vf.openCallable(m, why)
				}
			}
			for _, m := range vf.classes.methods[x] { // after the class, as handOut has it
				found[methodName(vf.gr.keys[m])] = true
			}
			return false
		})
	}
	return len(classes) > 0
}

// classOf is the class that a value of type t is an object of, or is itself.
func (vf *valueFlow) classOf(b *model.Body, t model.TypeIx) (model.KeyHash, bool) {
	for steps := 0; int(t) < len(b.Types.Kind) && steps < len(b.Types.Kind); steps++ {
		if k := b.Types.Kind[t]; k != model.TypePointer && k != model.TypeMeta {
			break
		}
		t = b.Types.Elem[t]
	}
	var keys *model.TypeKeys
	if k, ok := viewKey(b, &keys, t); ok {
		return vf.classOfType(k)
	}
	return model.KeyHash{}, false
}

// itself reports whether a value of type t is a class, not an object of one.
func (vf *valueFlow) itself(b *model.Body, t model.TypeIx) bool {
	return int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypeMeta
}

// handOutStated hands out value v of f by its stated type, for why: where the value comes from may not be known.
func (vf *valueFlow) handOutStated(f *fnInfo, v uint32, why model.Reason) {
	if d, ok := vf.classOf(f.b, f.b.Ops.Type[v]); ok {
		vf.handOut(d, vf.itself(f.b, f.b.Ops.Type[v]), why)
	}
}

// libraryField hands out what op i of f writes into a field of an object of a library's class: the library reads it.
func (vf *valueFlow) libraryField(f *fnInfo, i uint32) {
	o, ty := &f.b.Ops, &f.b.Types
	base, v := o.A[i], o.C[i]
	if base == model.NoOperand || v == model.NoOperand || int(base) >= len(o.Kind) || int(v) >= len(o.Kind) {
		return
	}
	t := o.Type[base]
	if int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		t = ty.Elem[t]
	}
	if int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed || ty.Sym[t] == model.NoSym || vf.gr.repoPkgs[model.PackageImportPath(symPkg(f.b, ty.Sym[t]))] {
		return
	}
	vf.into(vf.operand(f, i, 2), vf.escTo(model.ReasonOutsideCode))
	vf.handOutStated(f, uint32(v), model.ReasonOutsideCode)
}

// reachesAny reports whether declaration d or a base of it at any depth is one that is asks for, the nearest first.
func (ch *vfChains) reachesAny(d model.KeyHash, is func(model.KeyHash) bool) bool {
	seen := map[model.KeyHash]bool{d: true}
	for next := []model.KeyHash{d}; len(next) > 0; next = next[1:] {
		if is(next[0]) {
			return true
		}
		for _, b := range ch.bases[next[0]] {
			if !seen[b] {
				seen[b] = true
				next = append(next, b)
			}
		}
	}
	return false
}

// The texts of an open caller set for it.
const (
	wayHandedOut = "an object of its class, or the function itself, is given to code outside the repository, which may call it"
	wayKept      = "an object of its class, or the function itself, is kept where it is not followed (an element, a pointer's target): who takes it from there may call it"
)

// handedOut is the text for function c where its callers are not all named because of where an object of its class, or a value of it, goes:
// the reach run states that it escapes, and no other way in is stated. "" where that is not so.
func (gr *Graph) handedOut(c uint32) string {
	if !gr.Fn(c) || gr.fns[c].absent || gr.fns[c].recv == model.NoIndex || gr.reach == nil || int(c) >= len(gr.reach.Escapes) || gr.reach.Escapes[c] == 0 {
		return ""
	}
	l, known := gr.languageOf(c)
	if !known || gr.langProfiles[l].Subtypes != model.SubtypesByShape || gr.registeredFns[c] || gr.routeHandlers[c] || gr.cl.Nodes.Flags[c]&model.CallableOutside != 0 {
		return ""
	}
	if gr.reach.Why[c] == model.ReasonNoPointsTo {
		return wayKept
	}
	return wayHandedOut
}
