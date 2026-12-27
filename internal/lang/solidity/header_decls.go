package solidity

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// bodyKinds are the kinds whose subtrees are code, not declaration: counted pending their stage whatever the rows
// inside them say (a type written in a body is the body's). A callable's body and a variable's initialiser are not
// counted here: body translation counts them (bodyCounted).
var bodyKinds = map[string]bool{"function_body": true, "modifier_invocation": true, "expression": true,
	"call_argument": true}

// countDecl counts a declaration's nodes: a row of the declaration or body stage is translated, a row of a later
// stage pending, and code (bodyKinds) pending as a whole, but for what body translation counts (bodyCounted).
func (w *walker) countDecl(n treesitter.Node, top string) {
	if bodyKinds[w.kind(n)] {
		w.countAll(n, false)
		return
	}
	if row, ok := w.rowOf[n.Kind()]; ok {
		if w.stage[row] <= stageBodies || row == rComment {
			w.h.Rows[row]++
		} else {
			w.h.Pending[row]++
		}
	}
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && !c.IsError() && !c.IsMissing() && !w.bodyCounted(n, c, top) {
			w.countDecl(c, top)
		}
	}
}

// bodyCounted reports a child whose nodes body translation counts: a callable's body and modifier invocations, a
// base's arguments, a constant's value, and a state variable's initialiser (<init>). An initialiser of a library's or interface's state
// variable (solc refuses it) is no body's.
func (w *walker) bodyCounted(parent, c treesitter.Node, top string) bool {
	switch {
	case w.kind(c) == "function_body", w.kind(c) == "modifier_invocation":
		return true // the callable's body or chain evaluates a modifier's or base's arguments
	case w.kind(parent) == "inheritance_specifier" && w.kind(c) == "call_argument":
		return top == "contract_declaration" // a base's arguments: the contract's constructor evaluates them
	}
	v, ok := parent.Field(w.f.value)
	if !ok || v.Start() != c.Start() || v.End() != c.End() {
		return false
	}
	switch w.kind(parent) {
	case "constant_variable_declaration":
		return true
	case "state_variable_declaration":
		return w.hasToken(parent, "constant") || top == "contract_declaration"
	}
	return false
}

// contract records a contract's, interface's or library's bases, layout base and state variables, and its member
// types.
func (w *walker) contract(n treesitter.Node, d topDecl) {
	c := contractFact{Kind: d.Kind, Name: d.Name, Line: d.Line}
	for i := range n.NamedChildCount() {
		x, _ := n.NamedChild(i)
		switch w.kind(x) {
		case "inheritance_specifier":
			if a, ok := x.Field(w.f.ancestor); ok {
				t, err := w.typeOf(a)
				if err != nil {
					w.unread(x, err)
					continue
				}
				c.Bases = append(c.Bases, t.name)
			}
		case "layout_specifier":
			for j := range x.NamedChildCount() {
				if e, ok := x.NamedChild(j); ok && w.kind(e) == "expression" {
					c.Layout = strings.Join(strings.Fields(w.text(e)), " ")
				}
			}
		}
	}
	body, ok := n.Field(w.f.body)
	if ok {
		for i := range body.NamedChildCount() {
			m, _ := body.NamedChild(i)
			switch w.kind(m) {
			case "state_variable_declaration":
				c.Vars = append(c.Vars, w.stateVar(m))
			case "function_definition", "modifier_definition", "constructor_definition", "fallback_receive_definition":
				w.funcFact(m, d.Name)
			case "struct_declaration", "enum_declaration", "user_defined_type_definition", "error_declaration", "event_definition":
				nm, ok := m.Field(w.f.name)
				if !ok {
					continue
				}
				kind := map[string]declKind{"struct_declaration": declStruct, "enum_declaration": declEnum,
					"user_defined_type_definition": declValueType, "error_declaration": declError,
					"event_definition": declEvent}[w.kind(m)]
				w.typeFact(m, d.Name, topDecl{Kind: kind, Name: w.text(nm)})
			}
		}
	}
	w.h.Contracts = append(w.h.Contracts, c)
}

