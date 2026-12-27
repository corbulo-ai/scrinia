package sync

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

const atomicPkg = "sync/atomic"

// The declared cells of sync and sync/atomic: what a concurrent map, a pool and an atomic box hold is in no exported
// field, so each has a key the store and load rules name.
const (
	mapKey   = "sync.Map#key"
	mapValue = "sync.Map#value"
	poolItem = "sync.Pool#item"
)

var atomicInts = []string{"Int32", "Int64", "Uint32", "Uint64", "Uintptr"}

func atomicCell(typ string) string { return atomicPkg + "." + typ + "#v" }

func cells() []c.Cell {
	out := []c.Cell{
		{Name: mapKey, Element: true, Source: "sync@go1.25.7 src/sync/hashtriemap.go:40-44: the map's entries are in m, an internal/sync.HashTrieMap[any, any]"},
		{Name: mapValue, Element: true, Source: "sync@go1.25.7 src/sync/hashtriemap.go:40-44"},
		{Name: poolItem, Element: true, Source: "sync@go1.25.7 src/sync/pool.go:99-121: Put keeps x in the per-P private slot or shared queue"},
		{Name: atomicCell("Value"), Source: "sync/atomic@go1.25.7 src/sync/atomic/value.go:16-18: Value{v any}"},
		{Name: atomicCell("Pointer"), Source: "sync/atomic@go1.25.7 src/sync/atomic/type.go:47-55: Pointer[T]{v unsafe.Pointer}"},
		{Name: atomicCell("Bool"), Source: "sync/atomic@go1.25.7 src/sync/atomic/type.go:13-16: Bool{v uint32}"},
	}
	for _, t := range atomicInts {
		out = append(out, c.Cell{Name: atomicCell(t), Source: "sync/atomic@go1.25.7 src/sync/atomic/type.go:74-236: the integer types hold v"})
	}
	return out
}

