package solidity

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// hashedText is the text whose Keccak-256 the expression e is, where it is written in it: keccak256("PAUSER"), or the
// same bytes handed on as they are by bytes("PAUSER") or abi.encodePacked("PAUSER"). A constant so initialised is how a
// contract names a role, and an event of a run names the role by the hash. The names are the language's: a function of
// the contract's own is no compile-time constant, so solc admits none in a constant's initialiser.
func (w *walker) hashedText(e treesitter.Node) (string, bool) {
	name, arg, ok := w.callOfOne(e)
	if !ok || name != "keccak256" {
		return "", false
	}
	if inner, of, ok := w.callOfOne(arg); ok && (inner == "bytes" || inner == "abi.encodePacked") {
		arg = of
	}
	if w.kind(arg) != "string_literal" {
		return "", false
	}
	return w.stringText(arg), true
}

// callOfOne is what the call or conversion e names, as written without spaces, and its one argument; ok false for any
// other expression.
func (w *walker) callOfOne(e treesitter.Node) (name string, arg treesitter.Node, ok bool) {
	e = w.operand(e)
	if k := w.kind(e); k != "call_expression" && k != "type_cast_expression" {
		return "", e, false
	}
	n := 0
	for i := range e.NamedChildCount() {
		c, _ := e.NamedChild(i)
		switch {
		case w.kind(c) == "comment":
		case name == "":
			name = strings.Join(strings.Fields(w.text(c)), "")
		default:
			arg = w.operand(c)
			n++
		}
	}
	return name, arg, n == 1
}

// operand is the expression below the grammar's wrappers of it.
func (w *walker) operand(e treesitter.Node) treesitter.Node {
	for k := w.kind(e); (k == "expression" || k == "call_argument") && e.NamedChildCount() == 1; k = w.kind(e) {
		e, _ = e.NamedChild(0)
	}
	return e
}

// stringText is the text of a string literal, its adjacent parts joined and their escapes decoded.
func (w *walker) stringText(e treesitter.Node) string {
	var b strings.Builder
	for i := range e.NamedChildCount() {
		if c, ok := e.NamedChild(i); ok && w.kind(c) == "string" {
			b.WriteString(decodeString(w.text(c)))
		}
	}
	return b.String()
}
