package rust

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// fnTraits are the std traits a callable value implements (core::ops::function).
var fnTraits = map[string]bool{"ops::function::Fn": true, "ops::function::FnMut": true, "ops::function::FnOnce": true}

// libraryType is what a declared type decides; form is a receiver's (a &self or &mut self receiver is a reference).
func (e *env) libraryType(t *rt, form recvForm) LibraryType {
	x := LibraryType{Text: rtText(t), FnParams: -1, FnResults: -1, Nilable: No}
	if form == recvRef || form == recvRefMut {
		if t.kind != model.TypePointer { // the receiver's type is Self; the reference is the form's
			x.Text = "&" + x.Text
			if form == recvRefMut {
				x.Text = "&mut " + strings.TrimPrefix(x.Text, "&")
			}
		}
		x.PointerLike, x.Callable = Yes, Unknown
		return x
	}
	x.PointerLike = pointerLike(t)
	if t.raw {
		x.Nilable = Yes
	}
	switch {
	case t.kind == model.TypeFunc:
		x.Callable, x.FnParams, x.FnResults = Yes, 0, 0
		for _, m := range t.mems {
			if m.kind == model.MemberResult {
				x.FnResults++
			} else {
				x.FnParams++
			}
		}
	case e.callableBound(t):
		x.Callable = Yes
	case t.kind == model.TypeBasic || t.kind == model.TypeTuple || t.kind == model.TypeArray || t.kind == model.TypeSlice:
		x.Callable = No
	}
	return x
}

// callableBound reports a type parameter bounded by an Fn trait, or a trait object or impl type naming one.
func (e *env) callableBound(t *rt) bool {
	isFn := func(b *rt) bool { return b != nil && b.sym != nil && b.sym.Pkg == "core" && fnTraits[b.sym.Name] }
	switch t.kind {
	case model.TypeInvalid, model.TypeBasic, model.TypeNamed, model.TypePointer, model.TypeSlice, model.TypeArray, model.TypeMap,
		model.TypeChan, model.TypeFunc, model.TypeStruct, model.TypeTuple, model.TypeInstance, model.TypeUnresolved,
		model.TypeUnion, model.TypeLiteral, model.TypeMeta, model.TypeMemberType, model.TypeVariant:
	case model.TypeParam:
		if t.sym == nil {
			return false
		}
		for _, b := range e.bounds[paramKey(t.sym.Recv, t.sym.Name)] {
			if isFn(b) {
				return true
			}
		}
	case model.TypeInterface, model.TypeIntersection:
		for _, m := range t.mems {
			if isFn(m.t) {
				return true
			}
		}
	}
	return isFn(t)
}

// pointerLike: a reference or raw pointer holds memory a callee can write through; a primitive, or a tuple or
// array of them, holds none; any other type is not decided here.
func pointerLike(t *rt) Answer {
	switch t.kind {
	case model.TypePointer:
		return Yes
	case model.TypeBasic:
		return No
	case model.TypeInvalid, model.TypeNamed, model.TypeSlice, model.TypeMap, model.TypeChan, model.TypeFunc, model.TypeStruct,
		model.TypeInterface, model.TypeParam, model.TypeInstance, model.TypeUnresolved, model.TypeUnion, model.TypeIntersection,
		model.TypeLiteral, model.TypeMeta, model.TypeMemberType, model.TypeVariant:
		return Unknown // a slice, a struct, a named type: what it holds is not read here
	case model.TypeTuple, model.TypeArray:
		out := No
		if t.elem != nil {
			out = pointerLike(t.elem)
		}
		for _, m := range t.mems {
			switch pointerLike(m.t) {
			case Yes:
				return Yes
			case Unknown:
				out = Unknown
			}
		}
		return out
	}
	return Unknown
}

// rtKnown reports a type rtText writes in full: no part of it is unresolved or a type with no name (a dyn
// trait object, an array of a const parameter's length).
func rtKnown(t *rt) bool {
	if t == nil {
		return true
	}
	switch t.kind {
	case model.TypeBasic:
		if t.prim == "" {
			return false
		}
	case model.TypePointer, model.TypeSlice, model.TypeArray:
		return rtKnown(t.elem)
	case model.TypeTuple, model.TypeFunc:
	case model.TypeInvalid, model.TypeNamed, model.TypeMap, model.TypeChan, model.TypeStruct, model.TypeInterface,
		model.TypeParam, model.TypeInstance, model.TypeUnresolved, model.TypeUnion, model.TypeIntersection, model.TypeLiteral,
		model.TypeMeta, model.TypeMemberType, model.TypeVariant:
		if t.sym == nil {
			return false
		}
	}
	for _, m := range t.mems {
		if !rtKnown(m.t) {
			return false
		}
	}
	return true
}

// rtText writes a type for a note.
func rtText(t *rt) string { return rtTextIn(t, "") }

// rtTextIn writes a type, a nominal type of the crate home by its path in the crate (as an impl's owner is named)
// and any other by crate and path.
func rtTextIn(t *rt, home string) string {
	if t == nil {
		return "()"
	}
	switch t.kind {
	case model.TypeBasic:
		if t.prim != "" {
			return t.prim
		}
	case model.TypePointer:
		pre := "&"
		switch {
		case t.raw && t.mut:
			pre = "*mut "
		case t.raw:
			pre = "*const "
		case t.mut:
			pre = "&mut "
		}
		return pre + rtTextIn(t.elem, home)
	case model.TypeSlice:
		return "[" + rtTextIn(t.elem, home) + "]"
	case model.TypeArray:
		return "[" + rtTextIn(t.elem, home) + "; " + fmt.Sprint(t.n) + "]"
	case model.TypeTuple:
		var ps []string
		for _, m := range t.mems {
			ps = append(ps, rtTextIn(m.t, home))
		}
		return "(" + strings.Join(ps, ", ") + ")"
	case model.TypeInvalid, model.TypeNamed, model.TypeMap, model.TypeChan, model.TypeStruct, model.TypeInterface,
		model.TypeParam, model.TypeInstance, model.TypeUnresolved, model.TypeUnion, model.TypeIntersection, model.TypeLiteral,
		model.TypeMeta, model.TypeMemberType, model.TypeVariant:
	case model.TypeFunc:
		var ps, rs []string
		for _, m := range t.mems {
			if m.kind == model.MemberResult {
				rs = append(rs, rtTextIn(m.t, home))
			} else {
				ps = append(ps, rtTextIn(m.t, home))
			}
		}
		s := "fn(" + strings.Join(ps, ", ") + ")"
		if len(rs) > 0 {
			s += " -> " + strings.Join(rs, ", ")
		}
		return s
	}
	if t.sym != nil {
		s := t.sym.Name
		if t.sym.Pkg != "" && t.sym.Pkg != home && t.kind != model.TypeParam {
			s = t.sym.Pkg + "::" + s
		}
		var args []string
		for _, m := range t.mems {
			if m.kind == model.MemberTypeArg {
				args = append(args, rtTextIn(m.t, home))
			}
		}
		if len(args) > 0 {
			s += "<" + strings.Join(args, ", ") + ">"
		}
		return s
	}
	return "_"
}
