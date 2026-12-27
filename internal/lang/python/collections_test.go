package python

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// collectionRows are the rows of body b this file's facts are stated in, in op order: a fresh collection by form, an
// element store by form and the kind of the op it stores into, the copy of a mapping's entries, a removal by form
// and the kind of its collection, a library or repository call by its callee's key, a module variable's read or
// write by name, a merge, and every not-modelled record.
func collectionRows(b *model.Body) []string {
	var out []string
	sym := func(s model.SymIx) string {
		name := b.Strings.At(b.Syms.Name[s])
		if r := b.Syms.Recv[s]; r != model.NoStr {
			name = b.Strings.At(r) + "." + name
		}
		if p := b.Syms.Pkg[s]; p != model.NoStr {
			name = b.Strings.At(p) + "." + name
		}
		return name
	}
	notModelled := func(op model.OpIx) string { return "not modelled " + b.Ops.Kind[op].String() }
	rows := map[model.OpKind]func(op model.OpIx) string{
		model.OpConstructCollection: func(op model.OpIx) string {
			v, _ := b.AsConstructCollection(op)
			return "collection " + v.Sub().String()
		},
		model.OpElemWrite: func(op model.OpIx) string {
			v, _ := b.AsElemWrite(op)
			return fmt.Sprintf("store %s into=%s", v.Sub(), kindOf(b, v.Base()))
		},
		model.OpCopyElems: func(model.OpIx) string { return "copy entries" },
		model.OpInvalidate: func(op model.OpIx) string {
			v, _ := b.AsInvalidate(op)
			return fmt.Sprintf("remove %s from=%s key=%s", v.Sub(), kindOf(b, v.Collection()), kindOf(b, v.Key()))
		},
		model.OpCall: func(op model.OpIx) string {
			v, _ := b.AsCall(op)
			if f, ok := b.AsFuncRef(v.Callee()); ok {
				return "call " + sym(f.Target())
			}
			return ""
		},
		model.OpGlobalWrite: func(op model.OpIx) string {
			v, _ := b.AsGlobalWrite(op)
			return fmt.Sprintf("write %s value=%s", sym(v.Global()), kindOf(b, v.Value()))
		},
		model.OpGlobalRead: func(op model.OpIx) string {
			v, _ := b.AsGlobalRead(op)
			return "read " + sym(v.Global())
		},
		model.OpMerge:       func(model.OpIx) string { return "merge" },
		model.OpOpaqueStmt:  notModelled,
		model.OpOpaqueValue: notModelled,
		model.OpOpaqueCall:  notModelled,
	}
	for i, k := range b.Ops.Kind {
		if row, ok := rows[k]; ok {
			if r := row(model.OpIx(i)); r != "" {
				out = append(out, r)
			}
		}
	}
	return out
}

// TestDictDisplays: a dict display is a fresh map whose entries are stored in order under their keys, as x[k] = v
// stores one (ElemWrite StoreIndex: the read x[k] is ElemIndex); a ** entry copies the mapping's entries. Truths from
// the source.
func TestDictDisplays(t *testing.T) {
	b := bodyOf(t, "def f(src, more):\n    d = {\"a\": src, \"b\": 1}\n    e = {**more, \"c\": d}\n    return {}\n", "f")
	require.Equal(t, []string{
		"collection MapLiteral", "store Index into=ConstructCollection", "store Index into=ConstructCollection",
		"collection MapLiteral", "copy entries", "store Index into=ConstructCollection",
		"collection MapLiteral",
	}, collectionRows(b))
}

// TestDeleteTargets: del x[k] removes the key from the collection (Invalidate MapDelete), del x.a the member named a
// (Invalidate Member, the name a literal), a tuple of targets each in turn; del of a variable and of a slice stay not
// modelled. d has no established type, so each del d[k] is followed by the open call of d's __delitem__ (whichever
// class d is decides what runs: an OpaqueCall). Truths from the source.
func TestDeleteTargets(t *testing.T) {
	b := bodyOf(t, "def f(d, o, xs, k):\n    del d[k]\n    del o.attr\n    del d[1], o.other\n    del xs[1:2]\n    del k\n", "f")
	require.Equal(t, []string{
		"remove MapDelete from=Use key=Use", "not modelled OpaqueCall",
		"remove Member from=Use key=Literal",
		"remove MapDelete from=Use key=Literal", "not modelled OpaqueCall", "remove Member from=Use key=Literal",
		"not modelled OpaqueValue", "not modelled OpaqueStmt", // the slice, then the del of it
		"not modelled OpaqueStmt",
	}, collectionRows(b))
}

