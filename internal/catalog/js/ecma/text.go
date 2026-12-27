package ecma

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// String members (the receiver is the string; inventory S06). Only arguments whose characters appear in the result
// are content: a position, a length, a pattern or a locale is not.
var stringProto = []s.Row{
	s.R("toUpperCase", func() *s.S { return s.Text(0).Deterministic(caseCite("touppercase")) }),
	s.R("toLowerCase", func() *s.S { return s.Text(0).Deterministic(caseCite("tolowercase")) }),
	s.R("toLocaleUpperCase", func() *s.S { return s.Text(1).Throws() }), // RangeError on a bad locale
	s.R("toLocaleLowerCase", func() *s.S { return s.Text(1).Throws() }),
	s.R("trim", func() *s.S { return s.Text(0).Deterministic(trimCite("trim", "start+end")) }),
	s.R("trimStart", func() *s.S { return s.Text(0).Deterministic(trimCite("trimstart", "start")) }),
	s.R("trimEnd", func() *s.S { return s.Text(0).Deterministic(trimCite("trimend", "end")) }),
	s.R("normalize", func() *s.S { return s.Text(1).Throws() }), // RangeError on a bad form
	s.R("slice", func() *s.S { return s.Text(2) }),
	s.R("substring", func() *s.S { return s.Text(2) }),
	s.R("substr", func() *s.S { return s.Text(2) }),
	s.R("at", func() *s.S { return s.Text(1).Maybe() }),
	s.R("charAt", func() *s.S { return s.Text(1) }),
	s.R("repeat", func() *s.S { return s.Text(1).Throws() }),
	s.R("concat", func() *s.S { return s.Text(1, s.A0).Variadic() }),
	s.R("padStart", func() *s.S { return s.Text(2, s.A1) }),
	s.R("padEnd", func() *s.S { return s.Text(2, s.A1) }),
	// replace and replaceAll: the replacement is content; a function replacement is called per match with the match
	// (a part of the receiver) and its result is the content
	s.R("replace", replace),
	s.R("replaceAll", replace),
	s.R("split", func() *s.S { return s.Sig(2).Fresh().DeriveInto(s.R0.Elem(), s.Self) }),
	s.R("match", func() *s.S { return s.Sig(1).Fresh().Maybe().DeriveInto(s.R0.Elem(), s.Self) }),
	s.R("matchAll", func() *s.S { return s.Sig(1).Fresh().DeriveInto(s.R0.Elem(), s.Self).Throws() }),
	s.R("search", func() *s.S { return s.Test(1) }),
	s.R("indexOf", func() *s.S { return s.Test(2) }),
	s.R("lastIndexOf", func() *s.S { return s.Test(2) }),
	s.R("includes", func() *s.S { return s.Test(2) }),
	s.R("startsWith", func() *s.S { return s.Test(2) }),
	s.R("endsWith", func() *s.S { return s.Test(2) }),
	s.R("localeCompare", func() *s.S { return s.Test(3).Throws() }), // RangeError on a bad locale
	s.R("charCodeAt", func() *s.S { return s.Test(1) }),
	s.R("codePointAt", func() *s.S { return s.Test(1).Maybe() }),
	s.R("isWellFormed", func() *s.S { return s.Test(0) }),
	s.R("toWellFormed", func() *s.S { return s.Text(0) }),
	s.R("toString", func() *s.S { return s.Sig(0).Copy(s.Self) }),
	s.R("valueOf", func() *s.S { return s.Sig(0).Copy(s.Self) }),
	s.R("[Symbol.iterator]", func() *s.S { return s.Sig(0).Fresh().DeriveInto(s.R0.Elem(), s.Self) }),
}

// det is a Deterministic citation of the ECMAScript specification's section id (its stable anchor): the result is
// computed from the operands' values alone, for primitive operands (the declared types of the call's operands).
func det(section, claim string) string { return "ECMA-262@2024 sec-" + section + ": " + claim }

func caseCite(name string) string {
	return det("string.prototype."+name, "the receiver's code points mapped by the constant Unicode Default Case Conversion")
}

func trimCite(name, where string) string {
	return det("string.prototype."+name, "TrimString(receiver, "+where+"): a substring chosen by the constant WhiteSpace and LineTerminator sets")
}

func replace() *s.S {
	return s.Text(2, s.A1).Calls(c.Callback{Function: s.A1, When: c.WhenEach, Params: []c.Passed{c.PassDerived(s.Self)}, Results: s.Ret(s.P(s.R0))})
}

// StringConstructor statics and String(v).
var stringStatic = []s.Row{
	s.R("fromCharCode", func() *s.S { return s.Pure(1, s.A0).Variadic() }),
	s.R("fromCodePoint", func() *s.S { return s.Pure(1, s.A0).Variadic().Throws() }),
	// raw's content is the template object's raw strings, not its cooked ones
	s.R("raw", func() *s.S { return s.Pure(2, s.A0.At("raw").Elem(), s.A1).Variadic().Throws() }),
}

func stringEntries() []c.Entry {
	out := append(rules(stringProto, "String"), rules(stringStatic, "StringConstructor")...)
	// String(v) converts (calling v's toString, which the language's implicit call rows state)
	return append(out, c.Rule(g("String"), s.Pure(1, s.A0).Entry()))
}
