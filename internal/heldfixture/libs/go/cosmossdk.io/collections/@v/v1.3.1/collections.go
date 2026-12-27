// Declarations of cosmossdk.io/collections at v1.3.1 (declarations only, no body; collections.go,
// schema.go, map.go, item.go, reduced to what the e2e fixtures call; the codecs are declared here rather than in
// collections/codec).

package collections

import (
	"context"

	"cosmossdk.io/core/store"
)

type Prefix []byte

func NewPrefix[T interface{ int | string | []byte }](identifier T) Prefix

type KeyCodec[T any] interface {
	Encode(buffer []byte, key T) (int, error)
}

type ValueCodec[T any] interface {
	Encode(value T) ([]byte, error)
}

var (
	StringKey   KeyCodec[string]
	StringValue ValueCodec[string]
)

type SchemaBuilder struct {
	storeService store.KVStoreService
}

func NewSchemaBuilder(service store.KVStoreService) *SchemaBuilder

type Map[K, V any] struct {
	kc     KeyCodec[K]
	vc     ValueCodec[V]
	prefix []byte
	name   string
}

func NewMap[K, V any](schemaBuilder *SchemaBuilder, prefix Prefix, name string, keyCodec KeyCodec[K], valueCodec ValueCodec[V]) Map[K, V]

func (m Map[K, V]) Set(ctx context.Context, key K, value V) error
func (m Map[K, V]) Get(ctx context.Context, key K) (v V, err error)
func (m Map[K, V]) Has(ctx context.Context, key K) (bool, error)
func (m Map[K, V]) Remove(ctx context.Context, key K) error

type Item[V any] Map[noKey, V]

type noKey struct{}

func NewItem[V any](schemaBuilder *SchemaBuilder, prefix Prefix, name string, valueCodec ValueCodec[V]) Item[V]

func (i Item[V]) Get(ctx context.Context) (V, error)
func (i Item[V]) Set(ctx context.Context, value V) error
