package store

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
)

// namesLookup is where Parse finds the names a blob of another layout is read by: the store's names
// (Source.Names, <root>/names), set by hand at a run's start (UseNames). Unset, a blob of another layout is parsed
// unbound and its sections are not read (*UnboundError).
var namesLookup atomic.Pointer[func(layout [32]byte) ([]byte, error)]

// parsedNames are the names of every layout Parse bound, parsed once (the text of a layout is the same in every
// store: the code that wrote it states it).
var parsedNames sync.Map // [32]byte → *Names

// UseNames makes Parse read a blob another layout wrote by the names lookup returns for that layout (the run's
// store: Source.Names): a unit output a run reuses, from its cache or an earlier generation's unit-output table, is
// read by name whatever layout wrote it.
func UseNames(lookup func(layout [32]byte) ([]byte, error)) {
	namesLookup.Store(&lookup)
}

// bindStored binds blob b of another layout to the names the lookup (UseNames) gives for its layout; a layout the
// lookup holds no names for leaves b unbound (its sections give *UnboundError, naming the layout).
func (b *Blob) bindStored() error {
	if n, ok := parsedNames.Load(b.Stamps.Layout); ok {
		b.names, b.bound = n.(*Names), true
		return nil
	}
	lookup := namesLookup.Load()
	if lookup == nil {
		return nil
	}
	text, err := (*lookup)(b.Stamps.Layout)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	n, err := parseNames(text)
	if err != nil {
		return fmt.Errorf("the names of layout %x: %w", b.Stamps.Layout[:8], err)
	}
	actual, _ := parsedNames.LoadOrStore(b.Stamps.Layout, n)
	b.names, b.bound = actual.(*Names), true
	return nil
}

// namedNames are the names texts ParseNamed was given, parsed once each (by their SHA-256).
var namedNames sync.Map // [32]byte → *Names

// NamesWith is the names text of the store's table sets and the given ones (a language's own record sets): what an
// artifact holding blobs of those sets records, so a later build reads them by name whatever layout it has
// (ParseNamed).
func NamesWith(extra ...reflect.Type) ([]byte, error) {
	return namesText(append(slices.Clone(storedSets), extra...)...)
}

// ParseNamed is Parse of a blob whose names its holder recorded (an embedded artifact's header: NamesWith): the blob
// is read by names, the sets those names state as they state them, whatever layout wrote it. Empty names is Parse.
func ParseNamed(data, names []byte) (*Blob, error) {
	if len(names) == 0 {
		return Parse(data)
	}
	b, err := Parse(data)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(names)
	n, ok := namedNames.Load(sum)
	if !ok {
		parsed, err := parseNames(names)
		if err != nil {
			return nil, fmt.Errorf("the recorded names: %w", err)
		}
		n, _ = namedNames.LoadOrStore(sum, parsed)
	}
	b.names, b.bound = n.(*Names), true
	return b, nil
}
