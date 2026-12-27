// Declarations of github.com/cosmos/cosmos-sdk/crypto/keyring at v0.53.8 (declarations only, no body).

package keyring

import (
	p10 "cosmossdk.io/api/cosmos/tx/signing/v1beta1"
	p5 "github.com/cosmos/cosmos-sdk/codec"
	p3 "github.com/cosmos/cosmos-sdk/codec/types"
	p0 "github.com/cosmos/cosmos-sdk/crypto/hd"
	p6 "github.com/cosmos/cosmos-sdk/crypto/ledger"
	p2 "github.com/cosmos/cosmos-sdk/crypto/types"
	p1 "github.com/cosmos/cosmos-sdk/types"
	p9 "github.com/cosmos/cosmos-sdk/types/tx/signing"
	p7 "github.com/cosmos/gogoproto/types/any"
	p8 "github.com/golang/protobuf/proto"
	p4 "io"
)

const BackendFile = "file"
const BackendKWallet = "kwallet"
const BackendKeyctl = "keyctl"
const BackendMemory = "memory"
const BackendOS = "os"
const BackendPass = "pass"
const BackendTest = "test"
const ChineseSimplified Language = 5
const ChineseTraditional Language = 6
const DefaultBIP39Passphrase = ""

type DeriveKeyFunc func(mnemonic string, bip39Passphrase string, hdPath string, algo p0.PubKeyType) ([]byte, error)

const English Language = 1

var ErrCastAny error
var ErrDuplicatedAddress error
var ErrIntOverflowRecord error
var ErrInvalidLengthRecord error
var ErrInvalidSignMode error
var ErrKeyAlreadyExists error
var ErrLedgerGenerateKey error
var ErrLedgerInvalidSignature error
var ErrLegacyToRecord error
var ErrMaxPassPhraseAttempts error
var ErrNotLedgerObj error
var ErrOfflineSign error
var ErrOverwriteKey error
var ErrPrivKeyExtr error
var ErrPrivKeyNotAvailable error
var ErrUnableToSerialize error
var ErrUnexpectedEndOfGroupRecord error
var ErrUnknownBacked error
var ErrUnknownLegacyType error
var ErrUnsupportedLanguage error
var ErrUnsupportedSigningAlgo error

type Exporter interface {
	ExportPrivKeyArmor(uid string, encryptPassphrase string) (armor string, err error)
	ExportPrivKeyArmorByAddress(address p1.Address, encryptPassphrase string) (armor string, err error)
	ExportPubKeyArmor(uid string) (string, error)
	ExportPubKeyArmorByAddress(address p1.Address) (string, error)
}

const French Language = 7

type Importer interface {
	ImportPrivKey(uid string, armor string, passphrase string) error
	ImportPrivKeyHex(uid string, privKey string, algoStr string) error
	ImportPubKey(uid string, armor string) error
}

const Italian Language = 8
const Japanese Language = 2

type KeyType uint

func (KeyType) String() string
func KeyctlScopeProcess(options *Options)
func KeyctlScopeSession(options *Options)
func KeyctlScopeThread(options *Options)
func KeyctlScopeUser(options *Options)
func KeyctlScopeUserSession(options *Options)

type Keyring interface {
	Backend() string
	Delete(uid string) error
	DeleteByAddress(address p1.Address) error
	Key(uid string) (*Record, error)
	KeyByAddress(address p1.Address) (*Record, error)
	List() ([]*Record, error)
	NewAccount(uid string, mnemonic string, bip39Passphrase string, hdPath string, algo SignatureAlgo) (*Record, error)
	NewMnemonic(uid string, language Language, hdPath string, bip39Passphrase string, algo SignatureAlgo) (*Record, string, error)
	Rename(from string, to string) error
	SaveLedgerKey(uid string, algo SignatureAlgo, hrp string, coinType uint32, account uint32, index uint32) (*Record, error)
	SaveMultisig(uid string, pubkey p2.PubKey) (*Record, error)
	SaveOfflineKey(uid string, pubkey p2.PubKey) (*Record, error)
	SupportedAlgorithms() (SigningAlgoList, SigningAlgoList)
	Signer
	Importer
	Exporter
	Migrator
}

const Korean Language = 3

type Language int
type LegacyInfo interface {
	GetAddress() p1.AccAddress
	GetAlgo() p0.PubKeyType
	GetName() string
	GetPath() (*p0.BIP44Params, error)
	GetPubKey() p2.PubKey
	GetType() KeyType
}
type LegacyMultiInfo struct {
	Name      string               "json:\"name\""
	PubKey    p2.PubKey            "json:\"pubkey\""
	Threshold uint                 "json:\"threshold\""
	PubKeys   []multisigPubKeyInfo "json:\"pubkeys\""
}

