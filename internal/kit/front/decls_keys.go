package front

import (
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
)

// KeyText is a callable's name in the unit's records: its owner and name, with an overload's parameter signature; a
// later def of a name its owner defines more than once with no signature to tell them apart (Python's redefinitions,
// a property's setter) adds @ and its ordinal, so its parameters and closures are its own.
func KeyText(f *ctree.Func) string {
	key := f.Name
	if f.Owner != "" {
		key = f.Owner + "." + f.Name
	}
	if f.Sig == "" && f.Ord > 0 {
		return key + "@" + strconv.FormatUint(uint64(f.Ord), 10)
	}
	return key + f.Sig
}

// keyID is the text the keys of a callable's receiver, parameters, result and closures hash: KeyText, made one to
// one where KeyText is not. A method's text is its owner, '.', and its name; a function whose own name holds a '.'
// (a Python module's function: m of module p.X is named p.X.m) reads exactly like the method m of an owner p.X (a
// class X of package p), so its text ends with freeMark, which no name or signature ends with: the two are two
// declarations, and neither's parameters, result or closures share a key with the other's. Names and receivers as
// the records print them stay KeyText.
func keyID(f *ctree.Func) string {
	if f.Owner == "" && strings.Contains(f.Name, ".") {
		return KeyText(f) + freeMark
	}
	return KeyText(f)
}

// freeMark ends the key text of a function whose name holds the owner joiner (keyID).
const freeMark = "\x00"

// closureName is a closure's callable name: its enclosing callable's key text, then # and its ordinal.
func closureName(top string, ord uint32) string {
	return top + "#" + strconv.FormatUint(uint64(ord), 10)
}
