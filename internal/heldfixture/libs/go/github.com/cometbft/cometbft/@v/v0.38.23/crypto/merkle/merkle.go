// Declarations of github.com/cometbft/cometbft/crypto/merkle at v0.38.23 (declarations only, no body).

package merkle

import (
	p0 "github.com/cometbft/cometbft/proto/tendermint/crypto"
)

func DefaultProofRuntime() (prt *ProofRuntime)
func HashFromByteSlices(items [][]byte) []byte
func HashFromByteSlicesIterative(input [][]byte) []byte

type Key struct {
	name []byte
	enc  keyEncoding
}

const KeyEncodingHex keyEncoding = 1
const KeyEncodingMax keyEncoding = 2
const KeyEncodingURL keyEncoding = 0

type KeyPath []Key

func (KeyPath) AppendKey(key []byte, enc keyEncoding) KeyPath
func (KeyPath) String() string
func KeyPathToKeys(path string) (keys [][]byte, err error)

const MaxAunts = 100

func NewProofRuntime() *ProofRuntime
func NewValueOp(key []byte, proof *Proof) ValueOp

type OpDecoder func(p0.ProofOp) (ProofOperator, error)
type Proof struct {
	Total    int64    "json:\"total\""
	Index    int64    "json:\"index\""
	LeafHash []byte   "json:\"leaf_hash\""
	Aunts    [][]byte "json:\"aunts,omitempty\""
}

func (*Proof) Verify(rootHash []byte, leaf []byte) error
func (*Proof) ComputeRootHash() []byte
func (*Proof) computeRootHash() ([]byte, error)
func (*Proof) String() string
func (*Proof) StringIndented(indent string) string
func (*Proof) ValidateBasic() error
func (*Proof) ToProto() *p0.Proof
func ProofFromProto(pb *p0.Proof) (*Proof, error)

type ProofNode struct {
	Hash   []byte
	Parent *ProofNode
	Left   *ProofNode
	Right  *ProofNode
}

func (*ProofNode) FlattenAunts() [][]byte

const ProofOpValue = "simple:v"

type ProofOperator interface {
	GetKey() []byte
	ProofOp() p0.ProofOp
	Run([][]byte) ([][]byte, error)
}
type ProofOperators []ProofOperator

func (ProofOperators) VerifyValue(root []byte, keypath string, value []byte) (err error)
func (ProofOperators) Verify(root []byte, keypath string, args [][]byte) (err error)

type ProofRuntime struct{ decoders map[string]OpDecoder }

func (*ProofRuntime) RegisterOpDecoder(typ string, dec OpDecoder)
func (*ProofRuntime) Decode(pop p0.ProofOp) (ProofOperator, error)
func (*ProofRuntime) DecodeProof(proof *p0.ProofOps) (ProofOperators, error)
func (*ProofRuntime) VerifyValue(proof *p0.ProofOps, root []byte, keypath string, value []byte) (err error)
func (*ProofRuntime) VerifyAbsence(proof *p0.ProofOps, root []byte, keypath string) (err error)
func (*ProofRuntime) Verify(proof *p0.ProofOps, root []byte, keypath string, args [][]byte) (err error)
func ProofsFromByteSlices(items [][]byte) (rootHash []byte, proofs []*Proof)

type Tree interface {
	Copy() Tree
	Get(key []byte) (index int, value []byte, exists bool)
	GetByIndex(index int) (key []byte, value []byte)
	Has(key []byte) (has bool)
	Hash() (hash []byte)
	HashWithCount() (hash []byte, count int)
	Height() (height int8)
	Iterate(func(key []byte, value []byte) (stop bool)) (stopped bool)
	IterateRange(start []byte, end []byte, ascending bool, fx func(key []byte, value []byte) (stop bool)) (stopped bool)
	Load(hash []byte)
	Proof(key []byte) (value []byte, proof []byte, exists bool)
	Remove(key []byte) (value []byte, removed bool)
	Save() (hash []byte)
	Set(key []byte, value []byte) (updated bool)
	Size() (size int)
}
type ValueOp struct {
	key   []byte
	Proof *Proof "json:\"proof\""
}

func (ValueOp) ProofOp() p0.ProofOp
func (ValueOp) String() string
func (ValueOp) Run(args [][]byte) ([][]byte, error)
func (ValueOp) GetKey() []byte
func ValueOpDecoder(pop p0.ProofOp) (ProofOperator, error)

type keyEncoding int
