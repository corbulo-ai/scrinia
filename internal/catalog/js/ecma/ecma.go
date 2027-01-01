// Package ecma is the catalogue of the ECMAScript globals (tier Standard, LIB-3): Array, Object, String, Number,
// Math, JSON, Promise, Map, Set, WeakMap, WeakSet, WeakRef, Date, RegExp, Error, Symbol, Reflect, Function
// and the global functions, keyed under the environment-globals module (shape.Global).
//
// Standard behaviour of TypeScript/JavaScript has no source in the language to compute from (LIB-4): the engines'
// built-ins are host code (C++, Torque). So these contracts are written by hand, and any Standard callee without a
// contract is a typed gap with reason Runtime (the Standard tier), never an assumed pass-through.
//
// Keys: a global function is (globalThis, "", name); a member is
// keyed on the lib.d.ts interface that declares it, so xs.map(f) with xs: T[] is (globalThis, Array, map) and the
// static Array.from is (globalThis, ArrayConstructor, from); a constructor (new X) is (globalThis, X, constructor),
// a contract of the constructor run on the new object as its receiver.
package ecma

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// Package is the ECMAScript globals catalogue package.
var Package = &c.Package{ID: 34, Name: "ecmascript", Standard: true, Paths: []string{s.Global},
	Entries: entries(), Cells: []c.Cell{{Name: s.Global + ".Promise#rejection", Rejection: true,
		Source: "ECMA-262 §27.2.6 Properties of Promise Instances: [[PromiseResult]] holds the rejection reason of a rejected promise; " +
			"§27.7.5.3 Await: a rejected promise's reason is thrown at the await"}}}

func entries() []c.Entry {
	var out []c.Entry
	for _, part := range [][]c.Entry{arrayEntries(), objectEntries(), stringEntries(), numberEntries(), jsonEntries(),
		promiseEntries(), collectionEntries(), dateRegexpEntries(), errorEntries(), reflectEntries(), codeEntries()} {
		out = append(out, part...)
	}
	return out
}

func g(name string) c.Callee       { return c.Fn(s.Global, name) }
func m(recv, name string) c.Callee { return c.M(s.Global, recv, name) }

// ctor is the constructor of the global class named recv.
func ctor(recv string) c.Callee { return m(recv, "constructor") }

// rules states each row for every receiver type that declares the member, in row order; each rule's source is its
// row's line.
func rules(rows []s.Row, recvs ...string) []c.Entry {
	var out []c.Entry
	for _, r := range rows {
		for _, recv := range recvs {
			out = append(out, r.Rule(m(recv, r.Name)))
		}
	}
	return out
}
