package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// object is an object literal (ECMA-262 PropertyDefinitionEvaluation): a fresh object whose members are written
// in order. A member named by an identifier, a string or a number is a field of the literal's owner (the variable
// or member stage 2 names its callables by; an anonymous literal's fields are named by their key only); a computed
// key is a dynamic member; a method is its closure value; a getter or setter defines that half of an accessor
// member (objectAccessor: its closure written to the half's own identity, never to the data member); a spread
// copies the members of its operand; a pair named __proto__ sets the object's prototype, which is not modeled.
//
// Where the code around the literal expects a type the repository declares (expected), a member is one of that type:
// const s: Store = { take() {…} } implements Store's take. It is written to that type's member (Typed, Open: the run time
// checks no type); the literal's own name of it is written too where the code can read it by that (ownNamed).
func (f *fn) object(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	t := f.unknown()
	o := f.typed(f.b.Ops().ConstructObject(f.head(n, t, syntaxExact), model.ObjectPointer), t)
	owner := f.objectOwner(n)
	field := func(key string) model.SymIx {
		if owner == "" {
			return f.tb.Sym(translate.SymSpec{Kind: model.SymField, Name: key})
		}
		return f.tb.Sym(translate.SymSpec{Kind: model.SymField, Pkg: f.m.path, Recv: owner, Name: key})
	}
	own := f.ownNamed(n) // the binding holding it has no type but the literal's, so its members are read by the literal's names
	write := func(at nid, key nid, v model.ValIx, p model.Provenance) {
		if s.k(key) == "computed_property_name" {
			f.kindRow(key)
			k := f.expr(lastChild(s, key))
			f.b.Ops().ElemWrite(f.stmtHead(at, syntaxExact), model.StoreMember, o, k, v)
			return
		}
		name := propertyName(s, key)
		m, declared := f.expectedMemberSym(n, name)
		if !declared || own {
			f.b.Ops().FieldWrite(f.stmtHead(at, p), model.AssignReference, o, field(name), v)
		}
		if declared {
			f.b.Ops().FieldWrite(f.stmtHead(at, typedOpen), model.AssignReference, o, f.tb.Sym(m), v)
		}
	}
	for _, m := range s.children(n) {
		switch s.k(m) {
		case "pair":
			f.kindRow(m)
			key := s.child(m, "key")
			if s.k(key) == "computed_property_name" {
				f.kindRow(key)
				k := f.expr(lastChild(s, key))
				v := f.expr(s.child(m, "value"))
				f.b.Ops().ElemWrite(f.stmtHead(m, syntaxExact), model.StoreMember, o, k, v)
				continue
			}
			f.kindRow(key)
			v := f.expr(s.child(m, "value"))
			f.keep(s.child(m, "value"), v)
			if propertyName(s, key) == "__proto__" { // no member: it sets the object's prototype (ECMA-262 B.3.1)
				f.opaqueStmt(rPair, model.ReasonUnsupportedConstruct, m, o, v)
				continue
			}
			write(m, key, v, syntaxExact)
		case "shorthand_property_identifier":
			f.kindRow(m)
			v := f.ident(m)
			f.keep(m, v)
			write(m, m, v, syntaxExact)
		case "method_definition":
			if s.tokenBefore(m, "get", "name") || s.tokenBefore(m, "set", "name") {
				if v, half, ok := f.objectAccessor(m); ok {
					f.b.Ops().FieldWrite(f.stmtHead(m, syntaxExact), model.AssignReference, o, half, v)
					continue
				}
			}
			d, ok := f.m.index().declAt[m]
			var v model.ValIx
			if ok {
				v = f.closure(d)
			} else {
				v = f.opaqueValue(rMethodDefinition, model.ReasonUnsupportedConstruct, m)
			}
			write(m, s.child(m, "name"), v, syntaxExact)
		case "spread_element":
			f.kindRow(m)
			e := lastChild(s, m)
			src := f.copySource(e, f.expr(e))
			f.b.Ops().CopyMembers(f.stmtHead(m, syntaxExact), model.CopyAll, o, src)
		default:
			f.fail("%s: object member %s has no row", s.at(m), s.k(m))
		}
	}
	return o
}

