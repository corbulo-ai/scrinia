// Declarations of github.com/cosmos/cosmos-sdk/crypto/hd at v0.53.8 (declarations only, no body).

package hd

import (
	p1 "github.com/cosmos/cosmos-sdk/crypto/types"
	p0 "github.com/cosmos/gogoproto/proto"
)

type BIP44Params struct {
	Purpose      uint32 "protobuf:\"varint,1,opt,name=purpose,proto3\" json:\"purpose,omitempty\""
	CoinType     uint32 "protobuf:\"varint,2,opt,name=coin_type,json=coinType,proto3\" json:\"coin_type,omitempty\""
	Account      uint32 "protobuf:\"varint,3,opt,name=account,proto3\" json:\"account,omitempty\""
	Change       bool   "protobuf:\"varint,4,opt,name=change,proto3\" json:\"change,omitempty\""
	AddressIndex uint32 "protobuf:\"varint,5,opt,name=address_index,json=addressIndex,proto3\" json:\"address_index,omitempty\""
}

func (*BIP44Params) Reset()
func (*BIP44Params) ProtoMessage()
func (*BIP44Params) Descriptor() ([]byte, []int)
func (*BIP44Params) XXX_Unmarshal(b []byte) error
func (*BIP44Params) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*BIP44Params) XXX_Merge(src p0.Message)
func (*BIP44Params) XXX_Size() int
func (*BIP44Params) XXX_DiscardUnknown()
func (*BIP44Params) Marshal() (dAtA []byte, err error)
func (*BIP44Params) MarshalTo(dAtA []byte) (int, error)
func (*BIP44Params) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*BIP44Params) Size() (n int)
func (*BIP44Params) Unmarshal(dAtA []byte) error
func (BIP44Params) DerivationPath() []uint32
func (BIP44Params) String() string
func ComputeMastersFromSeed(seed []byte) (secret [32]byte, chainCode [32]byte)
func CreateHDPath(coinType uint32, account uint32, index uint32) *BIP44Params

type DeriveFn func(mnemonic string, bip39Passphrase string, hdPath string) ([]byte, error)

func DerivePrivateKeyForPath(privKeyBytes [32]byte, chainCode [32]byte, path string) ([]byte, error)

const Ed25519Type PubKeyType = "ed25519"

var ErrIntOverflowHd error
var ErrInvalidLengthHd error
var ErrUnexpectedEndOfGroupHd error

type GenerateFn func(bz []byte) p1.PrivKey

const MultiType PubKeyType = "multi"

func NewFundraiserParams(account uint32, coinType uint32, addressIdx uint32) *BIP44Params
func NewParams(purpose uint32, coinType uint32, account uint32, change bool, addressIdx uint32) *BIP44Params
func NewParamsFromPath(path string) (*BIP44Params, error)

type PubKeyType string

var Secp256k1 secp256k1Algo

const Secp256k1Type PubKeyType = "secp256k1"
const Sr25519Type PubKeyType = "sr25519"

type WalletGenerator interface {
	Derive(mnemonic string, bip39Passphrase string, hdPath string) ([]byte, error)
	Generate(bz []byte) p1.PrivKey
}
type secp256k1Algo struct{}

func (secp256k1Algo) Name() PubKeyType
func (secp256k1Algo) Derive() DeriveFn
func (secp256k1Algo) Generate() GenerateFn
