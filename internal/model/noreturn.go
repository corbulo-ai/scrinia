package model

// NoReturnExport is a build unit's never-returns export: one row per callable the unit owns that never returns (and
// that the catalogue does not already name), with how it leaves, sorted by key then declaration. The key of a
// callable a static call can name is its call key: the KeyHash of its StableKey without the presence condition, the
// key a static call's symbol names. No static call names a closure (it is reached through its function value), so
// a closure's key is its declaration key. Units whose code names these callables read the export as an input, by
// digest.
type NoReturnExport struct {
	Key  []KeyHash      // call key of the callable (a closure: its declaration key)
	Decl []KeyHash      // the callable's declaration key (its StableKey with the presence condition): its identity
	Kind []NoReturnKind // how it leaves
	Cond []Span         // per row: the declaration's presence condition as conjuncts, a run of Conj (empty: none)
	Conj []KeyHash      // conjunct keys: each a StableKey naming only one conjunct's canonical condition
	// Recover are the call keys of the unit's callables whose body calls recover itself, sorted: deferred, such a
	// callable may stop a panic. Every other callable of the unit does not.
	Recover []KeyHash
	// RecoverAlways are the call keys among Recover whose body stops every panic when deferred: a recover in its entry
	// block (on every path through it) and no panic exit of its own, sorted.
	RecoverAlways []KeyHash
}

// NoReturnPartFacts are the never-returns facts the static calls of one body part of a build unit name: the
// callees that never return (the unit's own callables, those of the units it names, the catalogue's), and the
// callees whose status is unknown because the never-returns unit holding them failed (Kind LeaveInvalid), sorted
// by call key. A callee that never returns carries the presence condition of the declaration the unit's view binds:
// a call cuts only in a body whose own condition implies it. They are the derive part's input.
type NoReturnPartFacts struct {
	Part   uint32         // the part's position among the unit's parts
	Key    []KeyHash      // call key of the callee
	Kind   []NoReturnKind // how it leaves; Invalid: unknown
	Reason []Reason       // per row: why the status is unknown (an Invalid row); ReasonInvalid otherwise
	Cond   []Span         // per row: the callee's presence condition as conjuncts, a run of Conj (empty: none)
	Conj   []KeyHash      // conjunct keys (NoReturnExport.Conj)
	// Recover are the named callees the part's bodies defer whose body is known to call recover itself, sorted by
	// call key. A deferred callee in neither Recover nor NoRecover may stop a panic (a library callee, a function
	// value).
	Recover []KeyHash
	// NoRecover are the named callees the part's bodies defer whose body is known not to call recover (a repository
	// callable's), sorted by call key.
	NoRecover []KeyHash
	// RecoverAlways are the callees among Recover known to stop every panic when deferred
	// (NoReturnExport.RecoverAlways), sorted by call key.
	RecoverAlways []KeyHash
	Digest        Hash // canonical digest of the rows (the derive part's key)
}
