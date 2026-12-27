// Package capacity is the one place the index declares limits and the only importer of the shared fan-out
// (the fanout module) and admission (platform/workadmission) helpers.
//
// A limit is either an output constant (fixed, versioned, the same on every machine: it may change what is stored,
// so it is part of every unit key through Version) or a scheduling value derived from the run's claim and width
// (it changes only speed and memory, never output). Every limit is a named entry with what it bounds and
// how its value is derived, and the run report prints the effective table (CF3, CF4).
package capacity
