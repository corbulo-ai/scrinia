// Declarations of cosmossdk.io/core/store at v0.11.3 (declarations only, no body).

package store

import (
	p0 "context"
)

type Iterator = interface {
	Close() error
	Domain() (start []byte, end []byte)
	Error() error
	Key() (key []byte)
	Next()
	Valid() bool
	Value() (value []byte)
}
type KVStore = interface {
	Delete(key []byte) error
	Get(key []byte) ([]byte, error)
	Has(key []byte) (bool, error)
	Iterator(start []byte, end []byte) (Iterator, error)
	ReverseIterator(start []byte, end []byte) (Iterator, error)
	Set(key []byte, value []byte) error
}
type KVStoreService = interface{ OpenKVStore(p0.Context) KVStore }
type MemoryStoreService = interface{ OpenMemoryStore(p0.Context) KVStore }
type TransientStoreService = interface{ OpenTransientStore(p0.Context) KVStore }
