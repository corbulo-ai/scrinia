package memgraph

import (
	"fmt"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The vocabularies: each enum's names as its generated String() prints them, inverted over its values. Each is
// built once and shared: every written query decodes its names through them (a page of 144,508 sub-queries
// rebuilt them for each, 40% of its CPU), and no caller writes to one.
func vocab[T fmt.Stringer](vals []T) map[string]T {
	m := make(map[string]T, len(vals))
	for _, v := range vals {
		m[v.String()] = v
	}
	return m
}

var kindVocab = sync.OnceValue(func() map[string]Kind {
	m := map[string]Kind{}
	for k := KindInvalid + 1; k < kindCount; k++ {
		m[k.String()] = k
	}
	return m
})

var familyVocab = sync.OnceValue(func() map[string]graphaccess.Family {
	m := map[string]graphaccess.Family{}
	for _, f := range Families {
		m[FamilyName(f)] = f
	}
	return m
})

var flagVocab = sync.OnceValue(func() map[string]Flag {
	m := map[string]Flag{}
	for _, f := range flagTable {
		m[f.Name] = f.Flag
	}
	return m
})

var opVocab = sync.OnceValue(func() map[string]model.OpKind { return vocab(model.OpKindValues()) })
var sourceVocab = sync.OnceValue(func() map[string]model.SourceKind { return vocab(model.SourceKindValues()) })
var originVocab = sync.OnceValue(func() map[string]model.OriginKind { return vocab(model.OriginKindValues()) })
var memVocab = sync.OnceValue(func() map[string]model.MemNodeKind { return vocab(model.MemNodeKindValues()) })
var partVocab = sync.OnceValue(func() map[string]model.PartitionKind { return vocab(model.PartitionKindValues()) })
var exitVocab = sync.OnceValue(func() map[string]model.ExitKind { return vocab(model.ExitKindValues()) })
var iterVocab = sync.OnceValue(func() map[string]model.IterSource { return vocab(model.IterSourceValues()) })
var entryVocab = sync.OnceValue(func() map[string]model.EntryKind { return vocab(model.EntryKindValues()) })
var wiringVocab = sync.OnceValue(func() map[string]model.WiringItemKind { return vocab(model.WiringItemKindValues()) })
var edgeKindVocab = sync.OnceValue(func() map[string]model.EdgeKind { return vocab(model.EdgeKindValues()) })
var libraryEndVocab = sync.OnceValue(func() map[string]model.LibraryEnd { return vocab(model.LibraryEndValues()) })
var reasonVocab = sync.OnceValue(func() map[string]model.Reason { return vocab(model.ReasonValues()) })
var operandRoleVocab = sync.OnceValue(func() map[string]model.OperandRole { return vocab(model.OperandRoleValues()) })
var passVocab = sync.OnceValue(func() map[string]model.PassKind { return vocab(model.PassKindValues()) })