func (LegacyMultiInfo) GetType() KeyType
func (LegacyMultiInfo) GetName() string
func (LegacyMultiInfo) GetPubKey() p2.PubKey
func (LegacyMultiInfo) GetAddress() p1.AccAddress
func (LegacyMultiInfo) GetAlgo() p0.PubKeyType
func (LegacyMultiInfo) GetPath() (*p0.BIP44Params, error)
func (LegacyMultiInfo) UnpackInterfaces(unpacker p3.AnyUnpacker) error
func MarshalInfo(i LegacyInfo) []byte

type Migrator interface{ MigrateAll() ([]*Record, error) }

func New(appName string, backend string, rootDir string, userInput p4.Reader, cdc p5.Codec, opts ...Option) (Keyring, error)
func NewAutoCLIKeyring(kr Keyring) (autoCLIKeyring, error)
func NewInMemory(cdc p5.Codec, opts ...Option) Keyring
func NewLedgerRecord(name string, pk p2.PubKey, path *p0.BIP44Params) (*Record, error)
func NewLegacyMultiInfo(name string, pub p2.PubKey) (LegacyInfo, error)
func NewLocalRecord(name string, priv p2.PrivKey, pk p2.PubKey) (*Record, error)
func NewMultiRecord(name string, pk p2.PubKey) (*Record, error)
func NewOfflineRecord(name string, pk p2.PubKey) (*Record, error)
func NewSigningAlgoFromString(str string, algoList SigningAlgoList) (SignatureAlgo, error)

type Option func(options *Options)
type Options struct {
	SupportedAlgos       SigningAlgoList
	SupportedAlgosLedger SigningAlgoList
	LedgerDerivation     func() (p6.SECP256K1, error)
	LedgerCreateKey      func([]byte) p2.PubKey
	LedgerAppName        string
	LedgerSigSkipDERConv bool
	KeyctlScope          string
}
type PrivKeyGenFunc func(bz []byte, algo p0.PubKeyType) (p2.PrivKey, error)
type Record struct {
	Name   string        "protobuf:\"bytes,1,opt,name=name,proto3\" json:\"name,omitempty\""
	PubKey *p7.Any       "protobuf:\"bytes,2,opt,name=pub_key,json=pubKey,proto3\" json:\"pub_key,omitempty\""
	Item   isRecord_Item "protobuf_oneof:\"item\""
}

func (*Record) GetPubKey() (p2.PubKey, error)
func (Record) GetAddress() (p1.AccAddress, error)
func (Record) GetType() KeyType
func (*Record) UnpackInterfaces(unpacker p3.AnyUnpacker) error
func (*Record) Reset()
func (*Record) String() string
func (*Record) ProtoMessage()
func (*Record) Descriptor() ([]byte, []int)
func (*Record) XXX_Unmarshal(b []byte) error
func (*Record) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Record) XXX_Merge(src p8.Message)
func (*Record) XXX_Size() int
func (*Record) XXX_DiscardUnknown()
func (*Record) GetItem() isRecord_Item
func (*Record) GetLocal() *Record_Local
func (*Record) GetLedger() *Record_Ledger
func (*Record) GetMulti() *Record_Multi
func (*Record) GetOffline() *Record_Offline
func (*Record) XXX_OneofWrappers() []interface{}
func (*Record) Marshal() (dAtA []byte, err error)
func (*Record) MarshalTo(dAtA []byte) (int, error)
func (*Record) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Record) Size() (n int)
func (*Record) Unmarshal(dAtA []byte) error

type Record_Ledger struct {
	Path *p0.BIP44Params "protobuf:\"bytes,1,opt,name=path,proto3\" json:\"path,omitempty\""
}

func (*Record_Ledger) GetPath() *p0.BIP44Params
func (*Record_Ledger) Reset()
func (*Record_Ledger) String() string
func (*Record_Ledger) ProtoMessage()
func (*Record_Ledger) Descriptor() ([]byte, []int)
func (*Record_Ledger) XXX_Unmarshal(b []byte) error
func (*Record_Ledger) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Record_Ledger) XXX_Merge(src p8.Message)
func (*Record_Ledger) XXX_Size() int
func (*Record_Ledger) XXX_DiscardUnknown()
func (*Record_Ledger) Marshal() (dAtA []byte, err error)
func (*Record_Ledger) MarshalTo(dAtA []byte) (int, error)
func (*Record_Ledger) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Record_Ledger) Size() (n int)
func (*Record_Ledger) Unmarshal(dAtA []byte) error

type Record_Ledger_ struct {
	Ledger *Record_Ledger "protobuf:\"bytes,4,opt,name=ledger,proto3,oneof\" json:\"ledger,omitempty\""
}

func (*Record_Ledger_) isRecord_Item()
func (*Record_Ledger_) MarshalTo(dAtA []byte) (int, error)
func (*Record_Ledger_) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Record_Ledger_) Size() (n int)

type Record_Local struct {
	PrivKey *p7.Any "protobuf:\"bytes,1,opt,name=priv_key,json=privKey,proto3\" json:\"priv_key,omitempty\""
}

