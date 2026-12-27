package model

// UsingFlags are boolean properties of a using-for row.
type UsingFlags uint8

// Using-for flags.
const (
	UsingGlobal UsingFlags = 1 << iota // applies wherever the target type is visible, not only in its scope
)

// UsingFor is a file fragment's table of member attachments: functions of a library, or single functions, callable
// as members of a target type (`x.f(y)` calls `f(x, y)`), or implementing an operator on it. One row per library or
// function attached.
type UsingFor struct {
	Scope    []DeclIx       // the type declaration or namespace (a Solidity library) whose code the attachment applies in; NoDecl for the whole file
	Attached []SymIx        // the library (its functions) or the function attached
	Op       []OperatorKind // the operator the function implements; OperatorInvalid for a member attachment
	Target   []TypeIx       // the type the members attach to; NoType for every type
	Flags    []UsingFlags   // flags
}