// TestParameterDefaults: a declared function's default is evaluated once where the def runs and stored into the
// module variable <function>.__defaults__.<parameter>; the body begins by binding the parameter to the call's
// argument or that variable's value (a merge after a branch the call decides: its condition is not modelled). A
// method's default is its class body's; a nested def's parameter binds the argument or a default not modelled.
// Truths from the source.
func TestParameterDefaults(t *testing.T) {
	src := "def add(item, acc=[], *, seen=set()):\n    acc.append(item)\n    seen.add(item)\n    return acc\n\n" +
		"class C:\n    def m(self, cache={}):\n        cache[1] = 2\n\n" +
		"def outer():\n    def inner(v=[]):\n        return v\n    return inner\n"
	require.Equal(t, []string{
		"collection ArrayLiteral", "write python/program.m.add.__defaults__.acc value=ConstructCollection",
		"call py:builtins.set", "write python/program.m.add.__defaults__.seen value=Call",
		"not modelled OpaqueValue", // the class object, which the index does not name
	}, collectionRows(bodyOf(t, src, "init:m")))
	require.Equal(t, []string{
		"not modelled OpaqueValue", // seen: a keyword-only parameter, bound by a call's keywords (not modelled)
		"not modelled OpaqueValue", "read python/program.m.add.__defaults__.acc", "merge",
		"not modelled OpaqueValue", "read python/program.m.add.__defaults__.seen", "merge",
		"call py:builtins.list.append", "call py:builtins.set.add",
	}, collectionRows(bodyOf(t, src, "add")))
	require.Equal(t, []string{
		"not modelled OpaqueValue", "read python/program.m.C.m.__defaults__.cache", "merge", "store Index into=Use",
	}, collectionRows(bodyOf(t, src, "C.m")))
	// a nested def's parameter holds the call's argument or a default the index does not state
	require.Equal(t, []string{"not modelled OpaqueValue", "not modelled OpaqueValue", "merge"}, collectionRows(bodyOf(t, src, "outer#0")))
	// a method's receiver with a default (pyrogram's decorators: def on_disconnect(self=None)) is the receiver, bound
	// by the call through an instance: its default is written where the def runs and read by no binding
	recv := "class C:\n    def m(self=None, x=[]):\n        return x\n"
	require.Equal(t, []string{
		"not modelled OpaqueValue", "read python/program.m.C.m.__defaults__.x", "merge",
	}, collectionRows(bodyOf(t, recv, "C.m")))
}

// TestContainerAnnotations: an annotation of a builtin container — bare or subscripted, builtin or typing's, under
// Optional — types the parameter or local, so its methods are builtins list's, dict's and set's; an unannotated
// parameter whose default is a container's display or constructor holds that container's type. Truths from the
// source.
func TestContainerAnnotations(t *testing.T) {
	src := "from typing import Dict, List, Optional, Set\n\n" +
		"def f(a: list, b: dict, c: set, d: list[int], e: dict[str, int], g: set[int], h: List[str], i: Dict[str, int],\n" +
		"      j: Set[int], k: Optional[Set[int]], l=[], m={}, n=dict()):\n" +
		"    a.append(1)\n    b.pop(1)\n    c.add(1)\n    d.append(1)\n    e.pop('x')\n    g.discard(1)\n    h.append('x')\n" +
		"    i.pop('x')\n    j.add(1)\n    k.add(1)\n    l.append(1)\n    m.pop(1)\n    n.pop(1)\n" +
		"    loc: set[str] = set()\n    loc.discard('x')\n"
	var calls []string
	for _, r := range collectionRows(bodyOf(t, src, "f")) {
		if len(r) > 5 && r[:5] == "call " {
			calls = append(calls, r)
		}
	}
	require.Equal(t, []string{
		"call py:builtins.list.append", "call py:builtins.dict.pop", "call py:builtins.set.add",
		"call py:builtins.list.append", "call py:builtins.dict.pop", "call py:builtins.set.discard",
		"call py:builtins.list.append", "call py:builtins.dict.pop", "call py:builtins.set.add", "call py:builtins.set.add",
		"call py:builtins.list.append", "call py:builtins.dict.pop", "call py:builtins.dict.pop",
		"call py:builtins.set", "call py:builtins.set.discard",
	}, calls)
}

// TestContainerFields: a field of self stored once, in __init__, from a builtin container's display, comprehension
// or constructor holds that container's type: its methods are builtins dict's, list's and set's. A field stored
// twice holds no type. Truths from the source.
func TestContainerFields(t *testing.T) {
	src := "class C:\n    def __init__(self):\n        self.d = {}\n        self.xs = [i for i in range(3)]\n" +
		"        self.s = set()\n        self.t = []\n\n    def m(self):\n        self.d.pop(1)\n        self.xs.append(1)\n" +
		"        self.s.add(1)\n        self.t = None\n"
	require.Equal(t, []string{
		"call py:builtins.dict.pop", "call py:builtins.list.append", "call py:builtins.set.add",
	}, collectionRows(bodyOf(t, src, "C.m")))
}
