package tree_sitter

/*
#cgo CFLAGS: -Iinclude -Isrc -std=c11 -D_POSIX_C_SOURCE=200112L -D_DEFAULT_SOURCE
#include <tree_sitter/api.h>
#include "language.h"
*/
import "C"

// Local patch (PATCHES.md, "Public node kinds").

// PublicNodeKindId returns the id nodes of kind id report: several ids can share one name and
// type (aliases and duplicated rules), and [Node.KindId] returns the one they map to, which is
// not always the lowest.
func (l *Language) PublicNodeKindId(id uint16) uint16 {
	return uint16(C.ts_language_public_symbol(l.Inner, C.TSSymbol(id)))
}
