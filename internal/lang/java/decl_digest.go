package java

import (
	"crypto/sha256"
	"encoding/binary"
	"hash"
	"strconv"
)

// declDigest is the digest of what document d declares as a reader of it reads it: every class it declares (nested
// ones included, local and anonymous ones, which no other file names, not) with its kind, modifiers, annotations and
// their values, type parameters and their bounds, supertypes and permitted subtypes; and every member's signature:
// modifiers, annotations, type parameters, result, parameters, thrown types, an annotation element's default, a
// constant's value (javac folds it into its readers), an enum constant, a record component. Types and references
// are written as what they name, never by their row in the document, so an edit inside a body (which renumbers the
// rows) leaves it alone. Bodies, field initialisers that are no constant, documentation and source positions are not
// in it: a reader of the file never reads them.
func declDigest(d *doc) [32]byte {
	w := &abiWriter{d: d, h: sha256.New(), inType: map[int]bool{}, refs: map[int]bool{}}
	for _, c := range d.File.Classes {
		w.class(c)
	}
	var out [32]byte
	copy(out[:], w.h.Sum(nil))
	return out
}

type abiWriter struct {
	d      *doc
	h      hash.Hash
	inType map[int]bool // the type rows being written: a row reached again inside itself is written by its number alone
	refs   map[int]bool // the reference rows being written, likewise
}

func (w *abiWriter) str(s string) {
	w.h.Write(binary.AppendUvarint(nil, uint64(len(s))))
	w.h.Write([]byte(s))
}

func (w *abiWriter) flag(name string, b bool) {
	if b {
		w.str(name)
	}
}

func (w *abiWriter) strs(name string, ss []string) {
	w.str(name + "[" + strconv.Itoa(len(ss)))
	for _, s := range ss {
		w.str(s)
	}
}

func (w *abiWriter) class(c *Class) {
	if c == nil || c.Local || c.Anon {
		return
	}
	w.str("class")
	w.str(c.Kind)
	w.str(c.Name)
	w.str(c.Bin)
	w.flag("inner", c.Inner)
	w.flag("implicit", c.Implied)
	w.flag("deprecated", c.Depr)
	w.flag("sealed", c.Sealed)
	w.strs("mods", c.Mods)
	w.ref("self", c.Self)
	w.anns(c.Anns)
	w.tparams(c.TParams)
	w.typ("super", c.Super)
	w.types("ifaces", c.Ifaces)
	w.types("permits", c.Permits)
	w.strs("missing", c.Missing)
	w.types("missingOf", c.MissingOf)
	w.str("members[" + strconv.Itoa(len(c.Members)))
	for _, m := range c.Members {
		w.member(m)
	}
}

func (w *abiWriter) member(m *Member) {
	w.str("member")
	w.str(m.M)
	w.str(m.Name)
	w.str(m.Kind)
	w.strs("mods", m.Mods)
	w.flag("implicit", m.Implied)
	w.flag("deprecated", m.Depr)
	w.flag("varargs", m.Varargs)
	w.flag("ctor", m.Ctor)
	w.flag("compact", m.Compact)
	w.flag("record", m.Record)
	w.flag("recvparam", m.RecvParm)
	w.ref("self", m.Self)
	w.anns(m.Anns)
	w.tparams(m.TParams)
	w.typ("result", m.Result)
	w.types("throws", m.Throws)
	w.str("params[" + strconv.Itoa(len(m.Params)))
	for _, p := range m.Params {
		w.variable(p)
	}
	w.typ("t", m.T)
	w.str("cv " + string(m.CV))
	w.node("default", m.Default)
	if m.M == "class" {
		w.class(m.Class)
	}
}

func (w *abiWriter) variable(v *Var) {
	if v == nil {
		w.str("no var")
		return
	}
	w.str("var " + v.Name)
	w.typ("t", v.T)
	w.flag("final", v.Final)
	w.flag("varargs", v.Varargs)
	w.anns(v.Anns)
}