// stateVar reads a state variable's name, type and space.
func (w *walker) stateVar(n treesitter.Node) varFact {
	v := varFact{Space: spaceStorage}
	if nm, ok := n.Field(w.f.name); ok {
		v.Name = w.text(nm)
	}
	if tn, ok := n.Field(w.f.typ); ok {
		t, err := w.typeOf(tn)
		if err != nil {
			w.unread(n, err)
		} else {
			v.Type = t.canonical()
		}
	}
	if w.hasToken(n, "constant") {
		v.Space = spaceConstant
	}
	v.Sight = sightDerived
	val, init := n.Field(w.f.value)
	v.Init = init
	if init && w.hasToken(n, "constant") {
		v.Value = w.integerValue(val)
	}
	for i := range n.NamedChildCount() {
		c, _ := n.NamedChild(i)
		switch w.kind(c) {
		case "immutable":
			v.Space = spaceNone
		case "visibility":
			switch strings.TrimSpace(w.text(c)) {
			case "public":
				v.Public = true
			case "private":
				v.Sight = sightPrivate
			}
		case "state_location":
			if strings.TrimSpace(w.text(c)) == "transient" {
				v.Space = spaceTransient
			}
		}
	}
	return v
}

// integerValue is the value of an initialiser that is one integer literal without a unit, in decimal; "" otherwise.
func (w *walker) integerValue(e treesitter.Node) string {
	if w.kind(e) == "expression" && e.NamedChildCount() == 1 {
		e, _ = e.NamedChild(0)
	}
	if w.kind(e) != "number_literal" || e.NamedChildCount() > 0 {
		return ""
	}
	v, ok := integerLiteral(w.text(e))
	if !ok {
		return ""
	}
	return v.String()
}

// positionalName is the name of an unnamed error or event parameter: its position in decimal, as Rust's tuple fields
// are named. No Solidity identifier is a number, so it cannot collide with a named one, and two unnamed parameters
// are two fields (one shared empty name would make them one cell).
func positionalName(i int) string { return strconv.Itoa(i) }

// typeFact records a struct's members, an enum's member count or a value type's underlying type.
func (w *walker) typeFact(n treesitter.Node, owner string, d topDecl) {
	t := typeFact{Owner: owner, Name: d.Name, Kind: d.Kind}
	switch d.Kind {
	case declStruct:
		if body, ok := n.Field(w.f.body); ok {
			for i := range body.NamedChildCount() {
				m, _ := body.NamedChild(i)
				if w.kind(m) != "struct_member" {
					continue
				}
				f := fieldFact{}
				if nm, ok := m.Field(w.f.name); ok {
					f.Name = w.text(nm)
				}
				if tn, ok := m.Field(w.f.typ); ok {
					x, err := w.typeOf(tn)
					if err != nil {
						w.unread(m, err)
					} else {
						f.Type = x.canonical()
					}
				}
				t.Fields = append(t.Fields, f)
			}
		}
	case declEnum:
		if body, ok := n.Field(w.f.body); ok {
			for i := range body.NamedChildCount() {
				if m, ok := body.NamedChild(i); ok && w.kind(m) == "enum_value" {
					t.Count++
					t.Fields = append(t.Fields, fieldFact{Name: w.text(m)})
				}
			}
		}
	case declError, declEvent:
		t.Anonymous = w.hasToken(n, "anonymous")
		for i := range n.NamedChildCount() {
			m, _ := n.NamedChild(i)
			if k := w.kind(m); k != "error_parameter" && k != "event_parameter" {
				continue
			}
			f := fieldFact{Name: positionalName(len(t.Fields))}
			if nm, ok := m.Field(w.f.name); ok {
				f.Name = w.text(nm)
			}
			if tn, ok := m.Field(w.f.typ); ok {
				if x, err := w.typeOf(tn); err == nil {
					f.Type = x.canonical()
				} else {
					w.unread(m, err)
				}
			}
			t.Fields = append(t.Fields, f)
		}
	case declValueType:
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok && w.kind(c) == "primitive_type" {
				t.Under = elementaryName(w.text(c))
			}
		}
	case declContract, declAbstract, declInterface, declLibrary, declFunction, declConstant:
	}
	w.h.Types = append(w.h.Types, t)
}

// unread records a declaration this stage could not read, with its line and why.
func (w *walker) unread(n treesitter.Node, err error) {
	w.h.Unread = append(w.h.Unread, fmt.Sprintf("line %d: %v", w.line(n.Start()), err))
}
