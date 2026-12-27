package ecma

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// Array members that do not change the receiver: Array and ReadonlyArray declare them.
var arrayRead = []s.Row{
	s.R("forEach", func() *s.S { return s.Each(nil).Void() }),
	s.R("map", func() *s.S { return s.Each(s.P(s.R0.Elem())).Fresh() }),
	// flatMap's callback returns an array (or a value): its elements, or it, become result elements
	s.R("flatMap", func() *s.S { return s.Each(s.P(s.R0.Elem())).Fresh().Open() }),
	s.R("filter", func() *s.S { return s.Each(nil).Fresh().Into(s.R0.Elem(), s.Self.Elem()) }),
	s.R("find", func() *s.S { return s.Each(nil).Copy(s.Self.Elem()).Maybe() }),
	s.R("findLast", func() *s.S { return s.Each(nil).Copy(s.Self.Elem()).Maybe() }),
	s.R("findIndex", func() *s.S { return s.Each(nil) }),
	s.R("findLastIndex", func() *s.S { return s.Each(nil) }),
	s.R("some", func() *s.S { return s.Each(nil) }),
	s.R("every", func() *s.S { return s.Each(nil) }),
	s.R("reduce", s.Fold),
	s.R("reduceRight", s.Fold),
	s.R("at", func() *s.S { return s.ReadElem(1) }),
	s.R("slice", func() *s.S { return s.Elements(2, s.Self.Elem()) }),
	// concat's items are arrays (their elements are appended) or values (appended themselves)
	s.R("concat", func() *s.S { return s.Elements(1, s.Self.Elem(), s.A0, s.A0.Elem()).Variadic() }),
	s.R("indexOf", func() *s.S { return s.Test(2) }),
	s.R("lastIndexOf", func() *s.S { return s.Test(2) }),
	s.R("includes", func() *s.S { return s.Test(2) }),
	// join's separator appears between the elements in the result
	s.R("join", func() *s.S { return s.Pure(1, s.Self.Elem(), s.A0) }),
	s.R("toString", func() *s.S { return s.Pure(0, s.Self.Elem()) }),
	s.R("toLocaleString", func() *s.S { return s.Pure(2, s.Self.Elem()) }),
	s.R("keys", func() *s.S { return s.Sig(0).Fresh() }),
	s.R("values", func() *s.S { return s.Elements(0, s.Self.Elem()) }),
	s.R("[Symbol.iterator]", func() *s.S { return s.Elements(0, s.Self.Elem()) }),
	// entries' pairs are [index, element]
	s.R("entries", func() *s.S { return s.Sig(0).Fresh().Into(s.R0.Elem().Elem(), s.Self.Elem()) }),
	// flat(depth) lifts nested elements; below two levels (depth > 1) no endpoint names them: Open
	s.R("flat", func() *s.S { return s.Sig(1).Fresh().Into(s.R0.Elem(), s.Self.Elem(), s.Self.Elem().Elem()).Open() }),
	s.R("toReversed", func() *s.S { return s.Elements(0, s.Self.Elem()) }),
	s.R("toSorted", func() *s.S { return s.Compare().Fresh().Into(s.R0.Elem(), s.Self.Elem()) }),
	s.R("toSpliced", func() *s.S { return s.Elements(3, s.Self.Elem(), s.A2).Variadic() }),
	s.R("with", func() *s.S { return s.Elements(2, s.Self.Elem(), s.A1).Throws() }), // RangeError on a bad index
}

// Array members that change the receiver (inventory S04, S12: which return the receiver is stated per member).
var arrayWrite = []s.Row{
	s.R("push", func() *s.S { return s.Insert(1, s.A0).Variadic() }),    // returns the new length, not the receiver
	s.R("unshift", func() *s.S { return s.Insert(1, s.A0).Variadic() }), // likewise
	s.R("pop", func() *s.S { return s.Remove(0) }),
	s.R("shift", func() *s.S { return s.Remove(0) }),
	s.R("splice", func() *s.S {
		return s.Sig(3).Variadic().Fresh().Into(s.R0.Elem(), s.Self.Elem()).Into(s.Self.Elem(), s.A2).Clears(s.Self.Elem())
	}),
	// sort and reverse permute the elements in place
	s.R("sort", func() *s.S { return s.Compare().Alias(s.Self).Into(s.Self.Elem(), s.Self.Elem()) }),
	s.R("reverse", func() *s.S { return s.Sig(0).Alias(s.Self).Into(s.Self.Elem(), s.Self.Elem()) }),
	s.R("fill", func() *s.S { return s.Sig(3).Alias(s.Self).Into(s.Self.Elem(), s.A0) }),
	s.R("copyWithin", func() *s.S { return s.Sig(3).Alias(s.Self).Into(s.Self.Elem(), s.Self.Elem()) }),
}

// ArrayConstructor statics.
var arrayStatic = []s.Row{
	s.R("isArray", func() *s.S { return s.Test(1) }),
	// from(items, fn, thisArg): fn runs per element with (element, index) and thisArg as its this
	s.R("from", func() *s.S {
		return s.Sig(3).Fresh().Into(s.R0.Elem(), s.A0.Elem()).Calls(c.Callback{Function: s.A1, When: c.WhenEach, This: s.T(c.Pass(s.A2)),
			Params: []c.Passed{c.Pass(s.A0.Elem()), c.Made()}, Results: s.Ret(s.P(s.R0.Elem())), If: c.Arity(s.A1, c.FormFunction)})
	}),
	s.R("of", func() *s.S { return s.Elements(1, s.A0).Variadic() }),
	s.R("fromAsync", func() *s.S { return s.Async(3, s.A0.Elem()).Open() }),
}

func arrayEntries() []c.Entry {
	out := append(rules(arrayRead, "Array", "ReadonlyArray"), rules(arrayWrite, "Array")...)
	out = append(out, rules(arrayStatic, "ArrayConstructor")...)
	// Array(...items) and new Array(...items): the items are the elements (a single number is a length instead, and
	// a negative or fractional one throws RangeError)
	return append(out,
		c.Rule(g("Array"), s.Elements(1, s.A0).Variadic().Throws().Entry()),
		c.Rule(ctor("Array"), s.Sig(1).Variadic().Void().Into(s.Self.Elem(), s.A0).Throws().Entry()))
}