func (w *abiWriter) anns(as []Ann) {
	w.str("anns[" + strconv.Itoa(len(as)))
	for i := range as {
		w.ann(&as[i])
	}
}

func (w *abiWriter) ann(a *Ann) {
	if a == nil {
		w.str("no ann")
		return
	}
	w.typ("ann", a.T)
	w.str(a.Written)
	w.str("args[" + strconv.Itoa(len(a.Args)))
	for _, x := range a.Args {
		w.str(x.Name)
		w.node("v", x.V)
	}
}

func (w *abiWriter) tparams(ts []TParam) {
	w.str("tparams[" + strconv.Itoa(len(ts)))
	for _, t := range ts {
		w.str(t.Name)
		w.typ("bound", t.T)
	}
}

func (w *abiWriter) types(name string, ts []int) {
	w.str(name + "[" + strconv.Itoa(len(ts)))
	for _, t := range ts {
		w.typ("", t)
	}
}

// typ writes type row i as what it is.
func (w *abiWriter) typ(name string, i int) {
	t := w.d.typ(i)
	if t == nil {
		w.str(name + " none")
		return
	}
	if w.inType[i] {
		w.str(name + " again " + t.Var) // a type variable's bound naming the variable
		return
	}
	w.inType[i] = true
	defer delete(w.inType, i)
	w.str(name + " type")
	w.str(t.P)
	w.typ("arr", t.Arr)
	w.ref("c", t.C)
	w.types("args", t.Args)
	w.typ("outer", t.Outer)
	w.types("and", t.And)
	w.types("or", t.Or)
	w.str(t.Var)
	w.typ("bound", t.Bound)
	w.str(t.Wild)
	w.str(t.Err)
	w.str(t.Other)
}

// ref writes reference row i as the declaration it names.
func (w *abiWriter) ref(name string, i int) {
	r := w.d.ref(i)
	if r == nil {
		w.str(name + " none")
		return
	}
	if w.refs[i] {
		w.str(name + " again " + r.Bin + "." + r.Name)
		return
	}
	w.refs[i] = true
	defer delete(w.refs, i)
	w.str(name + " ref")
	for _, s := range []string{r.Kind, r.Name, r.Access, r.Bin, r.Q, r.Pkg, r.Origin, r.Module, r.Sig, r.Match, string(r.CV)} {
		w.str(s)
	}
	w.flag("static", r.Static)
	w.flag("final", r.Final)
	w.flag("abstract", r.Abstract)
	w.flag("default", r.Default)
	w.flag("varargs", r.Varargs)
	w.flag("synthetic", r.Synthetic)
	w.flag("sealed", r.Sealed)
	w.flag("iface", r.Iface)
	w.flag("operator", r.Operator)
	w.ref("owner", r.Owner)
	w.typ("result", r.Result)
	w.types("params", r.Params)
	w.typ("t", r.T)
}

// node writes an annotation element's value or default: a constant, a class literal, an enum constant, an
// annotation, or an array of them, and the constant expressions javac folds (their value is the node's constant).
func (w *abiWriter) node(name string, n *Node) {
	if n == nil {
		w.str(name + " none")
		return
	}
	w.str(name + " node " + n.K)
	w.str(n.Name)
	w.str("cv " + string(n.CV))
	w.str("v " + string(n.V))
	w.flag("static", n.Static)
	w.str("op " + strconv.Itoa(n.Op))
	w.typ("t", n.T)
	w.ref("ref", n.Ref)
	w.typ("to", n.To)
	w.typ("elem", n.Elem)
	w.node("x", n.X)
	w.node("y", n.Y)
	w.node("cond", n.Cond)
	w.node("then", n.Then)
	w.node("else", n.Else)
	w.str("elems[" + strconv.Itoa(len(n.Elems)))
	for _, e := range n.Elems {
		w.node("", e)
	}
	w.str("args[" + strconv.Itoa(len(n.Args)))
	for _, a := range n.Args {
		w.node("", a)
	}
	w.ann(n.Ann)
}
