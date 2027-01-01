// Package javastd is the catalogue of the JDK's collections, Optional and String as Java programs call them
// (lang/java names a JDK method java:<package>.<class>.<name>(<erased parameter types>), each overload its own
// callee, under the class that declares it: a call through an ArrayList-typed value names ArrayList's add, one
// through a List-typed value List's). It states where values go: an element added to a collection is an element of
// it, an element taken out is the result, a map's key and value go to its keys and its elements, a string made from
// strings is derived from them; System.getenv reads the environment.
//
// The Java front end gathers a variable-arity call's trailing arguments into an array literal (lang/java args), so
// List.of(E...) and Arrays.asList(T...) take an array whose elements are the list's.
package javastd

import (
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	util   = "java:java.util"
	lang   = "java:java.lang"
	obj    = "java.lang.Object"
	source = "Java SE 21 API: java.util (Collection, List, Set, Deque, Map and their implementations, Optional, " +
		"Arrays), java.lang.String, java.util.regex (Pattern, Matcher), java.net (URLDecoder, URLEncoder)"
)

// Package is the JDK values catalogue package.
var Package = &c.Package{ID: 328, Name: "javastd", Entries: entries()}

var (
	a0, a1 = c.Arg(0), c.Arg(1)
	self   = c.Recv()
	r0     = c.Res(0)
)

// method is one method's rule: its name and erased parameter types, its result, where values go, whether it may
// throw (an index out of range, an empty Optional).
type method struct {
	sig    string
	result *c.Result
	flows  []c.Flow
	panics bool
}

func copyTo(to c.Endpoint, from ...c.Endpoint) []c.Flow {
	var out []c.Flow
	for _, f := range from {
		out = append(out, c.Flow{From: f, To: to, How: c.HowCopy})
	}
	return out
}

func deriveTo(to c.Endpoint, from ...c.Endpoint) []c.Flow {
	var out []c.Flow
	for _, f := range from {
		out = append(out, c.Flow{From: f, To: to, How: c.HowDerived})
	}
	return out
}

// params is the parameter count of an erased signature "name(a,b)".
func params(sig string) uint8 {
	_, in, _ := strings.Cut(sig, "(")
	in = strings.TrimSuffix(in, ")")
	if in == "" {
		return 0
	}
	return uint8(strings.Count(in, ",") + 1)
}

