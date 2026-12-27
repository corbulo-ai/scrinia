package ecma

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// ObjectConstructor statics: an object's member values are its Elem part, its member names its Keys part. The
// statics that take an object throw TypeError on null or undefined (ToObject, §20.1.2).
var objectStatic = []s.Row{
	s.R("keys", func() *s.S { return s.Sig(1).Fresh().Into(s.R0.Elem(), s.A0.Keys()).Throws() }),
	s.R("getOwnPropertyNames", func() *s.S { return s.Sig(1).Fresh().Into(s.R0.Elem(), s.A0.Keys()).Throws() }),
	s.R("values", func() *s.S { return s.Elements(1, s.A0.Elem()).Throws() }),
	// entries' pairs are [key, value]
	s.R("entries", func() *s.S { return s.Sig(1).Fresh().Into(s.R0.Elem().Elem(), s.A0.Elem(), s.A0.Keys()).Throws() }),
	// fromEntries reads each entry's [key, value]; a key becomes a property key (ToPropertyKey)
	s.R("fromEntries", func() *s.S {
		return s.Sig(1).Fresh().Into(s.R0.Elem(), s.A0.Elem().Elem()).Convert(s.R0.Keys(), s.A0.Elem().Elem()).Throws()
	}),
	// assign copies the sources' own members into the target and returns the target (inventory S05)
	s.R("assign", func() *s.S {
		return s.Sig(2).Variadic().Alias(s.A0).Into(s.A0.Elem(), s.A1.Elem()).Into(s.A0.Keys(), s.A1.Keys()).Throws()
	}),
	s.R("freeze", func() *s.S { return s.Sig(1).Alias(s.A0) }),
	s.R("seal", func() *s.S { return s.Sig(1).Alias(s.A0) }),
	s.R("preventExtensions", func() *s.S { return s.Sig(1).Alias(s.A0) }),
	s.R("isFrozen", func() *s.S { return s.Test(1) }),
	s.R("isSealed", func() *s.S { return s.Test(1) }),
	s.R("isExtensible", func() *s.S { return s.Test(1) }),
	s.R("is", func() *s.S { return s.Test(2) }),
	s.R("hasOwn", func() *s.S { return s.Test(2).Throws() }),
	// create's result reads the prototype's members through the prototype chain; a prototype that is neither an
	// object nor null throws TypeError
	s.R("create", func() *s.S { return s.Sig(2).Fresh().DeriveInto(s.R0.Elem(), s.A0.Elem(), s.A1.Elem()).Throws() }),
	s.R("getPrototypeOf", func() *s.S { return s.Pure(1, s.A0).Maybe() }),
	// a prototype or a property defined at run time makes the object's members dynamic (lang-typescript §4)
	s.R("setPrototypeOf", func() *s.S { return s.Sig(2).Alias(s.A0).Open() }),
	s.R("defineProperty", func() *s.S { return s.Sig(3).Alias(s.A0).DeriveInto(s.A0.Elem(), s.A2.Elem()).Open() }),
	s.R("defineProperties", func() *s.S { return s.Sig(2).Alias(s.A0).DeriveInto(s.A0.Elem(), s.A1.Elem()).Open() }),
	s.R("getOwnPropertyDescriptor", func() *s.S { return s.Sig(2).Fresh().Maybe().DeriveInto(s.R0.Elem(), s.A0.Elem()) }),
	// groupBy(items, fn): fn's result is the group's key (a property key: ToPropertyKey); each group is an array of
	// the elements
	s.R("groupBy", func() *s.S {
		return s.Sig(2).Fresh().Into(s.R0.Elem().Elem(), s.A0.Elem()).Calls(c.Callback{Function: s.A1, When: c.WhenEach,
			Params: []c.Passed{c.Pass(s.A0.Elem()), c.Made()}, Results: s.Ret(s.P(s.R0.Keys()))})
	}),
}

// Object.prototype members every object has.
var objectProto = []s.Row{
	s.R("hasOwnProperty", func() *s.S { return s.Test(1) }),
	s.R("isPrototypeOf", func() *s.S { return s.Test(1) }),
	s.R("propertyIsEnumerable", func() *s.S { return s.Test(1) }),
	s.R("toString", func() *s.S { return s.Sig(0) }),
	s.R("valueOf", func() *s.S { return s.Sig(0).Alias(s.Self) }),
}

func objectEntries() []c.Entry {
	out := append(rules(objectStatic, "ObjectConstructor"), rules(objectProto, "Object")...)
	// Object(v) and new Object(v): v itself when it is an object, a wrapper of a primitive otherwise
	return append(out, c.Rule(g("Object"), s.Sig(1).Copy(s.A0).Derive(s.A0).Entry()))
}
