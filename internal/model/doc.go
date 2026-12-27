// Package model is the ontology of the index: the single definition of every record the index stores, what each
// record and edge means, and the identities that join them.
//
// Every stored record is a table of typed columns (a struct of slices of fixed-size, pointer-free values). The
// in-memory fragment a translator produces and the bytes the store maps are the same columns, so there is no second
// definition to drift from this one. Kinds are Go enums whose zero value is Invalid; strings live only in a Strings
// pool and are referenced by StrIx.
//
// Bodies are function-relative: indices inside a Body count rows of that Body, sites count bytes from the callable's
// start, and anything outside the function is reached through the Body's own symbol table. Ref (build unit number,
// local number) appears only in links and indexes.
//
// REFERENCE.md in this directory is generated from this package and lists every type, enum value and primitive.
package model

//go:generate go run ../internal/modelgen
