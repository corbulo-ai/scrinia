package link

import (
	"encoding/binary"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Fallback nodes: an indirect call's row names its fallback node, the open marker of
// the values that could arrive when its callee value's flow breaks, by the identity the call states of them. The
// node stores the rule, never the values: its basis, and the value-posting keys the basis reads (fallbackPostings,
// model.FallbackReads). The values are the callables posted under those keys, published once per generation as its
// value sets (the merged value postings); a reader that wants them asks for them. In Go no value converts between
// signatures: the node of the callee value's underlying signature reads the signature key. In a language of
// model.UnitArityCalls a call runs its callee whatever number of arguments it passes (JavaScript, and TypeScript
// as it runs: a parameter with no argument is undefined, an argument with no parameter is dropped), and nothing
// checked the call against a declaration (its callee is not resolved): the argument count selects no value. The
// node of the call's argument count n reads the one key every value taken in such a language is posted under; a
// call of a member read by name from a value of no established type (x.onDone(r)) states the member name besides:
// the node of the name and n reads that same key (a member's value is not only a callable written to it as its own
// creation: one read through a binding, a parameter or a call result reaches it as well, and code outside the
// repository may store any value the repository lets escape under any name, so the name narrows the methods only,
// never the values) and the method posting key of the name (the methods of that name, posted by their name). The
// node is never followed; a break names it. A node's size is the same whatever its call passes: a repository with
// thousands of member names and tens of thousands of function values stores each value once, in its set, never once
// per node.

// fallbackReq is what a fallback node is asked for: its basis, for an arity basis the call's argument count, for a
// name-arity basis the member's name besides.
type fallbackReq struct {
	basis model.FallbackBasis
	arity uint32
	name  string
}

// fallback links indirect call op i of body f: one Open row to its fallback node. Which values the
// call calls is derive across's (inside the function) and the query's (across functions).
func (l *linker) fallback(f *fn, i int, aux uint32) {
	key, req := fallbackOf(f, i)
	l.fallbackRow(f, i, key, req, aux)
}

// namedMethodCall links method call op i of body f, in a unit whose surface types no such receiver (unsurfaced),
// whose receiver has no established type, so the call names the method only: its row is the fallback node of the
// method's name (the methods of that name are posted by it, scanUnit), as a member call of a language of
// model.UnitArityCalls. Every repository method of the name is a candidate (whatever its parameters: the node
// narrows by name only), so their caller sets are open there, never closed with this call left out.
func (l *linker) namedMethodCall(f *fn, i int, name string, aux uint32) {
	n := f.body.Ops.Extra[i].N
	l.fallbackRow(f, i, nameArityKey(name, n), fallbackReq{basis: model.FallbackNameArity, arity: n, name: name}, aux)
}

// fallbackRow is call op i of body f's one Open row to fallback node key, asked for by req.
func (l *linker) fallbackRow(f *fn, i int, key model.KeyHash, req fallbackReq, aux uint32) {
	l.fallbacks[key] = req
	l.counts.Add(run.CountIndirectCallSites, "", 1)
	l.add(edge{kind: model.EdgeKFallback, src: self(f, uint32(i)), dst: model.FullRef{Unit: l.unitRow(unitID{kind: model.LinkUnitFallback}), Key: key},
		aux: aux, prov: open, reason: model.ReasonOpenDispatch})
}

// fallbackOf is the key and request of indirect call op i of body f's fallback node: the node of its callee value's
// signature, or in a language of model.UnitArityCalls of the number of arguments it passes (a range over a
// function passes one, the yield function; a call with a spread argument any number: model.ArityAny), with the
// member's name when the callee value is a member read by name from a value of no established type.
func fallbackOf(f *fn, i int) (model.KeyHash, fallbackReq) {
	o := &f.body.Ops
	if f.frag.Header.Semantics&model.UnitArityCalls != 0 {
		n := uint32(1)
		if o.Kind[i] == model.OpCall {
			n = o.Extra[i].N
			if o.Flags[i]&model.OpSpread != 0 || hasSpread(f.body, model.OpIx(i)) {
				n = model.ArityAny // a spread argument passes however many elements its sequence holds
			}
		}
		if name, ok := untypedMember(f, o.A[i]); ok {
			return nameArityKey(name, n), fallbackReq{basis: model.FallbackNameArity, arity: n, name: name}
		}
		return arityKey(n), fallbackReq{basis: model.FallbackArity, arity: n}
	}
	return f.tab.sigKey(o.Type[o.A[i]]), fallbackReq{basis: model.FallbackSignature}
}

// valuePostings are the keys a callable value of type ix taken in body f is posted under for the fallback nodes: its
// signature key, or in a language of model.UnitArityCalls the one key of the values taken (takenPosting).
func valuePostings(f *fn, ix model.TypeIx) []model.KeyHash {
	if f.frag.Header.Semantics&model.UnitArityCalls != 0 {
		return []model.KeyHash{takenPosting()}
	}
	return []model.KeyHash{f.tab.Key(ix)}
}

// untypedMember is the name of the member callee value c of body f reads, when c is a member read by name from a
// value of no established type: a field read whose symbol has no declaring type.
func untypedMember(f *fn, c model.Operand) (string, bool) {
	o := &f.body.Ops
	if c == model.NoOperand || int(c) >= len(o.Kind) || o.Kind[c] != model.OpFieldRead {
		return "", false
	}
	s := f.tab.sym(model.SymIx(o.B[c]))
	return s.name, s.kind == model.SymField && s.pkg == "" && s.recv == "" && s.name != ""
}

// nameArityKey is the key of the fallback node of calls of a member named name passing n arguments.
func nameArityKey(name string, n uint32) model.KeyHash {
	return digest([]byte("fallback name-arity"), []byte(name), binary.LittleEndian.AppendUint32(nil, n))
}

// namedMethodPosting is the key a method named name is posted under in a language of model.UnitArityCalls.
func namedMethodPosting(name string) model.KeyHash {
	return digest([]byte("fallback named method posting"), []byte(name))
}

// arityKey is the key of the fallback node of calls passing n arguments.
func arityKey(n uint32) model.KeyHash {
	return digest([]byte("fallback arity"), binary.LittleEndian.AppendUint32(nil, n))
}

// takenPosting is the key every callable value taken in a language of model.UnitArityCalls is posted under.
func takenPosting() model.KeyHash {
	return digest([]byte("fallback value taken posting"))
}

// fallbackPosting is a posting key a fallback node reads its values from, and whether its values are methods posted
// by their declared name (model.FallbackReads.Methods).
type fallbackPosting struct {
	key     model.KeyHash
	methods bool
}

// fallbackPostings are the posting keys a fallback node reads its values from, the one statement of the selecting
// rule (the nodes unit stores them on the node, the calls step joins the method postings against them): for a
// signature basis the node's own key; for an arity basis the key of the values taken, whatever the call's argument
// count (a call runs a callee declaring more parameters than it passes arguments, and one declaring fewer); for
// basis name-arity that key, then the method key of the name.
func fallbackPostings(key model.KeyHash, req fallbackReq) []fallbackPosting {
	switch req.basis {
	case model.FallbackArity:
		return []fallbackPosting{{key: takenPosting()}}
	case model.FallbackNameArity:
		return []fallbackPosting{{key: takenPosting()}, {key: namedMethodPosting(req.name), methods: true}}
	case model.FallbackInvalid, model.FallbackSignature:
	}
	return []fallbackPosting{{key: key}}
}

// hasSpread reports whether call op c of body b has a spread argument (a CallArgs row of form ArgSpread; the rows
// are sorted by op).
func hasSpread(b *model.Body, c model.OpIx) bool {
	ca := &b.CallArgs
	for r := sort.Search(len(ca.Op), func(r int) bool { return ca.Op[r] >= c }); r < len(ca.Op) && ca.Op[r] == c; r++ {
		if ca.Form[r] == model.ArgSpread {
			return true
		}
	}
	return false
}

// postValue appends a ScanValues row per key: callable s posted under it, as a method by its name (method) or a
// value taken.
func postValue(sc *model.LinkScan, in *model.Interner, s sym, method bool, keys ...model.KeyHash) {
	v := &sc.Values
	var m uint8
	if method {
		m = 1
	}
	for _, key := range keys {
		v.Sig, v.Pkg = append(v.Sig, key), append(v.Pkg, in.Intern(s.pkg))
		v.Recv, v.Name, v.Ord = append(v.Recv, in.Intern(s.recv)), append(v.Name, in.Intern(s.name)), append(v.Ord, s.ord)
		v.Method = append(v.Method, m)
	}
}

// valueSym is the symbol of creation op i of body f as the export rows name what it makes: a closure under the
// top-level callable enclosing f (closureOwner: a closure's own symbol may name its binding, as a TypeScript class
// field's arrow names the field), names the unit's callables by (file, declaration).
func valueSym(f *fn, i uint32, names map[[2]uint32]string) sym {
	s := f.tab.sym(model.SymIx(f.body.Ops.A[i]))
	if f.body.Ops.Kind[i] == model.OpClosure {
		s.recv = names[[2]uint32{f.file, uint32(topCallable(&f.frag.Decls, f.decl))}]
	}
	return s
}
