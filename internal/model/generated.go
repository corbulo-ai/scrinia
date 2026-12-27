package model

// GeneratedFrom are a build unit's generated files with the input each was generated from (primitive W15, edge
// EdgeDGeneratedFrom), as the language package read it: named by the file's header (BasisSyntax) or given by a
// naming rule (BasisConvention). Exact when the input is a file of the checkout; Open (MissingDependency) when the
// header names a file that is not.
type GeneratedFrom struct {
	File   []uint32       // the generated file's ordinal in its unit
	Input  []StrIx        // the input file's path in the checkout
	Basis  []Basis        // how the input is known
	Compl  []Completeness // whether the input is in the checkout
	Reason []Reason       // why Open
}
