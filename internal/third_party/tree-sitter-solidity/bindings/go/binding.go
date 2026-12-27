// Package tree_sitter_solidity vendors the tree-sitter Solidity grammar
// (github.com/JoranHonig/tree-sitter-solidity v1.2.13, with the local
// precedence fix README.md describes). Upstream publishes no
// Go binding, so the generated parser is included here the same way the
// official tree-sitter grammar modules structure theirs: the generated
// parser.c is compiled via the cgo preamble. The grammar has no external
// scanner. See README.md for the upgrade procedure.
package tree_sitter_solidity

// #cgo CFLAGS: -std=c11 -fPIC
// #include "../../src/parser.c"
import "C"

import "unsafe"

// Language returns the tree-sitter language for Solidity.
func Language() unsafe.Pointer {
	return unsafe.Pointer(C.tree_sitter_solidity())
}
