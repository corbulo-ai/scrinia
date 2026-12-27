package tree_sitter_javascript

// #cgo CFLAGS: -std=c11 -fPIC -I../../src
// #include "../../src/parser.c"
// #if __has_include("scanner_source.inc")
// #include "scanner_source.inc"
// #endif
import "C"

import "unsafe"

// Get the tree-sitter Language for this grammar.
func Language() unsafe.Pointer {
	return unsafe.Pointer(C.tree_sitter_javascript())
}