// keep holds the value of a member of an object literal for a call of a database's client that reads the literal (databaseCall).
func (f *fn) keep(e nid, v model.ValIx) {
	if len(f.g.p.m.lib.schemas) > 0 {
		if f.evaluated == nil {
			f.evaluated = map[nid]model.ValIx{}
		}
		f.evaluated[e] = v
	}
}

// ownNamed reports whether object literal n is held by a binding of no annotation: const s = {…} satisfies Store.
func (f *fn) ownNamed(n nid) bool {
	s := f.s
	for p := s.parent[n]; ; n, p = p, s.parent[p] {
		switch s.k(p) {
		case "parenthesized_expression", "satisfies_expression":
			continue
		case "pair":
			p = s.parent[p] // a literal inside another
			continue
		case "variable_declarator":
			how, _ := annotated(s, p)
			return how != tyNode
		}
		return false
	}
}

// objectOwner is the printed owner stage 2 names an object literal's members by: the variable or exported name it
// is bound to, extended by each enclosing pair's key ("" for an anonymous literal).
func (f *fn) objectOwner(n nid) string {
	s := f.s
	p := s.parent[n]
	for s.k(p) == "parenthesized_expression" || s.k(p) == "as_expression" || s.k(p) == "satisfies_expression" {
		n, p = p, s.parent[p]
	}
	switch s.k(p) {
	case "variable_declarator":
		if nm := s.child(p, "name"); s.k(nm) == "identifier" && s.child(p, "value") == n {
			return s.text(nm)
		}
	case "pair":
		if s.child(p, "value") == n {
			if outer := f.objectOwner(s.parent[p]); outer != "" {
				return outer + "." + propertyName(s, s.child(p, "key"))
			}
		}
	}
	return ""
}

// array is an array literal: a fresh array whose elements are written at their indices in order, a hole writing
// nothing; a spread element is spreadElements's from there on.
func (f *fn) array(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	// its elements' one widened type, as tsc infers an array literal's (unknown when they differ, or a hole reads
	// undefined)
	t := f.sliceOf(f.unknown())
	if !f.arrayHoles(n) {
		t = f.staticArray(n, &sctx{})
	}
	arr := f.typed(f.b.Ops().ConstructCollection(f.head(n, t, syntaxExact), model.CollectionSliceLiteral, model.NoOp, model.NoOp), t)
	idx := 0
	expectElem := true
	for c := s.first[n]; c != noNode; c = s.next[c] {
		switch {
		case s.flags[c]&nExtra != 0:
		case s.flags[c]&nNamed == 0 && s.text(c) == ",":
			if expectElem {
				idx++ // a hole
			}
			expectElem = true
		case s.flags[c]&nNamed != 0:
			if s.k(c) == "spread_element" {
				f.spreadElements(arr, c)
				return arr
			}
			v := f.expr(c)
			at := f.numLit(c, float64(idx))
			f.b.Ops().ElemWrite(f.stmtHead(c, syntaxExact), model.StoreIndex, arr, at, v)
			idx++
			expectElem = false
		}
	}
	return arr
}

// arrayHoles reports an array literal with a hole ([1, , 2]): an elision whose element reads undefined.
func (f *fn) arrayHoles(n nid) bool {
	s := f.s
	expectElem := true
	for c := s.first[n]; c != noNode; c = s.next[c] {
		switch {
		case s.flags[c]&nExtra != 0:
		case s.flags[c]&nNamed == 0 && s.text(c) == ",":
			if expectElem {
				return true
			}
			expectElem = true
		case s.flags[c]&nNamed != 0:
			expectElem = false
		}
	}
	return false
}