// containerRules are the store and load rules of the declared cells, read from the Go source (testdata/oracles.txt).
func containerRules() []c.Entry {
	recv, a0, a1, a2, r0, r1 := c.Recv(), c.Arg(0), c.Arg(1), c.Arg(2), c.Res(0), c.Res(1)
	at := func(callee c.Callee, s *c.Summary) c.Entry {
		e := c.Rule(callee, c.Entry{Summary: s})
		e.Module, e.Versions = c.StandardModule, c.Versions{Min: "go1.25.7", Max: "go1.25.7"}
		return e
	}
	cp, dv := c.HowCopy, c.HowDerived
	k, v := c.CellOf(recv, mapKey), c.CellOf(recv, mapValue)
	found := []c.Flow{{From: k, To: r1, How: dv}, {From: a0, To: r1, How: dv}} // whether the key is present
	// every method given a key hashes it before it looks (src/internal/sync/hashtriemap.go:64-66, 88-90, 205-207,
	// 309-311): a key that cannot be hashed panics, on an empty map too
	out := []c.Entry{
		at(c.M(pkg, "Map", "Load"), &c.Summary{Params: 1, NResults: 2, Complete: true, Panics: true, Flows: append([]c.Flow{{From: v, To: r0, How: cp}}, found...)}),
		at(c.M(pkg, "Map", "Store"), &c.Summary{Params: 2, Complete: true, Panics: true, Flows: []c.Flow{{From: a0, To: k, How: cp}, {From: a1, To: v, How: cp}}}),
		at(c.M(pkg, "Map", "LoadOrStore"), &c.Summary{Params: 2, NResults: 2, Complete: true, Panics: true, Flows: append([]c.Flow{{From: a0, To: k, How: cp},
			{From: a1, To: v, How: cp}, {From: v, To: r0, How: cp}, {From: a1, To: r0, How: cp}}, found...)}),
		at(c.M(pkg, "Map", "LoadAndDelete"), &c.Summary{Params: 1, NResults: 2, Complete: true, Panics: true, Flows: append([]c.Flow{{From: v, To: r0, How: cp}}, found...)}),
		at(c.M(pkg, "Map", "Delete"), &c.Summary{Params: 1, Complete: true, Panics: true}),
		at(c.M(pkg, "Map", "Swap"), &c.Summary{Params: 2, NResults: 2, Complete: true, Panics: true, Flows: append([]c.Flow{{From: a0, To: k, How: cp},
			{From: a1, To: v, How: cp}, {From: v, To: r0, How: cp}}, found...)}),
		at(c.M(pkg, "Map", "CompareAndSwap"), &c.Summary{Params: 3, NResults: 1, Complete: true, Panics: true, Flows: []c.Flow{{From: a2, To: v, How: cp},
			{From: v, To: r0, How: dv}, {From: k, To: r0, How: dv}, {From: a0, To: r0, How: dv}, {From: a1, To: r0, How: dv}}}),
		at(c.M(pkg, "Map", "CompareAndDelete"), &c.Summary{Params: 2, NResults: 1, Complete: true, Panics: true, Flows: []c.Flow{
			{From: v, To: r0, How: dv}, {From: k, To: r0, How: dv}, {From: a0, To: r0, How: dv}, {From: a1, To: r0, How: dv}}}),
		at(c.M(pkg, "Map", "Range"), &c.Summary{Params: 1, Complete: true, Callbacks: []c.Callback{{Function: a0, When: c.WhenEach,
			Params: []c.Passed{c.Pass(k.Keys()), c.Pass(v.Elem())}, Results: []c.Returned{{How: cp}}}}}),
		at(c.M(pkg, "Map", "Clear"), &c.Summary{Complete: true}),
	}
	item := c.CellOf(recv, poolItem)
	newField := c.Recv()
	newField.Field, newField.Below = "New", true
	out = append(out,
		at(c.M(pkg, "Pool", "Put"), &c.Summary{Params: 1, Complete: true, PanicsOnly: "a nil pool and a value that is not nil (pool.go:99-121, pin at 202-208)", Flows: []c.Flow{{From: a0, To: item, How: cp}}}),
		// Get returns an item put earlier, or, when it has none and New is set, what New returns: the rule names the
		// field, and cannot state the call of a function held in a field of the receiver — it is not complete, and it panics
		// where New does.
		at(c.M(pkg, "Pool", "Get"), &c.Summary{NResults: 1, Panics: true, Flows: []c.Flow{{From: item, To: r0, How: cp}, {From: newField, To: r0, How: dv}}}),
	)
	const nilBox = "a nil receiver (type.go and value.go take the address of its field with no nil guard)"
	box := func(typ string, panics bool) {
		only := nilBox
		if panics {
			only = ""
		}
		x := c.CellOf(recv, atomicCell(typ))
		out = append(out,
			at(c.M(atomicPkg, typ, "Load"), &c.Summary{NResults: 1, Complete: true, PanicsOnly: nilBox, Flows: []c.Flow{{From: x, To: r0, How: cp}}}),
			at(c.M(atomicPkg, typ, "Store"), &c.Summary{Params: 1, Complete: true, Panics: panics, PanicsOnly: only, Flows: []c.Flow{{From: a0, To: x, How: cp}}}),
			at(c.M(atomicPkg, typ, "Swap"), &c.Summary{Params: 1, NResults: 1, Complete: true, Panics: panics, PanicsOnly: only,
				Flows: []c.Flow{{From: a0, To: x, How: cp}, {From: x, To: r0, How: cp}}}),
			at(c.M(atomicPkg, typ, "CompareAndSwap"), &c.Summary{Params: 2, NResults: 1, Complete: true, Panics: panics, PanicsOnly: only,
				Flows: []c.Flow{{From: a1, To: x, How: cp}, {From: x, To: r0, How: dv}, {From: a0, To: r0, How: dv}}}),
		)
	}
	box("Value", true) // Store, Swap and CompareAndSwap panic on a nil value or one of another type than the first
	box("Pointer", false)
	box("Bool", false)
	for _, t := range atomicInts {
		box(t, false)
		x := c.CellOf(recv, atomicCell(t))
		out = append(out, at(c.M(atomicPkg, t, "Add"), &c.Summary{Params: 1, NResults: 1, Complete: true, PanicsOnly: nilBox,
			Flows: []c.Flow{{From: a0, To: x, How: dv}, {From: x, To: x, How: dv}, {From: x, To: r0, How: dv}, {From: a0, To: r0, How: dv}}}))
		for _, m := range []string{"And", "Or"} {
			out = append(out, at(c.M(atomicPkg, t, m), &c.Summary{Params: 1, NResults: 1, Complete: true, PanicsOnly: nilBox,
				Flows: []c.Flow{{From: a0, To: x, How: dv}, {From: x, To: x, How: dv}, {From: x, To: r0, How: cp}}}))
		}
	}
	return out
}
