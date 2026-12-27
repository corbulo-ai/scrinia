// Declarations of github.com/cosmos/cosmos-sdk/types/query at v0.53.8 (declarations only, no body).

package query

import (
	p0 "context"
	p1 "cosmossdk.io/collections"
	p2 "cosmossdk.io/collections/codec"
	p4 "cosmossdk.io/store/types"
	p5 "github.com/cosmos/cosmos-sdk/codec"
	p3 "github.com/cosmos/gogoproto/proto"
)

type Collection[K any, V any] interface {
	IterateRaw(ctx p0.Context, start []byte, end []byte, order p1.Order) (p1.Iterator[K, V], error)
	KeyCodec() p2.KeyCodec[K]
}

func CollectionFilteredPaginate[K, V any, C Collection[K, V], T any](ctx p0.Context, coll C, pageReq *PageRequest, predicateFunc func(key K, value V) (include bool, err error), transformFunc func(key K, value V) (T, error), opts ...func(opt *CollectionsPaginateOptions[K])) (results []T, pageRes *PageResponse, err error)
func CollectionPaginate[K, V any, C Collection[K, V], T any](ctx p0.Context, coll C, pageReq *PageRequest, transformFunc func(key K, value V) (T, error), opts ...func(opt *CollectionsPaginateOptions[K])) ([]T, *PageResponse, error)

type CollectionsPaginateOptions[K any] struct{ Prefix *K }

const DefaultLimit = 100
const DefaultPage = 1

var E_ModuleQuerySafe *p3.ExtensionDesc
var ErrIntOverflowPagination error
var ErrInvalidLengthPagination error
var ErrUnexpectedEndOfGroupPagination error

func FilteredPaginate(prefixStore p4.KVStore, pageRequest *PageRequest, onResult func(key []byte, value []byte, accumulate bool) (bool, error)) (*PageResponse, error)
func GenericFilteredPaginate[T, F p3.Message](cdc p5.BinaryCodec, prefixStore p4.KVStore, pageRequest *PageRequest, onResult func(key []byte, value T) (F, error), constructor func() T) ([]F, *PageResponse, error)

type PageRequest struct {
	Key        []byte "protobuf:\"bytes,1,opt,name=key,proto3\" json:\"key,omitempty\""
	Offset     uint64 "protobuf:\"varint,2,opt,name=offset,proto3\" json:\"offset,omitempty\""
	Limit      uint64 "protobuf:\"varint,3,opt,name=limit,proto3\" json:\"limit,omitempty\""
	CountTotal bool   "protobuf:\"varint,4,opt,name=count_total,json=countTotal,proto3\" json:\"count_total,omitempty\""
	Reverse    bool   "protobuf:\"varint,5,opt,name=reverse,proto3\" json:\"reverse,omitempty\""
}

func (*PageRequest) Reset()
func (*PageRequest) String() string
func (*PageRequest) ProtoMessage()
func (*PageRequest) Descriptor() ([]byte, []int)
func (*PageRequest) XXX_Unmarshal(b []byte) error
func (*PageRequest) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*PageRequest) XXX_Merge(src p3.Message)
func (*PageRequest) XXX_Size() int
func (*PageRequest) XXX_DiscardUnknown()
func (*PageRequest) GetKey() []byte
func (*PageRequest) GetOffset() uint64
func (*PageRequest) GetLimit() uint64
func (*PageRequest) GetCountTotal() bool
func (*PageRequest) GetReverse() bool
func (*PageRequest) Marshal() (dAtA []byte, err error)
func (*PageRequest) MarshalTo(dAtA []byte) (int, error)
func (*PageRequest) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*PageRequest) Size() (n int)
func (*PageRequest) Unmarshal(dAtA []byte) error

type PageResponse struct {
	NextKey []byte "protobuf:\"bytes,1,opt,name=next_key,json=nextKey,proto3\" json:\"next_key,omitempty\""
	Total   uint64 "protobuf:\"varint,2,opt,name=total,proto3\" json:\"total,omitempty\""
}

func (*PageResponse) Reset()
func (*PageResponse) String() string
func (*PageResponse) ProtoMessage()
func (*PageResponse) Descriptor() ([]byte, []int)
func (*PageResponse) XXX_Unmarshal(b []byte) error
func (*PageResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*PageResponse) XXX_Merge(src p3.Message)
func (*PageResponse) XXX_Size() int
func (*PageResponse) XXX_DiscardUnknown()
func (*PageResponse) GetNextKey() []byte
func (*PageResponse) GetTotal() uint64
func (*PageResponse) Marshal() (dAtA []byte, err error)
func (*PageResponse) MarshalTo(dAtA []byte) (int, error)
func (*PageResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*PageResponse) Size() (n int)
func (*PageResponse) Unmarshal(dAtA []byte) error
func Paginate(prefixStore p4.KVStore, pageRequest *PageRequest, onResult func(key []byte, value []byte) error) (*PageResponse, error)
func ParsePagination(pageReq *PageRequest) (page int, limit int, err error)
func WithCollectionPaginationPairPrefix[K1, K2 any](prefix K1) func(o *CollectionsPaginateOptions[p1.Pair[K1, K2]])
