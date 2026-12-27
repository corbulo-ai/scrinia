package ecma

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// Map and WeakMap members: values are the Elem part, keys the Keys part (inventory S03, S04).
var mapProto = []s.Row{
	s.R("get", func() *s.S { return s.ReadElem(1) }),
	s.R("set", func() *s.S { return s.Insert(2, s.A1).Into(s.Self.Keys(), s.A0).Alias(s.Self) }),
	s.R("has", func() *s.S { return s.Test(1) }),
	s.R("delete", func() *s.S { return s.Test(1).Clears(s.Self.Elem(), s.Self.Keys()) }),
}

var mapIter = []s.Row{
	s.R("clear", func() *s.S { return s.Sig(0).Void().Clears(s.Self.Elem(), s.Self.Keys()) }),
	s.R("forEach", s.EachEntry),
	s.R("keys", func() *s.S { return s.Sig(0).Fresh().Into(s.R0.Elem(), s.Self.Keys()) }),
	s.R("values", func() *s.S { return s.Elements(0, s.Self.Elem()) }),
	// entries and iteration yield [key, value] pairs
	s.R("entries", func() *s.S { return s.Sig(0).Fresh().Into(s.R0.Elem().Elem(), s.Self.Elem(), s.Self.Keys()) }),
	s.R("[Symbol.iterator]", func() *s.S { return s.Sig(0).Fresh().Into(s.R0.Elem().Elem(), s.Self.Elem(), s.Self.Keys()) }),
}

// Set and WeakSet members: a set's values are its Elem part (and its keys).
var setProto = []s.Row{
	s.R("add", func() *s.S { return s.Insert(1, s.A0).Alias(s.Self) }),
	s.R("has", func() *s.S { return s.Test(1) }),
	s.R("delete", func() *s.S { return s.Test(1).Clears(s.Self.Elem()) }),
}

var setIter = []s.Row{
	s.R("clear", func() *s.S { return s.Sig(0).Void().Clears(s.Self.Elem()) }),
	// a set's forEach passes each value twice: (value, value, set)
	s.R("forEach", func() *s.S {
		return s.Sig(2).Void().Calls(c.Callback{Function: s.A0, When: c.WhenEach, This: s.T(c.Pass(s.A1)),
			Params: []c.Passed{c.Pass(s.Self.Elem()), c.Pass(s.Self.Elem()), c.Pass(s.Self)}})
	}),
	s.R("keys", func() *s.S { return s.Elements(0, s.Self.Elem()) }),
	s.R("values", func() *s.S { return s.Elements(0, s.Self.Elem()) }),
	s.R("entries", func() *s.S { return s.Sig(0).Fresh().Into(s.R0.Elem().Elem(), s.Self.Elem()) }), // [value, value]
	s.R("[Symbol.iterator]", func() *s.S { return s.Elements(0, s.Self.Elem()) }),
	s.R("union", func() *s.S { return s.Elements(1, s.Self.Elem(), s.A0.Elem()) }),
	s.R("intersection", func() *s.S { return s.Elements(1, s.Self.Elem()) }),
	s.R("difference", func() *s.S { return s.Elements(1, s.Self.Elem()) }),
	s.R("symmetricDifference", func() *s.S { return s.Elements(1, s.Self.Elem(), s.A0.Elem()) }),
	s.R("isSubsetOf", func() *s.S { return s.Test(1) }),
	s.R("isSupersetOf", func() *s.S { return s.Test(1) }),
	s.R("isDisjointFrom", func() *s.S { return s.Test(1) }),
}

func collectionEntries() []c.Entry {
	// ReadonlyMap and ReadonlySet declare the read members themselves (lib.es2015.collection, .iterable, esnext)
	out := append(rules(mapProto[:1], "Map", "WeakMap", "ReadonlyMap"), rules(mapProto[1:], "Map", "WeakMap")...)
	out = append(out, rules(mapProto[2:3], "ReadonlyMap")...)
	out = append(out, rules(mapIter, "Map")...)
	out = append(out, rules(mapIter[1:], "ReadonlyMap")...)
	out = append(out, rules(setProto, "Set", "WeakSet")...)
	out = append(out, rules(setProto[1:2], "ReadonlySet")...)
	out = append(out, rules(setIter, "Set")...)
	out = append(out, rules(setIter[1:], "ReadonlySet")...)
	return append(out,
		// new Map(entries) and new Set(values) fill the new collection from the iterable: an entry is [key, value]
		c.Rule(ctor("Map"), s.Sig(1).Void().Into(s.Self.Elem(), s.A0.Elem().Elem()).Into(s.Self.Keys(), s.A0.Elem().Elem()).Throws().Entry()),
		c.Rule(ctor("WeakMap"), s.Sig(1).Void().Into(s.Self.Elem(), s.A0.Elem().Elem()).Into(s.Self.Keys(), s.A0.Elem().Elem()).Throws().Entry()),
		c.Rule(ctor("Set"), s.Sig(1).Void().Into(s.Self.Elem(), s.A0.Elem()).Entry()),
		c.Rule(ctor("WeakSet"), s.Sig(1).Void().Into(s.Self.Elem(), s.A0.Elem()).Entry()),
		// groupBy: each group is an array of the elements, keyed by the callback's result
		c.Rule(m("MapConstructor", "groupBy"), s.EachOf(2, 0, 1, s.P(s.R0.Keys())).Fresh().Into(s.R0.Elem().Elem(), s.A0.Elem()).Entry()),
		c.Rule(ctor("WeakRef"), s.Sig(1).Void().Into(s.Self.Elem(), s.A0).Entry()),
		c.Rule(m("WeakRef", "deref"), s.ReadElem(0).Entry()),
	)
}