func entries() []c.Entry {
	made := &c.Result{Slot: 0, Nil: c.NilNever}  // a value the method makes
	maybe := &c.Result{Slot: 0, Nil: c.NilMaybe} // an element, which may be null, or null for none
	flag := &c.Result{Slot: 0, Nil: c.NilNever}  // a boolean or a count
	// the collections' own: adding and taking out elements
	collection := []method{
		{sig: "add(" + obj + ")", result: flag, flows: copyTo(self.Elem(), a0)},
		{sig: "addAll(java.util.Collection)", result: flag, flows: copyTo(self.Elem(), a0.Elem())},
		{sig: "iterator()", result: made, flows: copyTo(r0.Elem(), self.Elem())},
		{sig: "toArray()", result: made, flows: copyTo(r0.Elem(), self.Elem())},
	}
	list := append([]method{
		{sig: "add(int," + obj + ")", flows: copyTo(self.Elem(), a1)},
		{sig: "get(int)", result: maybe, flows: copyTo(r0, self.Elem()), panics: true},
		{sig: "set(int," + obj + ")", result: maybe, flows: append(copyTo(r0, self.Elem()), copyTo(self.Elem(), a1)...), panics: true},
		{sig: "remove(int)", result: maybe, flows: copyTo(r0, self.Elem()), panics: true},
		{sig: "getFirst()", result: maybe, flows: copyTo(r0, self.Elem()), panics: true},
		{sig: "getLast()", result: maybe, flows: copyTo(r0, self.Elem()), panics: true},
		{sig: "subList(int,int)", result: made, flows: copyTo(r0.Elem(), self.Elem()), panics: true},
	}, collection...)
	deque := append([]method{
		{sig: "push(" + obj + ")", flows: copyTo(self.Elem(), a0)},
		{sig: "offer(" + obj + ")", result: flag, flows: copyTo(self.Elem(), a0)},
		{sig: "addFirst(" + obj + ")", flows: copyTo(self.Elem(), a0)},
		{sig: "addLast(" + obj + ")", flows: copyTo(self.Elem(), a0)},
		{sig: "pop()", result: maybe, flows: copyTo(r0, self.Elem()), panics: true},
		{sig: "poll()", result: maybe, flows: copyTo(r0, self.Elem())},
		{sig: "peek()", result: maybe, flows: copyTo(r0, self.Elem())},
		{sig: "getFirst()", result: maybe, flows: copyTo(r0, self.Elem()), panics: true},
		{sig: "getLast()", result: maybe, flows: copyTo(r0, self.Elem()), panics: true},
	}, collection...)
	maps := []method{
		{sig: "put(" + obj + "," + obj + ")", result: maybe, flows: append(append(copyTo(r0, self.Elem()), copyTo(self.Keys(), a0)...), copyTo(self.Elem(), a1)...)},
		{sig: "putIfAbsent(" + obj + "," + obj + ")", result: maybe, flows: append(append(copyTo(r0, self.Elem()), copyTo(self.Keys(), a0)...), copyTo(self.Elem(), a1)...)},
		{sig: "putAll(java.util.Map)", flows: append(copyTo(self.Keys(), a0.Keys()), copyTo(self.Elem(), a0.Elem())...)},
		{sig: "get(" + obj + ")", result: maybe, flows: copyTo(r0, self.Elem())},
		{sig: "getOrDefault(" + obj + "," + obj + ")", result: maybe, flows: copyTo(r0, self.Elem(), a1)},
		{sig: "remove(" + obj + ")", result: maybe, flows: copyTo(r0, self.Elem())},
		{sig: "keySet()", result: made, flows: copyTo(r0.Elem(), self.Keys())},
		{sig: "values()", result: made, flows: copyTo(r0.Elem(), self.Elem())},
		{sig: "entrySet()", result: made, flows: deriveTo(r0.Elem(), self.Keys(), self.Elem())},
	}
	types := []struct {
		pkg     string
		classes []string
		methods []method
	}{
		{util, []string{"Collection", "Set", "HashSet", "LinkedHashSet", "TreeSet", "AbstractCollection"}, collection},
		{util, []string{"List", "ArrayList", "LinkedList", "AbstractList"}, list},
		{util, []string{"Deque", "Queue", "ArrayDeque"}, deque},
		{util, []string{"Map", "HashMap", "LinkedHashMap", "TreeMap", "AbstractMap"}, maps},
		{"java:java.util.concurrent", []string{"ConcurrentHashMap", "ConcurrentMap"}, maps},
		{util, []string{"Iterator", "ListIterator"}, []method{{sig: "next()", result: maybe, flows: copyTo(r0, self.Elem()), panics: true}}},
		{util, []string{"Map$Entry"}, []method{{sig: "getKey()", result: maybe, flows: deriveTo(r0, self)},
			{sig: "getValue()", result: maybe, flows: deriveTo(r0, self)}}},
		{util, []string{"Optional"}, []method{
			{sig: "get()", result: made, flows: copyTo(r0, self.Elem()), panics: true},
			{sig: "orElseThrow()", result: made, flows: copyTo(r0, self.Elem()), panics: true},
			{sig: "orElse(" + obj + ")", result: maybe, flows: copyTo(r0, self.Elem(), a0)},
		}},
		{lang, []string{"String"}, []method{
			{sig: "trim()", result: made, flows: deriveTo(r0, self)},
			{sig: "strip()", result: made, flows: deriveTo(r0, self)},
			{sig: "toLowerCase()", result: made, flows: deriveTo(r0, self)},
			{sig: "toUpperCase()", result: made, flows: deriveTo(r0, self)},
			{sig: "substring(int)", result: made, flows: deriveTo(r0, self), panics: true},
			{sig: "substring(int,int)", result: made, flows: deriveTo(r0, self), panics: true},
			{sig: "concat(java.lang.String)", result: made, flows: deriveTo(r0, self, a0)},
			{sig: "replace(java.lang.CharSequence,java.lang.CharSequence)", result: made, flows: deriveTo(r0, self, a1)},
			{sig: "replace(char,char)", result: made, flows: deriveTo(r0, self, a1)},
			{sig: "split(java.lang.String)", result: made, flows: deriveTo(r0.Elem(), self), panics: true},
			{sig: "split(java.lang.String,int)", result: made, flows: deriveTo(r0.Elem(), self), panics: true},
			{sig: "stripLeading()", result: made, flows: deriveTo(r0, self)},
			{sig: "stripTrailing()", result: made, flows: deriveTo(r0, self)},
			{sig: "toLowerCase(java.util.Locale)", result: made, flows: deriveTo(r0, self)},
			{sig: "toUpperCase(java.util.Locale)", result: made, flows: deriveTo(r0, self)},
			// the replacement is content, the pattern is not; a pattern that is none throws (PatternSyntaxException)
			{sig: "replaceAll(java.lang.String,java.lang.String)", result: made, flows: deriveTo(r0, self, a1), panics: true},
			{sig: "replaceFirst(java.lang.String,java.lang.String)", result: made, flows: deriveTo(r0, self, a1), panics: true},
			{sig: "toString()", result: made, flows: copyTo(r0, self)},
			{sig: "formatted(java.lang.Object[])", result: made, flows: deriveTo(r0, self, a0.Elem())},
		}},
		// a pattern holds the text it is made of, a matcher the text it looks at, and its groups are parts of that
		{"java:java.util.regex", []string{"Pattern"}, []method{
			{sig: "matcher(java.lang.CharSequence)", result: made, flows: deriveTo(r0, a0)},
			{sig: "pattern()", result: made, flows: deriveTo(r0, self)},
		}},
		{"java:java.util.regex", []string{"Matcher"}, []method{
			{sig: "matches()", result: flag}, {sig: "find()", result: flag}, {sig: "lookingAt()", result: flag},
			{sig: "group()", result: made, flows: deriveTo(r0, self), panics: true},
			{sig: "group(int)", result: maybe, flows: deriveTo(r0, self), panics: true},
			{sig: "group(java.lang.String)", result: maybe, flows: deriveTo(r0, self), panics: true},
			{sig: "replaceAll(java.lang.String)", result: made, flows: deriveTo(r0, self, a0), panics: true},
			{sig: "replaceFirst(java.lang.String)", result: made, flows: deriveTo(r0, self, a0), panics: true},
		}},
	}
	var out []c.Entry
	for _, t := range types {
		for _, class := range t.classes {
			for _, m := range t.methods {
				s := &c.Summary{Params: params(m.sig), Complete: true, Flows: m.flows, Panics: m.panics}
				if m.result != nil {
					s.NResults, s.Results = 1, []c.Result{*m.result}
				}
				out = append(out, c.Rule(c.M(t.pkg, class, m.sig), c.Entry{Summary: s, Source: source}))
			}
		}
	}
	// the factories: a list, set or Optional made of the arguments, a string made of the arguments
	static := func(pkg, class, sig string, s *c.Summary) c.Entry {
		s.Params, s.Complete, s.NResults = params(sig), true, 1
		return c.Rule(c.M(pkg, class, sig), c.Entry{Summary: s, Source: source})
	}
	fresh := func(flows ...c.Flow) *c.Summary {
		return &c.Summary{Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}, Flows: flows}
	}
	mayThrow := func(s *c.Summary) *c.Summary {
		s.Panics = true
		return s
	}
	for _, class := range []string{"List", "Set"} {
		out = append(out, static(util, class, "of(java.lang.Object[])", fresh(copyTo(r0.Elem(), a0.Elem())...)))
		args := ""
		var from []c.Endpoint
		for n := range 10 {
			if n > 0 {
				args += ","
			}
			args += obj
			from = append(from, c.Arg(uint8(n)))
			out = append(out, static(util, class, "of("+args+")", fresh(copyTo(r0.Elem(), from...)...)))
		}
		out = append(out, static(util, class, "copyOf(java.util.Collection)", fresh(copyTo(r0.Elem(), a0.Elem())...)))
	}
	out = append(out,
		static(util, "Arrays", "asList(java.lang.Object[])", fresh(copyTo(r0.Elem(), a0.Elem())...)),
		static(util, "Optional", "of("+obj+")", fresh(copyTo(r0.Elem(), a0)...)),
		static(util, "Optional", "ofNullable("+obj+")", fresh(copyTo(r0.Elem(), a0)...)),
		static(lang, "String", "valueOf("+obj+")", fresh(deriveTo(r0, a0)...)),
		static("java:java.util.regex", "Pattern", "compile(java.lang.String)", mayThrow(fresh(deriveTo(r0, a0)...))),
		static("java:java.util.regex", "Pattern", "compile(java.lang.String,int)", mayThrow(fresh(deriveTo(r0, a0)...))),
		static("java:java.net", "URLDecoder", "decode(java.lang.String,java.lang.String)", mayThrow(fresh(deriveTo(r0, a0)...))),
		static("java:java.net", "URLDecoder", "decode(java.lang.String,java.nio.charset.Charset)", mayThrow(fresh(deriveTo(r0, a0)...))),
		static("java:java.net", "URLEncoder", "encode(java.lang.String,java.lang.String)", mayThrow(fresh(deriveTo(r0, a0)...))),
		static("java:java.net", "URLEncoder", "encode(java.lang.String,java.nio.charset.Charset)", fresh(deriveTo(r0, a0)...)),
		static(lang, "String", "format(java.lang.String,java.lang.Object[])", fresh(deriveTo(r0, a0, a1.Elem())...)),
		static(lang, "String", "join(java.lang.CharSequence,java.lang.CharSequence[])", fresh(deriveTo(r0, a0, a1.Elem())...)),
		static(lang, "String", "join(java.lang.CharSequence,java.lang.Iterable)", fresh(deriveTo(r0, a0, a1.Elem())...)),
		// System.getenv(name): the value of the environment variable name names, from outside the program, or null
		// when it is not set
		c.Rule(c.M(lang, "System", "getenv(java.lang.String)"), c.Entry{Labels: []model.LabelKind{model.LabelEnvRead},
			Summary: &c.Summary{Params: 1, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}},
				Externals: []c.External{{To: r0, Source: model.InputEnv}}},
			Wiring: []c.Wiring{{Kind: c.WireConfigEnv, Path: &a0, Handler: &r0}},
			Source: "Java SE 21 API: java.lang.System.getenv(String) (the value of the variable, or null if the variable is not defined)"}))
	return out
}