func (*Record_Local) Reset()
func (*Record_Local) String() string
func (*Record_Local) ProtoMessage()
func (*Record_Local) Descriptor() ([]byte, []int)
func (*Record_Local) XXX_Unmarshal(b []byte) error
func (*Record_Local) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Record_Local) XXX_Merge(src p8.Message)
func (*Record_Local) XXX_Size() int
func (*Record_Local) XXX_DiscardUnknown()
func (*Record_Local) Marshal() (dAtA []byte, err error)
func (*Record_Local) MarshalTo(dAtA []byte) (int, error)
func (*Record_Local) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Record_Local) Size() (n int)
func (*Record_Local) Unmarshal(dAtA []byte) error

type Record_Local_ struct {
	Local *Record_Local "protobuf:\"bytes,3,opt,name=local,proto3,oneof\" json:\"local,omitempty\""
}

func (*Record_Local_) isRecord_Item()
func (*Record_Local_) MarshalTo(dAtA []byte) (int, error)
func (*Record_Local_) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Record_Local_) Size() (n int)

type Record_Multi struct{}

func (*Record_Multi) Reset()
func (*Record_Multi) String() string
func (*Record_Multi) ProtoMessage()
func (*Record_Multi) Descriptor() ([]byte, []int)
func (*Record_Multi) XXX_Unmarshal(b []byte) error
func (*Record_Multi) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Record_Multi) XXX_Merge(src p8.Message)
func (*Record_Multi) XXX_Size() int
func (*Record_Multi) XXX_DiscardUnknown()
func (*Record_Multi) Marshal() (dAtA []byte, err error)
func (*Record_Multi) MarshalTo(dAtA []byte) (int, error)
func (*Record_Multi) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Record_Multi) Size() (n int)
func (*Record_Multi) Unmarshal(dAtA []byte) error

type Record_Multi_ struct {
	Multi *Record_Multi "protobuf:\"bytes,5,opt,name=multi,proto3,oneof\" json:\"multi,omitempty\""
}

func (*Record_Multi_) isRecord_Item()
func (*Record_Multi_) MarshalTo(dAtA []byte) (int, error)
func (*Record_Multi_) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Record_Multi_) Size() (n int)

type Record_Offline struct{}

func (*Record_Offline) Reset()
func (*Record_Offline) String() string
func (*Record_Offline) ProtoMessage()
func (*Record_Offline) Descriptor() ([]byte, []int)
func (*Record_Offline) XXX_Unmarshal(b []byte) error
func (*Record_Offline) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Record_Offline) XXX_Merge(src p8.Message)
func (*Record_Offline) XXX_Size() int
func (*Record_Offline) XXX_DiscardUnknown()
func (*Record_Offline) Marshal() (dAtA []byte, err error)
func (*Record_Offline) MarshalTo(dAtA []byte) (int, error)
func (*Record_Offline) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Record_Offline) Size() (n int)
func (*Record_Offline) Unmarshal(dAtA []byte) error

type Record_Offline_ struct {
	Offline *Record_Offline "protobuf:\"bytes,6,opt,name=offline,proto3,oneof\" json:\"offline,omitempty\""
}

func (*Record_Offline_) isRecord_Item()
func (*Record_Offline_) MarshalTo(dAtA []byte) (int, error)
func (*Record_Offline_) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Record_Offline_) Size() (n int)
func RegisterLegacyAminoCodec(cdc *p5.LegacyAmino)
func SignWithLedger(k *Record, msg []byte, signMode p9.SignMode) (sig []byte, pub p2.PubKey, err error)

type SignatureAlgo interface {
	Derive() p0.DeriveFn
	Generate() p0.GenerateFn
	Name() p0.PubKeyType
}
type Signer interface {
	Sign(uid string, msg []byte, signMode p9.SignMode) ([]byte, p2.PubKey, error)
	SignByAddress(address p1.Address, msg []byte, signMode p9.SignMode) ([]byte, p2.PubKey, error)
}
type SigningAlgoList []SignatureAlgo

func (SigningAlgoList) Contains(algo SignatureAlgo) bool
func (SigningAlgoList) String() string

const Spanish Language = 4
const TypeLedger KeyType = 1
const TypeLocal KeyType = 0
const TypeMulti KeyType = 3
const TypeOffline KeyType = 2

type autoCLIKeyring interface {
	GetPubKey(name string) (p2.PubKey, error)
	List() ([]string, error)
	LookupAddressByKeyName(name string) ([]byte, error)
	Sign(name string, msg []byte, signMode p10.SignMode) ([]byte, error)
}
type isRecord_Item interface {
	MarshalTo([]byte) (int, error)
	Size() int
	isRecord_Item()
}
type multisigPubKeyInfo struct {
	PubKey p2.PubKey "json:\"pubkey\""
	Weight uint      "json:\"weight\""
}
