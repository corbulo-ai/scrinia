// Declarations of cosmossdk.io/store/prefix at v1.1.2 (declarations only, no body; store/prefix/store.go).

package prefix

import (
	"cosmossdk.io/store/types"
)

type Store struct {
	parent types.KVStore
	prefix []byte
}

func NewStore(parent types.KVStore, prefix []byte) Store

func (s Store) Get(key []byte) []byte
func (s Store) Has(key []byte) bool
func (s Store) Set(key, value []byte)
func (s Store) Delete(key []byte)
func (s Store) Iterator(start, end []byte) types.Iterator
func (s Store) ReverseIterator(start, end []byte) types.Iterator
