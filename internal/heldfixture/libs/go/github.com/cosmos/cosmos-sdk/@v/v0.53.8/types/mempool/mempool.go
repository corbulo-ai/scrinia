// Declarations of github.com/cosmos/cosmos-sdk/types/mempool at v0.53.8 (declarations only, no body).

package mempool

import (
	p1 "context"
	p0 "github.com/cosmos/cosmos-sdk/types"
	p2 "github.com/huandu/skiplist"
	p4 "math/rand"
	p3 "sync"
)

func ChooseNonce(seq uint64, tx p0.Tx) (uint64, error)

var DefaultMaxTx int

func DefaultPriorityMempool() *PriorityNonceMempool[int64]
func DefaultPriorityNonceMempoolConfig() PriorityNonceMempoolConfig[int64]

type DefaultSignerExtractionAdapter struct{}

func (DefaultSignerExtractionAdapter) GetSigners(tx p0.Tx) ([]SignerData, error)

var ErrMempoolTxMaxCapacity error
var ErrTxNotFound error

type ExtMempool interface {
	SelectBy(p1.Context, [][]byte, func(p0.Tx) bool)
	Mempool
}

func IsEmpty[C comparable](mempool Mempool) error

type Iterator interface {
	Next() Iterator
	Tx() p0.Tx
}
type Mempool interface {
	CountTx() int
	Insert(p1.Context, p0.Tx) error
	Remove(p0.Tx) error
	Select(p1.Context, [][]byte) Iterator
}

func NewDefaultSignerExtractionAdapter() DefaultSignerExtractionAdapter
func NewDefaultTxPriority() TxPriority[int64]
func NewPriorityMempool[C comparable](cfg PriorityNonceMempoolConfig[C]) *PriorityNonceMempool[C]
func NewSenderNonceMempool(opts ...SenderNonceOptions) *SenderNonceMempool
func NewSignerData(signer p0.AccAddress, sequence uint64) SignerData

type NoOpMempool struct{}

func (NoOpMempool) Insert(p1.Context, p0.Tx) error
func (NoOpMempool) Select(p1.Context, [][]byte) Iterator
func (NoOpMempool) SelectBy(p1.Context, [][]byte, func(p0.Tx) bool)
func (NoOpMempool) CountTx() int
func (NoOpMempool) Remove(p0.Tx) error

type PriorityNonceIterator[C comparable] struct {
	mempool       *PriorityNonceMempool[C]
	priorityNode  *p2.Element
	senderCursors map[string]*p2.Element
	sender        string
	nextPriority  C
}

func (*PriorityNonceIterator[C]) iteratePriority() Iterator
func (*PriorityNonceIterator[C]) Next() Iterator
func (*PriorityNonceIterator[C]) Tx() p0.Tx

type PriorityNonceMempool[C comparable] struct {
	mtx            p3.Mutex
	priorityIndex  *p2.SkipList
	priorityCounts map[C]int
	senderIndices  map[string]*p2.SkipList
	scores         map[txMeta[C]]txMeta[C]
	cfg            PriorityNonceMempoolConfig[C]
}

func (*PriorityNonceMempool[C]) NextSenderTx(sender string) p0.Tx
func (*PriorityNonceMempool[C]) Insert(ctx p1.Context, tx p0.Tx) error
func (*PriorityNonceMempool[C]) Select(ctx p1.Context, txs [][]byte) Iterator
func (*PriorityNonceMempool[C]) doSelect(_ p1.Context, _ [][]byte) Iterator
func (*PriorityNonceMempool[C]) SelectBy(ctx p1.Context, txs [][]byte, callback func(p0.Tx) bool)
func (*PriorityNonceMempool[C]) reorderPriorityTies()
func (*PriorityNonceMempool[C]) CountTx() int
func (*PriorityNonceMempool[C]) Remove(tx p0.Tx) error

type PriorityNonceMempoolConfig[C comparable] struct {
	TxPriority      TxPriority[C]
	OnRead          func(tx p0.Tx)
	TxReplacement   func(op C, np C, oTx p0.Tx, nTx p0.Tx) bool
	MaxTx           int
	SignerExtractor SignerExtractionAdapter
}

func SelectBy(ctx p1.Context, mempool Mempool, txs [][]byte, callback func(p0.Tx) bool)
func SenderNonceMaxTxOpt(maxTx int) SenderNonceOptions

type SenderNonceMempool struct {
	mtx        p3.Mutex
	senders    map[string]*p2.SkipList
	rnd        *p4.Rand
	maxTx      int
	existingTx map[txKey]bool
}

func (*SenderNonceMempool) setSeed(seed int64)
func (*SenderNonceMempool) NextSenderTx(sender string) p0.Tx
func (*SenderNonceMempool) Insert(_ p1.Context, tx p0.Tx) error
func (*SenderNonceMempool) Select(ctx p1.Context, txs [][]byte) Iterator
func (*SenderNonceMempool) doSelect(_ p1.Context, _ [][]byte) Iterator
func (*SenderNonceMempool) SelectBy(ctx p1.Context, txs [][]byte, callback func(p0.Tx) bool)
func (*SenderNonceMempool) CountTx() int
func (*SenderNonceMempool) Remove(tx p0.Tx) error

type SenderNonceOptions func(*SenderNonceMempool)

func SenderNonceSeedOpt(seed int64) SenderNonceOptions

type SignerData struct {
	Signer   p0.AccAddress
	Sequence uint64
}

func (SignerData) String() string

type SignerExtractionAdapter interface {
	GetSigners(p0.Tx) ([]SignerData, error)
}
type TxPriority[C comparable] struct {
	GetTxPriority func(ctx p1.Context, tx p0.Tx) C
	Compare       func(a C, b C) int
	MinValue      C
}
type txKey struct {
	address string
	nonce   uint64
}
type txMeta[C comparable] struct {
	nonce         uint64
	priority      C
	sender        string
	weight        C
	senderElement *p2.Element
}
