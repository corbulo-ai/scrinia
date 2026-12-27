package ctree

// Written is where a node's own token was written: in the file the node stands in (Macro ""), directly or as an
// argument a macro invocation written there passes, or by the definition of macro Macro.
type Written struct {
	Macro string // the macro whose definition spells the token; "" for a token written in the file
	File  string // the repository-relative file of that definition; "" outside the repository
	At    uint32 // the token's offset in File
	Line  uint32 // the token's line in File
	// Expansion tells the expansions of one callable apart: the nodes of one expansion of a macro share it
	Expansion uint32
}

// InFile is where a node written in its file was written.
var InFile = &Written{}
