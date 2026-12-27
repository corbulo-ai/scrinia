// Package container is the catalogue of container/list and container/ring: the value an element holds is the
// exported field Value; an element reached from a list or from a sibling is read from the container's links, a cell
// the catalogue declares. container/heap (its Push and Pop call methods of the operand) and the list's moves and
// list-to-list pushes are not stated.
package container

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

const (
	listPkg = "container/list"
	ringPkg = "container/ring"

	listValue = "container/list.Element.Value" // the field Value of an element
	listLink  = "container/list.List#element"  // the elements a list holds and an element's neighbours
	ringValue = "container/ring.Ring.Value"
	ringLink  = "container/ring.Ring#link"
)

// Package is the container catalogue package.
var Package = &c.Package{ID: 30, Name: "container", Entries: entries(), Cells: []c.Cell{
	{Name: listValue, Field: &c.FieldRef{Pkg: listPkg, Type: "Element", Name: "Value"}, Source: "container/list@go1.25.7 src/container/list/list.go:15-28: Element{next, prev *Element; list *List; Value any}"},
	{Name: listLink, Element: true, Source: "container/list@go1.25.7 src/container/list/list.go:15-28, 48-51: the root's and the elements' next and prev pointers"},
	{Name: ringValue, Field: &c.FieldRef{Pkg: ringPkg, Type: "Ring", Name: "Value"}, Source: "container/ring@go1.25.7 src/container/ring/ring.go:13-16: Ring{next, prev *Ring; Value any}"},
	{Name: ringLink, Element: true, Source: "container/ring@go1.25.7 src/container/ring/ring.go:13-16: next and prev"},
}}

func entries() []c.Entry {
	recv, a0, r0 := c.Recv(), c.Arg(0), c.Res(0)
	at := func(callee c.Callee, s *c.Summary) c.Entry {
		e := c.Rule(callee, c.Entry{Summary: s})
		e.Module, e.Versions = c.StandardModule, c.Versions{Min: "go1.25.7", Max: "go1.25.7"}
		return e
	}
	cp := c.HowCopy
	value, link := c.CellOf(recv, listValue), c.CellOf(recv, listLink)
	// A push makes an element holding v and links it into the list (the new element is the result; the list's links
	// are written, with no input as their source). An insert next to a mark (params 2) also writes the mark's
	// neighbours: insert sets at.next and the old at.next's prev, and at is the mark or its prev (list.go:92-100).
	push := func(params uint8, nilNever c.Nil, panics string) *c.Summary {
		s := &c.Summary{Params: params, NResults: 1, Complete: true, PanicsOnly: panics, Results: []c.Result{{Slot: 0, Fresh: true, Nil: nilNever}},
			Flows: []c.Flow{{From: a0, To: value, How: cp}}, Writes: []c.Endpoint{link}}
		if params == 2 {
			s.Writes = append(s.Writes, c.CellOf(c.Arg(1), listLink))
		}
		return s
	}
	sibling := func(panics string) *c.Summary { // an element read from the links below the receiver
		return &c.Summary{PanicsOnly: panics, NResults: 1, Complete: true, Flows: []c.Flow{{From: link, To: r0, How: cp}}}
	}
	rvalue, rlink := c.CellOf(recv, ringValue), c.CellOf(recv, ringLink)
	ring := func(params uint8) *c.Summary {
		return &c.Summary{Params: params, NResults: 1, Complete: true, PanicsOnly: "a nil ring (ring.go:25-58 reads r.next)", Flows: []c.Flow{{From: rlink, To: r0, How: cp}, {From: recv, To: r0, How: cp}}}
	}
	return []c.Entry{
		at(c.M(listPkg, "List", "PushBack"), push(1, c.NilNever, "a nil list (list.go:150-153, lazyInit at 85-89 reads l.root.next)")),
		at(c.M(listPkg, "List", "PushFront"), push(1, c.NilNever, "a nil list (list.go:144-147, lazyInit at 85-89 reads l.root.next)")),
		at(c.M(listPkg, "List", "InsertBefore"), push(2, c.NilUnknown, "a nil mark, or a nil list and a mark that is in no list (list.go:158-164 compares mark.list with l)")),
		at(c.M(listPkg, "List", "InsertAfter"), push(2, c.NilUnknown, "a nil mark, or a nil list and a mark that is in no list (list.go:169-175 compares mark.list with l)")),
		at(c.M(listPkg, "List", "Front"), sibling("a nil list (list.go:69-74 reads l.len)")),
		at(c.M(listPkg, "List", "Back"), sibling("a nil list (list.go:77-82 reads l.len)")),
		at(c.M(listPkg, "Element", "Next"), sibling("a nil element (list.go:31-36 reads e.next)")),
		at(c.M(listPkg, "Element", "Prev"), sibling("a nil element (list.go:39-44 reads e.prev)")),
		at(c.M(listPkg, "List", "Remove"), &c.Summary{Params: 1, NResults: 1, Complete: true,
			PanicsOnly: "a nil element, or a nil list and an element that is in no list (list.go:134-141 compares e.list with l)",
			Flows:      []c.Flow{{From: c.CellOf(a0, listValue), To: r0, How: cp}}, Writes: []c.Endpoint{link}}),
		at(c.M(ringPkg, "Ring", "Next"), ring(0)),
		at(c.M(ringPkg, "Ring", "Prev"), ring(0)),
		at(c.M(ringPkg, "Ring", "Move"), ring(1)),
		at(c.M(ringPkg, "Ring", "Do"), &c.Summary{Params: 1, Complete: true, Callbacks: []c.Callback{{Function: a0, When: c.WhenEach,
			Params: []c.Passed{c.Pass(rvalue.Elem())}}}}),
	}
}
