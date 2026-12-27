package store

import "github.com/corbulo-ai/scrinia/internal/model"

// NoReturnScan is a body part's facts for derive's never-returns unit of its build unit: per callable of the part,
// its call key, its blocks (exit kind, successors), each block's direct calls of named functions in op order and the
// calls it defers, and which callables call recover themselves.
type NoReturnScan struct {
	Fns           NoReturnFns
	Conj          []model.KeyHash // conjunct keys of the callables' presence conditions (model.NoReturnExport.Conj)
	Blocks        NoReturnBlocks
	Succ          []uint32 // successor blocks (callable-relative), runs of Blocks.Succ
	Calls         []model.KeyHash
	Pkgs          []model.KeyHash // per call: the callee's package key (derive.PkgKey)
	Defers        []model.KeyHash // deferred callees: a named function's call key, a closure's declaration key; zero: a function value
	DeferPkgs     []model.KeyHash // per deferred callee: a named function's package key; zero otherwise
	Recover       []uint32        // positions in Fns of the callables whose body calls recover itself
	RecoverAlways []uint32        // positions in Fns of those (among Recover) whose body stops every panic when deferred
	Lazy          []uint32        // positions in Fns of the callables whose call runs nothing of their body (model.LazyCall)
}

// NoReturnFns are the scanned callables: identity in the solve (model.NoReturnExport.Key), declaration key and their
// blocks (a run of NoReturnScan.Blocks).
type NoReturnFns struct {
	Key    []model.KeyHash
	Decl   []model.KeyHash
	Cond   []model.Span // the callable's presence condition as conjuncts, a run of NoReturnScan.Conj
	Blocks []model.Span
}

// NoReturnBlocks are a callable's blocks in order.
type NoReturnBlocks struct {
	Exit   []model.ExitKind
	Succ   []model.Span // run of NoReturnScan.Succ
	Calls  []model.Span // run of NoReturnScan.Calls: the call keys of the block's direct calls in op order
	Defers []model.Span // run of NoReturnScan.Defers: the callees of the block's deferred calls in op order
	Catch  []uint32     `none:"index"` // the block a raise in it goes to first (callable-relative: its protecting region's catcher); NoIndex when it leaves the callable
}
