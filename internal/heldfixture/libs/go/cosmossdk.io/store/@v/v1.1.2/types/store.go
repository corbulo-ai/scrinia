// Declarations of cosmossdk.io/store/types at v1.1.2 (declarations only, no body; the key-value store
// interfaces of store/types/store.go, reduced to what the e2e fixtures call).

package types

type Iterator interface {
	Valid() bool
	Next()
	Key() (key []byte)
	Value() (value []byte)
	Close() error
}

type BasicKVStore interface {
	Get(key []byte) []byte
	Has(key []byte) bool
	Set(key, value []byte)
	Delete(key []byte)
}

type KVStore interface {
	BasicKVStore
	Iterator(start, end []byte) Iterator
	ReverseIterator(start, end []byte) Iterator
}
