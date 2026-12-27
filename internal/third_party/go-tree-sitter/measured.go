package tree_sitter

/*
#cgo CFLAGS: -Iinclude -Isrc -std=c11 -D_POSIX_C_SOURCE=200112L -D_DEFAULT_SOURCE
#cgo darwin CFLAGS: -D_DARWIN_C_SOURCE
#include <tree_sitter/api.h>
#include "allocator.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"
)

// Local patch (PATCHES.md, "Measured parse").

// LanguageFunc is the signature of a grammar binding's language constructor (for example
// tree_sitter_x.Language). Code that does not import unsafe can hold and pass one; [NewLanguage]
// takes its result.
type LanguageFunc func() unsafe.Pointer

// ParseMemory is the C heap a measured parse used, in the C allocator's usable bytes.
type ParseMemory struct {
	// Retained is what the parse still holds when it returns: exactly the returned tree, since
	// the parser is created and deleted inside the measured call.
	Retained int64
	// Peak is the high-water mark of the parse: the parser's working set and the tree together.
	Peak int64
}

var (
	// ErrCustomAllocator is returned by the measured calls while [SetAllocator] has installed
	// custom functions: their usable sizes are unknown, so nothing can be measured.
	ErrCustomAllocator = errors.New("tree-sitter: C memory cannot be measured with a custom allocator installed")
	// ErrParseCancelled is returned when the cancellation flag was set during a measured parse.
	ErrParseCancelled = errors.New("tree-sitter: parse cancelled")
	// ErrNoTree is returned when the parser returned no tree without being cancelled.
	ErrNoTree = errors.New("tree-sitter: the parser returned no tree")
)

// ParseMeasured parses text with a parser of its own, bound to language, and reports the C heap
// the parse used. Every allocation is counted on the calling thread inside one C call, so
// concurrent measured parses do not see each other's memory.
//
// cancel, when not nil, is read by the parser while it runs; storing a non-zero value (atomically)
// stops the parse, which then returns [ErrParseCancelled]. A grammar whose ABI the runtime does not
// support returns a [*LanguageError]. Close the tree with [Tree.CloseMeasured].
func ParseMeasured(language *Language, text []byte, cancel *uintptr) (*Tree, ParseMemory, error) {
	return ParseMeasuredFrom(language, text, 0, cancel)
}

// ParseMeasuredFrom is [ParseMeasured] reading text from byte from on: the parser's one included range is
// [from, len(text)), so the bytes before from are never read (a text blank before from parses to the same tree
// either way, in the time of its range only), and node offsets are text's.
func ParseMeasuredFrom(language *Language, text []byte, from int, cancel *uintptr) (*Tree, ParseMemory, error) {
	if uint64(len(text)) > uint64(^uint32(0)) {
		return nil, ParseMemory{}, fmt.Errorf("tree-sitter: %d source bytes exceed the 32-bit offsets", len(text))
	}
	if from < 0 || from > len(text) {
		return nil, ParseMemory{}, fmt.Errorf("tree-sitter: parse from byte %d of %d", from, len(text))
	}
	var cText *C.char
	var pin runtime.Pinner
	if len(text) != 0 {
		pin.Pin(&text[0])
		defer pin.Unpin()
		cText = (*C.char)(unsafe.Pointer(&text[0]))
	}
	var m C.TSGoMeasure
	cTree := C.ts_go_parse_measured(language.Inner, cText, C.uint32_t(len(text)), C.uint32_t(from), (*C.size_t)(unsafe.Pointer(cancel)), &m)
	runtime.KeepAlive(text)
	runtime.KeepAlive(cancel)
	mem := ParseMemory{Retained: int64(m.retained), Peak: int64(m.peak)}
	switch m.status {
	case C.TS_GO_MEASURE_OK:
		return newTree(cTree), mem, nil
	case C.TS_GO_MEASURE_CUSTOM_ALLOCATOR:
		return nil, mem, ErrCustomAllocator
	case C.TS_GO_MEASURE_LANGUAGE:
		return nil, mem, &LanguageError{version: language.AbiVersion()}
	case C.TS_GO_MEASURE_CANCELLED:
		return nil, mem, ErrParseCancelled
	case C.TS_GO_MEASURE_NO_TREE:
		return nil, mem, ErrNoTree
	case C.TS_GO_MEASURE_RANGE:
		return nil, mem, fmt.Errorf("tree-sitter: the parser refused the range from byte %d of %d", from, len(text))
	}
	if cTree != nil {
		C.ts_tree_delete(cTree)
	}
	return nil, mem, fmt.Errorf("tree-sitter: unknown measured parse status %d", int(m.status))
}

// CloseMeasured deletes the tree and returns the C heap bytes the deletion freed. The tree must not
// be used afterwards.
func (t *Tree) CloseMeasured() (int64, error) {
	if t == nil || t._inner == nil {
		return 0, errors.New("tree-sitter: close of a nil or closed tree")
	}
	var m C.TSGoMeasure
	C.ts_go_tree_delete_measured(t._inner, &m)
	t._inner = nil
	if m.status == C.TS_GO_MEASURE_CUSTOM_ALLOCATOR {
		return 0, ErrCustomAllocator
	}
	return -int64(m.retained), nil
}
