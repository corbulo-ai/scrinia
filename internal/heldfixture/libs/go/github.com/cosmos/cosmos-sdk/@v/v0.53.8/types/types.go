// Declarations of github.com/cosmos/cosmos-sdk/types at v0.53.8 (declarations only, no body).

package types

import (
	p7 "context"
	p2 "cosmossdk.io/collections/codec"
	p11 "cosmossdk.io/core/comet"
	p12 "cosmossdk.io/core/header"
	p10 "cosmossdk.io/log"
	p5 "cosmossdk.io/math"
	p8 "cosmossdk.io/store/types"
	p1 "fmt"
	p4 "github.com/cometbft/cometbft/abci/types"
	p9 "github.com/cometbft/cometbft/proto/tendermint/types"
	p15 "github.com/cometbft/cometbft/rpc/core/types"
	p14 "github.com/cosmos/cosmos-sdk/codec"
	p16 "github.com/cosmos/cosmos-sdk/codec/types"
	p3 "github.com/cosmos/cosmos-sdk/crypto/types"
	p0 "github.com/cosmos/gogoproto/proto"
	p17 "github.com/cosmos/gogoproto/types/any"
	p18 "google.golang.org/protobuf/proto"
	p6 "sync"
	p13 "time"
)

type ABCIMessageLog struct {
	MsgIndex uint32       "protobuf:\"varint,1,opt,name=msg_index,json=msgIndex,proto3\" json:\"msg_index\""
	Log      string       "protobuf:\"bytes,2,opt,name=log,proto3\" json:\"log,omitempty\""
	Events   StringEvents "protobuf:\"bytes,3,rep,name=events,proto3,castrepeated=StringEvents\" json:\"events\""
}

func (*ABCIMessageLog) Reset()
func (*ABCIMessageLog) ProtoMessage()
func (*ABCIMessageLog) Descriptor() ([]byte, []int)
func (*ABCIMessageLog) XXX_Unmarshal(b []byte) error
func (*ABCIMessageLog) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*ABCIMessageLog) XXX_Merge(src p0.Message)
func (*ABCIMessageLog) XXX_Size() int
func (*ABCIMessageLog) XXX_DiscardUnknown()
func (*ABCIMessageLog) GetMsgIndex() uint32
func (*ABCIMessageLog) GetLog() string
func (*ABCIMessageLog) GetEvents() StringEvents
func (*ABCIMessageLog) Marshal() (dAtA []byte, err error)
func (*ABCIMessageLog) MarshalTo(dAtA []byte) (int, error)
func (*ABCIMessageLog) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*ABCIMessageLog) Size() (n int)
func (*ABCIMessageLog) String() string
func (*ABCIMessageLog) Unmarshal(dAtA []byte) error

type ABCIMessageLogs []ABCIMessageLog

func (ABCIMessageLogs) String() (str string)

type AccAddress []byte

func (AccAddress) Equals(aa2 Address) bool
func (AccAddress) Empty() bool
func (AccAddress) Marshal() ([]byte, error)
func (*AccAddress) Unmarshal(data []byte) error
func (AccAddress) MarshalJSON() ([]byte, error)
func (AccAddress) MarshalYAML() (any, error)
func (*AccAddress) UnmarshalJSON(data []byte) error
func (*AccAddress) UnmarshalYAML(data []byte) error
func (AccAddress) Bytes() []byte
func (AccAddress) String() string
func (AccAddress) Format(s p1.State, verb rune)
func AccAddressFromBech32(address string) (addr AccAddress, err error)
func AccAddressFromHexUnsafe(address string) (addr AccAddress, err error)

var AccAddressKey p2.KeyCodec[AccAddress]

type AccountI interface {
	GetAccountNumber() uint64
	GetAddress() AccAddress
	GetPubKey() p3.PubKey
	GetSequence() uint64
	SetAccountNumber(uint64) error
	SetAddress(AccAddress) error
	SetPubKey(p3.PubKey) error
	SetSequence(uint64) error
	String() string
	p0.Message
}
type Address interface {
	Bytes() []byte
	Empty() bool
	Equals(Address) bool
	Format(s p1.State, verb rune)
	Marshal() ([]byte, error)
	MarshalJSON() ([]byte, error)
	String() string
}
type AnteDecorator interface {
	AnteHandle(ctx Context, tx Tx, simulate bool, next AnteHandler) (newCtx Context, err error)
}
type AnteHandler func(ctx Context, tx Tx, simulate bool) (newCtx Context, err error)

func AppendLengthPrefixedBytes(args ...[]byte) []byte

type Attribute struct {
	Key   string "protobuf:\"bytes,1,opt,name=key,proto3\" json:\"key,omitempty\""
	Value string "protobuf:\"bytes,2,opt,name=value,proto3\" json:\"value,omitempty\""
}

func (*Attribute) Reset()
func (*Attribute) ProtoMessage()
func (*Attribute) Descriptor() ([]byte, []int)
func (*Attribute) XXX_Unmarshal(b []byte) error
func (*Attribute) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Attribute) XXX_Merge(src p0.Message)
func (*Attribute) XXX_Size() int
func (*Attribute) XXX_DiscardUnknown()
func (*Attribute) GetKey() string
func (*Attribute) GetValue() string
func (*Attribute) Marshal() (dAtA []byte, err error)
func (*Attribute) MarshalTo(dAtA []byte) (int, error)
func (*Attribute) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Attribute) Size() (n int)
func (*Attribute) Unmarshal(dAtA []byte) error
func (Attribute) String() string
func (Attribute) ToKVPair() p4.EventAttribute

const AttributeKeyAccountSequence = "acc_seq"
const AttributeKeyAction = "action"
const AttributeKeyAmount = "amount"
const AttributeKeyFee = "fee"
const AttributeKeyFeePayer = "fee_payer"
const AttributeKeyModule = "module"
const AttributeKeySender = "sender"
const AttributeKeySignature = "signature"
const Bech32MainPrefix = "cosmos"
const Bech32PrefixAccAddr = "cosmos"
const Bech32PrefixAccPub = "cosmospub"
const Bech32PrefixConsAddr = "cosmosvalcons"
const Bech32PrefixConsPub = "cosmosvalconspub"
const Bech32PrefixValAddr = "cosmosvaloper"
const Bech32PrefixValPub = "cosmosvaloperpub"

func Bech32ifyAddressBytes(prefix string, bs []byte) (string, error)

type BeginBlock struct{ Events []p4.Event }
type BeginBlocker func(Context) (BeginBlock, error)

func BigEndianToUint64(bz []byte) uint64
func ChainAnteDecorators(chain ...AnteDecorator) AnteHandler
func ChainPostDecorators(chain ...PostDecorator) PostHandler

type CheckTxHandler func(RunTx, *p4.RequestCheckTx) (*p4.ResponseCheckTx, error)
type Coin struct {
	Denom  string "protobuf:\"bytes,1,opt,name=denom,proto3\" json:\"denom,omitempty\""
	Amount p5.Int "protobuf:\"bytes,2,opt,name=amount,proto3,customtype=cosmossdk.io/math.Int\" json:\"amount\""
}

func (Coin) String() string
func (Coin) Validate() error
func (Coin) IsValid() bool
func (Coin) IsZero() bool
func (Coin) IsGT(other Coin) bool
func (Coin) IsGTE(other Coin) bool
func (Coin) IsLT(other Coin) bool
func (Coin) IsLTE(other Coin) bool
func (Coin) IsEqual(other Coin) bool
func (Coin) Add(coinB Coin) Coin
func (Coin) AddAmount(amount p5.Int) Coin
func (Coin) Sub(coinB Coin) Coin
func (Coin) SafeSub(coinB Coin) (Coin, error)
func (Coin) SubAmount(amount p5.Int) Coin
func (Coin) IsPositive() bool
func (Coin) IsNegative() bool
func (Coin) IsNil() bool
func (*Coin) Reset()
func (*Coin) ProtoMessage()
func (*Coin) Descriptor() ([]byte, []int)
func (*Coin) XXX_Unmarshal(b []byte) error
func (*Coin) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Coin) XXX_Merge(src p0.Message)
func (*Coin) XXX_Size() int
func (*Coin) XXX_DiscardUnknown()
func (*Coin) GetDenom() string
func (*Coin) Equal(that interface{}) bool
func (*Coin) Marshal() (dAtA []byte, err error)
func (*Coin) MarshalTo(dAtA []byte) (int, error)
func (*Coin) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Coin) Size() (n int)
func (*Coin) Unmarshal(dAtA []byte) error

const CoinType = 118

type Coins []Coin

func (Coins) MarshalJSON() ([]byte, error)
func (Coins) String() string
func (Coins) Validate() error
func (Coins) isSorted() bool
func (Coins) IsValid() bool
func (Coins) Denoms() []string
func (Coins) Add(coinsB ...Coin) Coins
func (Coins) safeAdd(coinsB Coins) (coalesced Coins)
func (Coins) DenomsSubsetOf(coinsB Coins) bool
func (Coins) Sub(coinsB ...Coin) Coins
func (Coins) SafeSub(coinsB ...Coin) (Coins, bool)
func (Coins) MulInt(x p5.Int) Coins
func (Coins) SafeMulInt(x p5.Int) (Coins, bool)
func (Coins) QuoInt(x p5.Int) Coins
func (Coins) SafeQuoInt(x p5.Int) (Coins, bool)
func (Coins) Max(coinsB Coins) Coins
func (Coins) Min(coinsB Coins) Coins
func (Coins) IsAllGT(coinsB Coins) bool
func (Coins) IsAllGTE(coinsB Coins) bool
func (Coins) IsAllLT(coinsB Coins) bool
func (Coins) IsAllLTE(coinsB Coins) bool
func (Coins) IsAnyGT(coinsB Coins) bool
func (Coins) IsAnyGTE(coinsB Coins) bool
func (Coins) IsZero() bool
func (Coins) Equal(coinsB Coins) bool
func (Coins) Empty() bool
func (Coins) AmountOf(denom string) p5.Int
func (Coins) AmountOfNoDenomValidation(denom string) p5.Int
func (Coins) Find(denom string) (bool, Coin)
func (Coins) GetDenomByIndex(i int) string
func (Coins) IsAllPositive() bool
func (Coins) IsAnyNegative() bool
func (Coins) IsAnyNil() bool
func (Coins) negative() Coins
func (Coins) Len() int
func (Coins) Less(i int, j int) bool
func (Coins) Swap(i int, j int)
func (Coins) Sort() Coins

type Config struct {
	fullFundraiserPath  string
	bech32AddressPrefix map[string]string
	txEncoder           TxEncoder
	addressVerifier     func([]byte) error
	mtx                 p6.RWMutex
	purpose             uint32
	coinType            uint32
	sealed              bool
	sealedch            chan struct{}
}

func (*Config) assertNotSealed()
func (*Config) SetBech32PrefixForAccount(addressPrefix string, pubKeyPrefix string)
func (*Config) SetBech32PrefixForValidator(addressPrefix string, pubKeyPrefix string)
func (*Config) SetBech32PrefixForConsensusNode(addressPrefix string, pubKeyPrefix string)
func (*Config) SetTxEncoder(encoder TxEncoder)
func (*Config) SetAddressVerifier(addressVerifier func([]byte) error)
func (*Config) SetFullFundraiserPath(fullFundraiserPath string)
func (*Config) SetPurpose(purpose uint32)
func (*Config) SetCoinType(coinType uint32)
func (*Config) Seal() *Config
func (*Config) GetBech32AccountAddrPrefix() string
func (*Config) GetBech32ValidatorAddrPrefix() string
func (*Config) GetBech32ConsensusAddrPrefix() string
func (*Config) GetBech32AccountPubPrefix() string
func (*Config) GetBech32ValidatorPubPrefix() string
func (*Config) GetBech32ConsensusPubPrefix() string
func (*Config) GetTxEncoder() TxEncoder
func (*Config) GetAddressVerifier() func([]byte) error
func (*Config) GetPurpose() uint32
func (*Config) GetCoinType() uint32
func (*Config) GetFullFundraiserPath() string
func (*Config) GetFullBIP44Path() string

type ConsAddress []byte

func (ConsAddress) Equals(ca2 Address) bool
func (ConsAddress) Empty() bool
func (ConsAddress) Marshal() ([]byte, error)
func (*ConsAddress) Unmarshal(data []byte) error
func (ConsAddress) MarshalJSON() ([]byte, error)
func (ConsAddress) MarshalYAML() (any, error)
func (*ConsAddress) UnmarshalJSON(data []byte) error
func (*ConsAddress) UnmarshalYAML(data []byte) error
func (ConsAddress) Bytes() []byte
func (ConsAddress) String() string
func (ConsAddress) Format(s p1.State, verb rune)
func ConsAddressFromBech32(address string) (addr ConsAddress, err error)
func ConsAddressFromHex(address string) (addr ConsAddress, err error)

var ConsAddressKey p2.KeyCodec[ConsAddress]

type Context struct {
	baseCtx              p7.Context
	ms                   p8.MultiStore
	header               p9.Header
	headerHash           []byte
	chainID              string
	txBytes              []byte
	logger               p10.Logger
	voteInfo             []p4.VoteInfo
	gasMeter             p8.GasMeter
	blockGasMeter        p8.GasMeter
	checkTx              bool
	recheckTx            bool
	sigverifyTx          bool
	execMode             ExecMode
	minGasPrice          DecCoins
	consParams           p9.ConsensusParams
	eventManager         EventManagerI
	priority             int64
	kvGasConfig          p8.GasConfig
	transientKVGasConfig p8.GasConfig
	streamingManager     p8.StreamingManager
	cometInfo            p11.BlockInfo
	headerInfo           p12.Info
}

func (Context) Context() p7.Context
func (Context) MultiStore() p8.MultiStore
func (Context) BlockHeight() int64
func (Context) BlockTime() p13.Time
func (Context) ChainID() string
func (Context) TxBytes() []byte
func (Context) Logger() p10.Logger
func (Context) VoteInfos() []p4.VoteInfo
func (Context) GasMeter() p8.GasMeter
func (Context) BlockGasMeter() p8.GasMeter
func (Context) IsCheckTx() bool
func (Context) IsReCheckTx() bool
func (Context) IsSigverifyTx() bool
func (Context) ExecMode() ExecMode
func (Context) MinGasPrices() DecCoins
func (Context) EventManager() EventManagerI
func (Context) Priority() int64
func (Context) KVGasConfig() p8.GasConfig
func (Context) TransientKVGasConfig() p8.GasConfig
func (Context) StreamingManager() p8.StreamingManager
func (Context) CometInfo() p11.BlockInfo
func (Context) HeaderInfo() p12.Info
func (Context) BlockHeader() p9.Header
func (Context) HeaderHash() []byte
func (Context) ConsensusParams() p9.ConsensusParams
func (Context) Deadline() (deadline p13.Time, ok bool)
func (Context) Done() <-chan struct{}
func (Context) Err() error
func (Context) WithContext(ctx p7.Context) Context
func (Context) WithMultiStore(ms p8.MultiStore) Context
func (Context) WithBlockHeader(header p9.Header) Context
func (Context) WithHeaderHash(hash []byte) Context
func (Context) WithBlockTime(newTime p13.Time) Context
func (Context) WithProposer(addr ConsAddress) Context
func (Context) WithBlockHeight(height int64) Context
func (Context) WithChainID(chainID string) Context
func (Context) WithTxBytes(txBytes []byte) Context
func (Context) WithLogger(logger p10.Logger) Context
func (Context) WithVoteInfos(voteInfo []p4.VoteInfo) Context
func (Context) WithGasMeter(meter p8.GasMeter) Context
func (Context) WithBlockGasMeter(meter p8.GasMeter) Context
func (Context) WithKVGasConfig(gasConfig p8.GasConfig) Context
func (Context) WithTransientKVGasConfig(gasConfig p8.GasConfig) Context
func (Context) WithIsCheckTx(isCheckTx bool) Context
func (Context) WithIsReCheckTx(isRecheckTx bool) Context
func (Context) WithIsSigverifyTx(isSigverifyTx bool) Context
func (Context) WithExecMode(m ExecMode) Context
func (Context) WithMinGasPrices(gasPrices DecCoins) Context
func (Context) WithConsensusParams(params p9.ConsensusParams) Context
func (Context) WithEventManager(em EventManagerI) Context
func (Context) WithPriority(p int64) Context
func (Context) WithStreamingManager(sm p8.StreamingManager) Context
func (Context) WithCometInfo(cometInfo p11.BlockInfo) Context
func (Context) WithHeaderInfo(headerInfo p12.Info) Context
func (Context) IsZero() bool
func (Context) WithValue(key any, value any) Context
func (Context) Value(key any) any
func (Context) KVStore(key p8.StoreKey) p8.KVStore
func (Context) TransientStore(key p8.StoreKey) p8.KVStore
func (Context) CacheContext() (cc Context, writeCache func())

type ContextKey string

func ConvertCoin(coin Coin, denom string) (Coin, error)
func ConvertDecCoin(coin DecCoin, denom string) (DecCoin, error)
func CopyBytes(bz []byte) (ret []byte)

type CustomProtobufType interface {
	Marshal() ([]byte, error)
	MarshalJSON() ([]byte, error)
	MarshalTo(data []byte) (n int, err error)
	Size() int
	Unmarshal(data []byte) error
	UnmarshalJSON(data []byte) error
}
type DecCoin struct {
	Denom  string       "protobuf:\"bytes,1,opt,name=denom,proto3\" json:\"denom,omitempty\""
	Amount p5.LegacyDec "protobuf:\"bytes,2,opt,name=amount,proto3,customtype=cosmossdk.io/math.LegacyDec\" json:\"amount\""
}

func (*DecCoin) Reset()
func (*DecCoin) ProtoMessage()
func (*DecCoin) Descriptor() ([]byte, []int)
func (*DecCoin) XXX_Unmarshal(b []byte) error
func (*DecCoin) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*DecCoin) XXX_Merge(src p0.Message)
func (*DecCoin) XXX_Size() int
func (*DecCoin) XXX_DiscardUnknown()
func (*DecCoin) GetDenom() string
func (*DecCoin) Equal(that interface{}) bool
func (*DecCoin) Marshal() (dAtA []byte, err error)
func (*DecCoin) MarshalTo(dAtA []byte) (int, error)
func (*DecCoin) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*DecCoin) Size() (n int)
func (*DecCoin) Unmarshal(dAtA []byte) error
func (DecCoin) IsZero() bool
func (DecCoin) IsGTE(other DecCoin) bool
func (DecCoin) IsLT(other DecCoin) bool
func (DecCoin) IsEqual(other DecCoin) bool
func (DecCoin) Add(coinB DecCoin) DecCoin
func (DecCoin) Sub(coinB DecCoin) DecCoin
func (DecCoin) TruncateDecimal() (Coin, DecCoin)
func (DecCoin) IsPositive() bool
func (DecCoin) IsNegative() bool
func (DecCoin) String() string
func (DecCoin) Validate() error
func (DecCoin) IsValid() bool

type DecCoins []DecCoin

func (DecCoins) String() string
func (DecCoins) TruncateDecimal() (truncatedCoins Coins, changeCoins DecCoins)
func (DecCoins) Add(coinsB ...DecCoin) DecCoins
func (DecCoins) safeAdd(coinsB DecCoins) DecCoins
func (DecCoins) negative() DecCoins
func (DecCoins) Sub(coinsB DecCoins) DecCoins
func (DecCoins) SafeSub(coinsB DecCoins) (DecCoins, bool)
func (DecCoins) Intersect(coinsB DecCoins) DecCoins
func (DecCoins) GetDenomByIndex(i int) string
func (DecCoins) IsAnyNegative() bool
func (DecCoins) MulDec(d p5.LegacyDec) DecCoins
func (DecCoins) MulDecTruncate(d p5.LegacyDec) DecCoins
func (DecCoins) QuoDec(d p5.LegacyDec) DecCoins
func (DecCoins) QuoDecTruncate(d p5.LegacyDec) DecCoins
func (DecCoins) Empty() bool
func (DecCoins) AmountOf(denom string) p5.LegacyDec
func (DecCoins) Equal(coinsB DecCoins) bool
func (DecCoins) IsZero() bool
func (DecCoins) Validate() error
func (DecCoins) IsValid() bool
func (DecCoins) IsAllPositive() bool
func (DecCoins) Len() int
func (DecCoins) Less(i int, j int) bool
func (DecCoins) Swap(i int, j int)
func (DecCoins) Sort() DecCoins

type DecProto struct {
	Dec p5.LegacyDec "protobuf:\"bytes,1,opt,name=dec,proto3,customtype=cosmossdk.io/math.LegacyDec\" json:\"dec\""
}

func (*DecProto) Reset()
func (*DecProto) ProtoMessage()
func (*DecProto) Descriptor() ([]byte, []int)
func (*DecProto) XXX_Unmarshal(b []byte) error
func (*DecProto) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*DecProto) XXX_Merge(src p0.Message)
func (*DecProto) XXX_Size() int
func (*DecProto) XXX_DiscardUnknown()
func (*DecProto) Marshal() (dAtA []byte, err error)
func (*DecProto) MarshalTo(dAtA []byte) (int, error)
func (*DecProto) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*DecProto) Size() (n int)
func (*DecProto) Unmarshal(dAtA []byte) error
func (DecProto) String() string

var DefaultBondDenom string

func DefaultCoinDenomRegex() string

const DefaultKeyringServiceName = "cosmos"

var DefaultPowerReduction p5.Int

func EmptyEvents() Events

type EndBlock struct {
	ValidatorUpdates []p4.ValidatorUpdate
	Events           []p4.Event
}
type EndBlocker func(Context) (EndBlock, error)

var ErrEmptyHexAddress error
var ErrIntOverflowAbci error
var ErrIntOverflowCoin error
var ErrInvalidLengthAbci error
var ErrInvalidLengthCoin error
var ErrUnexpectedEndOfGroupAbci error
var ErrUnexpectedEndOfGroupCoin error

type Event struct {
	Type       string              "protobuf:\"bytes,1,opt,name=type,proto3\" json:\"type,omitempty\""
	Attributes []p4.EventAttribute "protobuf:\"bytes,2,rep,name=attributes,proto3\" json:\"attributes,omitempty\""
}

func (Event) AppendAttributes(attrs ...Attribute) Event
func (Event) GetAttribute(key string) (Attribute, bool)

type EventManager struct{ events Events }

func (*EventManager) Events() Events
func (*EventManager) EmitEvent(event Event)
func (*EventManager) EmitEvents(events Events)
func (*EventManager) OverrideEvents(events Events)
func (EventManager) ABCIEvents() []p4.Event
func (*EventManager) EmitTypedEvent(tev p0.Message) error
func (*EventManager) EmitTypedEvents(tevs ...p0.Message) error

type EventManagerI interface {
	ABCIEvents() []p4.Event
	EmitEvent(event Event)
	EmitEvents(events Events)
	EmitTypedEvent(tev p0.Message) error
	EmitTypedEvents(tevs ...p0.Message) error
	Events() Events
	OverrideEvents(events Events)
}

const EventTypeMessage = "message"
const EventTypeTx = "tx"

type Events []Event

func (Events) AppendEvent(event Event) Events
func (Events) AppendEvents(events Events) Events
func (Events) ToABCIEvents() []p4.Event
func (Events) GetAttributes(key string) ([]Attribute, bool)

type ExecMode uint8

const ExecModeCheck ExecMode = 0
const ExecModeFinalize ExecMode = 7
const ExecModePrepareProposal ExecMode = 3
const ExecModeProcessProposal ExecMode = 4
const ExecModeReCheck ExecMode = 1
const ExecModeSimulate ExecMode = 2
const ExecModeVerifyVoteExtension ExecMode = 6
const ExecModeVoteExtension ExecMode = 5

type ExtendVoteHandler func(Context, *p4.RequestExtendVote) (*p4.ResponseExtendVote, error)
type Fee interface {
	GetAmount() Coins
	GetGas() uint64
}
type FeeTx interface {
	FeeGranter() []byte
	FeePayer() []byte
	GetFee() Coins
	GetGas() uint64
	Tx
}

func FormatInvariant(module string, name string, msg string) string
func FormatTimeBytes(t p13.Time) []byte
func FormatTimeString(t p13.Time) string

const FullFundraiserPath = "m/44'/118'/0'/0/0"

type GasInfo struct {
	GasWanted uint64 "protobuf:\"varint,1,opt,name=gas_wanted,json=gasWanted,proto3\" json:\"gas_wanted,omitempty\""
	GasUsed   uint64 "protobuf:\"varint,2,opt,name=gas_used,json=gasUsed,proto3\" json:\"gas_used,omitempty\""
}

func (*GasInfo) Reset()
func (*GasInfo) ProtoMessage()
func (*GasInfo) Descriptor() ([]byte, []int)
func (*GasInfo) XXX_Unmarshal(b []byte) error
func (*GasInfo) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*GasInfo) XXX_Merge(src p0.Message)
func (*GasInfo) XXX_Size() int
func (*GasInfo) XXX_DiscardUnknown()
func (*GasInfo) GetGasWanted() uint64
func (*GasInfo) GetGasUsed() uint64
func (*GasInfo) Marshal() (dAtA []byte, err error)
func (*GasInfo) MarshalTo(dAtA []byte) (int, error)
func (*GasInfo) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*GasInfo) Size() (n int)
func (*GasInfo) Unmarshal(dAtA []byte) error
func (GasInfo) String() string
func GetBaseDenom() (string, error)
func GetConfig() *Config
func GetConsAddress(pubkey p3.PubKey) ConsAddress
func GetDenomUnit(denom string) (p5.LegacyDec, bool)
func GetFromBech32(bech32str string, prefix string) ([]byte, error)
func GetModuleNameFromTypeURL(input string) string
func GetMsgFromTypeURL(cdc p14.Codec, input string) (Msg, error)
func GetSealedConfig(ctx p7.Context) (*Config, error)

type HasMsgs interface{ GetMsgs() []Msg }
type HasValidateBasic interface{ ValidateBasic() error }
type InitChainer func(ctx Context, req *p4.RequestInitChain) (*p4.ResponseInitChain, error)

const Int string = "math.Int"

type IntProto struct {
	Int p5.Int "protobuf:\"bytes,1,opt,name=int,proto3,customtype=cosmossdk.io/math.Int\" json:\"int\""
}

func (*IntProto) Reset()
func (*IntProto) ProtoMessage()
func (*IntProto) Descriptor() ([]byte, []int)
func (*IntProto) XXX_Unmarshal(b []byte) error
func (*IntProto) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*IntProto) XXX_Merge(src p0.Message)
func (*IntProto) XXX_Size() int
func (*IntProto) XXX_DiscardUnknown()
func (*IntProto) Marshal() (dAtA []byte, err error)
func (*IntProto) MarshalTo(dAtA []byte) (int, error)
func (*IntProto) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*IntProto) Size() (n int)
func (*IntProto) Unmarshal(dAtA []byte) error
func (IntProto) String() string

var IntValue p2.ValueCodec[p5.Int]

type Invariant func(ctx Context) (string, bool)
type InvariantRegistry interface {
	RegisterRoute(moduleName string, route string, invar Invariant)
}
type Invariants []Invariant

func IsAddrCacheEnabled() bool

var IsAlphaNumeric func(s string) bool

func KeyringServiceName() string

const LegacyDec string = "math.LegacyDec"

var LegacyDecValue p2.ValueCodec[p5.LegacyDec]

type LegacyMsg interface {
	GetSigners() []AccAddress
	Msg
}

func LengthPrefixedAddressKey[T addressUnion](keyCodec p2.KeyCodec[T]) p2.KeyCodec[T]
func LogDeferred(logger p10.Logger, f func() error)

type MapCoins map[string]p5.Int

func (MapCoins) Add(coins ...Coin)
func (MapCoins) ToCoins() Coins
func MarkEventsToIndex(events []p4.Event, indexSet map[string]struct{}) []p4.Event

type ModuleAccountI interface {
	GetName() string
	GetPermissions() []string
	HasPermission(string) bool
	AccountI
}
type Msg = interface {
	ProtoMessage()
	Reset()
	String() string
}
type MsgData struct {
	MsgType string "protobuf:\"bytes,1,opt,name=msg_type,json=msgType,proto3\" json:\"msg_type,omitempty\""
	Data    []byte "protobuf:\"bytes,2,opt,name=data,proto3\" json:\"data,omitempty\""
}

func (*MsgData) Reset()
func (*MsgData) ProtoMessage()
func (*MsgData) Descriptor() ([]byte, []int)
func (*MsgData) XXX_Unmarshal(b []byte) error
func (*MsgData) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*MsgData) XXX_Merge(src p0.Message)
func (*MsgData) XXX_Size() int
func (*MsgData) XXX_DiscardUnknown()
func (*MsgData) GetMsgType() string
func (*MsgData) GetData() []byte
func (*MsgData) Marshal() (dAtA []byte, err error)
func (*MsgData) MarshalTo(dAtA []byte) (int, error)
func (*MsgData) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*MsgData) Size() (n int)
func (*MsgData) String() string
func (*MsgData) Unmarshal(dAtA []byte) error

const MsgInterfaceProtoName = "cosmos.base.v1beta1.Msg"

var MsgTypeURL func(msg p0.Message) string

func MustAccAddressFromBech32(address string) AccAddress
func MustBech32ifyAddressBytes(prefix string, bs []byte) string
func MustSortJSON(toSortJSON []byte) []byte
func MustValAddressFromBech32(address string) ValAddress
func NewABCIMessageLog(i uint32, log string, events Events) ABCIMessageLog
func NewAttribute(k string, v string) Attribute
func NewCoin(denom string, amount p5.Int) Coin
func NewCoins(coins ...Coin) Coins
func NewConfig() *Config
func NewContext(ms p8.MultiStore, header p9.Header, isCheckTx bool, logger p10.Logger) Context
func NewDecCoin(denom string, amount p5.Int) DecCoin
func NewDecCoinFromCoin(coin Coin) DecCoin
func NewDecCoinFromDec(denom string, amount p5.LegacyDec) DecCoin
func NewDecCoins(decCoins ...DecCoin) DecCoins
func NewDecCoinsFromCoins(coins ...Coin) DecCoins
func NewEvent(ty string, attrs ...Attribute) Event
func NewEventManager() *EventManager
func NewInt64Coin(denom string, amount int64) Coin
func NewInt64DecCoin(denom string, amount int64) DecCoin
func NewMapCoins(coins Coins) MapCoins
func NewResponseFormatBroadcastTx(res *p15.ResultBroadcastTx) *TxResponse
func NewResponseResultBlock(res *p15.ResultBlock, timestamp string) *p9.Block
func NewResponseResultTx(res *p15.ResultTx, anyTx *p16.Any, timestamp string) *TxResponse
func NewSearchBlocksResult(totalCount int64, count int64, page int64, limit int64, blocks []*p9.Block) *SearchBlocksResult
func NewSearchTxsResult(totalCount uint64, count uint64, page uint64, limit uint64, txs []*TxResponse) *SearchTxsResult
func NormalizeCoin(coin Coin) Coin
func NormalizeCoins(coins []DecCoin) Coins
func NormalizeDecCoin(coin DecCoin) DecCoin
func ParseABCILogs(logs string) (res ABCIMessageLogs, err error)
func ParseCoinNormalized(coinStr string) (coin Coin, err error)
func ParseCoinsNormalized(coinStr string) (Coins, error)
func ParseDecCoin(coinStr string) (coin DecCoin, err error)
func ParseDecCoins(coinsStr string) (DecCoins, error)
func ParseLengthPrefixedBytes(key []byte, startIndex int, sliceLength int) ([]byte, int)
func ParseTime(t any) (p13.Time, error)
func ParseTimeBytes(bz []byte) (p13.Time, error)
func ParseTypedEvent(event p4.Event) (p0.Message, error)

type PeerFilter func(info string) *p4.ResponseQuery
type PostDecorator interface {
	PostHandle(ctx Context, tx Tx, simulate bool, success bool, next PostHandler) (newCtx Context, err error)
}
type PostHandler func(ctx Context, tx Tx, simulate bool, success bool) (newCtx Context, err error)
type PreBlocker func(Context, *p4.RequestFinalizeBlock) (*ResponsePreBlock, error)
type Precommiter func(ctx Context)

const PrefixAccount = "acc"
const PrefixAddress = "addr"
const PrefixConsensus = "cons"
const PrefixOperator = "oper"
const PrefixPublic = "pub"
const PrefixValidator = "val"

type PrepareCheckStater func(ctx Context)
type PrepareProposalHandler func(Context, *p4.RequestPrepareProposal) (*p4.ResponsePrepareProposal, error)
type ProcessProposalHandler func(Context, *p4.RequestProcessProposal) (*p4.ResponseProcessProposal, error)

const Purpose = 44

func RegisterDenom(denom string, unit p5.LegacyDec) error
func RegisterInterfaces(registry p16.InterfaceRegistry)
func RegisterLegacyAminoCodec(cdc *p14.LegacyAmino)

type Request = Context
type ResponsePreBlock struct{ ConsensusParamsChanged bool }

func (ResponsePreBlock) IsConsensusParamsChanged() bool

type Result struct {
	Data         []byte     "protobuf:\"bytes,1,opt,name=data,proto3\" json:\"data,omitempty\""
	Log          string     "protobuf:\"bytes,2,opt,name=log,proto3\" json:\"log,omitempty\""
	Events       []p4.Event "protobuf:\"bytes,3,rep,name=events,proto3\" json:\"events\""
	MsgResponses []*p17.Any "protobuf:\"bytes,4,rep,name=msg_responses,json=msgResponses,proto3\" json:\"msg_responses,omitempty\""
}

func (*Result) Reset()
func (*Result) ProtoMessage()
func (*Result) Descriptor() ([]byte, []int)
func (*Result) XXX_Unmarshal(b []byte) error
func (*Result) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*Result) XXX_Merge(src p0.Message)
func (*Result) XXX_Size() int
func (*Result) XXX_DiscardUnknown()
func (*Result) Marshal() (dAtA []byte, err error)
func (*Result) MarshalTo(dAtA []byte) (int, error)
func (*Result) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*Result) Size() (n int)
func (*Result) Unmarshal(dAtA []byte) error
func (Result) String() string
func (Result) GetEvents() Events

type RunTx = func(txBytes []byte, tx Tx) (gInfo GasInfo, result *Result, anteEvents []p4.Event, err error)

const SdkContextKey ContextKey = "sdk-context"

type SearchBlocksResult struct {
	TotalCount int64       "protobuf:\"varint,1,opt,name=total_count,json=totalCount,proto3\" json:\"total_count,omitempty\""
	Count      int64       "protobuf:\"varint,2,opt,name=count,proto3\" json:\"count,omitempty\""
	PageNumber int64       "protobuf:\"varint,3,opt,name=page_number,json=pageNumber,proto3\" json:\"page_number,omitempty\""
	PageTotal  int64       "protobuf:\"varint,4,opt,name=page_total,json=pageTotal,proto3\" json:\"page_total,omitempty\""
	Limit      int64       "protobuf:\"varint,5,opt,name=limit,proto3\" json:\"limit,omitempty\""
	Blocks     []*p9.Block "protobuf:\"bytes,6,rep,name=blocks,proto3\" json:\"blocks,omitempty\""
}

func (*SearchBlocksResult) Reset()
func (*SearchBlocksResult) ProtoMessage()
func (*SearchBlocksResult) Descriptor() ([]byte, []int)
func (*SearchBlocksResult) XXX_Unmarshal(b []byte) error
func (*SearchBlocksResult) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SearchBlocksResult) XXX_Merge(src p0.Message)
func (*SearchBlocksResult) XXX_Size() int
func (*SearchBlocksResult) XXX_DiscardUnknown()
func (*SearchBlocksResult) GetTotalCount() int64
func (*SearchBlocksResult) GetCount() int64
func (*SearchBlocksResult) GetPageNumber() int64
func (*SearchBlocksResult) GetPageTotal() int64
func (*SearchBlocksResult) GetLimit() int64
func (*SearchBlocksResult) GetBlocks() []*p9.Block
func (*SearchBlocksResult) Marshal() (dAtA []byte, err error)
func (*SearchBlocksResult) MarshalTo(dAtA []byte) (int, error)
func (*SearchBlocksResult) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SearchBlocksResult) Size() (n int)
func (*SearchBlocksResult) String() string
func (*SearchBlocksResult) Unmarshal(dAtA []byte) error

type SearchTxsResult struct {
	TotalCount uint64        "protobuf:\"varint,1,opt,name=total_count,json=totalCount,proto3\" json:\"total_count,omitempty\""
	Count      uint64        "protobuf:\"varint,2,opt,name=count,proto3\" json:\"count,omitempty\""
	PageNumber uint64        "protobuf:\"varint,3,opt,name=page_number,json=pageNumber,proto3\" json:\"page_number,omitempty\""
	PageTotal  uint64        "protobuf:\"varint,4,opt,name=page_total,json=pageTotal,proto3\" json:\"page_total,omitempty\""
	Limit      uint64        "protobuf:\"varint,5,opt,name=limit,proto3\" json:\"limit,omitempty\""
	Txs        []*TxResponse "protobuf:\"bytes,6,rep,name=txs,proto3\" json:\"txs,omitempty\""
}

func (*SearchTxsResult) Reset()
func (*SearchTxsResult) ProtoMessage()
func (*SearchTxsResult) Descriptor() ([]byte, []int)
func (*SearchTxsResult) XXX_Unmarshal(b []byte) error
func (*SearchTxsResult) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SearchTxsResult) XXX_Merge(src p0.Message)
func (*SearchTxsResult) XXX_Size() int
func (*SearchTxsResult) XXX_DiscardUnknown()
func (*SearchTxsResult) GetTotalCount() uint64
func (*SearchTxsResult) GetCount() uint64
func (*SearchTxsResult) GetPageNumber() uint64
func (*SearchTxsResult) GetPageTotal() uint64
func (*SearchTxsResult) GetLimit() uint64
func (*SearchTxsResult) GetTxs() []*TxResponse
func (*SearchTxsResult) Marshal() (dAtA []byte, err error)
func (*SearchTxsResult) MarshalTo(dAtA []byte) (int, error)
func (*SearchTxsResult) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SearchTxsResult) Size() (n int)
func (*SearchTxsResult) String() string
func (*SearchTxsResult) Unmarshal(dAtA []byte) error
func (SearchTxsResult) UnpackInterfaces(unpacker p16.AnyUnpacker) error
func SetAddrCacheEnabled(enabled bool)
func SetBaseDenom(denom string) error
func SetCoinDenomRegex(reFn func() string)

type Signature interface {
	GetPubKey() p3.PubKey
	GetSignature() []byte
}
type SimulationResponse struct {
	GasInfo "protobuf:\"bytes,1,opt,name=gas_info,json=gasInfo,proto3,embedded=gas_info\" json:\"gas_info\""
	Result  *Result "protobuf:\"bytes,2,opt,name=result,proto3\" json:\"result,omitempty\""
}

func (*SimulationResponse) Reset()
func (*SimulationResponse) ProtoMessage()
func (*SimulationResponse) Descriptor() ([]byte, []int)
func (*SimulationResponse) XXX_Unmarshal(b []byte) error
func (*SimulationResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*SimulationResponse) XXX_Merge(src p0.Message)
func (*SimulationResponse) XXX_Size() int
func (*SimulationResponse) XXX_DiscardUnknown()
func (*SimulationResponse) GetResult() *Result
func (*SimulationResponse) Marshal() (dAtA []byte, err error)
func (*SimulationResponse) MarshalTo(dAtA []byte) (int, error)
func (*SimulationResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*SimulationResponse) Size() (n int)
func (*SimulationResponse) Unmarshal(dAtA []byte) error
func SortJSON(toSortJSON []byte) ([]byte, error)

const SortableTimeFormat = "2006-01-02T15:04:05.000000000"

type StringEvent struct {
	Type       string      "protobuf:\"bytes,1,opt,name=type,proto3\" json:\"type,omitempty\""
	Attributes []Attribute "protobuf:\"bytes,2,rep,name=attributes,proto3\" json:\"attributes\""
}

func (*StringEvent) Reset()
func (*StringEvent) ProtoMessage()
func (*StringEvent) Descriptor() ([]byte, []int)
func (*StringEvent) XXX_Unmarshal(b []byte) error
func (*StringEvent) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*StringEvent) XXX_Merge(src p0.Message)
func (*StringEvent) XXX_Size() int
func (*StringEvent) XXX_DiscardUnknown()
func (*StringEvent) GetType() string
func (*StringEvent) GetAttributes() []Attribute
func (*StringEvent) Marshal() (dAtA []byte, err error)
func (*StringEvent) MarshalTo(dAtA []byte) (int, error)
func (*StringEvent) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*StringEvent) Size() (n int)
func (*StringEvent) String() string
func (*StringEvent) Unmarshal(dAtA []byte) error

type StringEvents []StringEvent

func (StringEvents) String() string
func StringifyEvent(e p4.Event) StringEvent
func StringifyEvents(events []p4.Event) StringEvents

type Terminator struct{}

func (Terminator) AnteHandle(ctx Context, _ Tx, _ bool, _ AnteHandler) (Context, error)
func (Terminator) PostHandle(ctx Context, _ Tx, _ bool, _ bool, _ PostHandler) (Context, error)

var TimeKey p2.KeyCodec[p13.Time]

func TokensFromConsensusPower(power int64, powerReduction p5.Int) p5.Int
func TokensToConsensusPower(tokens p5.Int, powerReduction p5.Int) int64

type Tx interface {
	GetMsgsV2() ([]p18.Message, error)
	HasMsgs
}
type TxDecoder func(txBytes []byte) (Tx, error)
type TxEncoder func(tx Tx) ([]byte, error)
type TxMsgData struct {
	Data         []*MsgData "protobuf:\"bytes,1,rep,name=data,proto3\" json:\"data,omitempty\""
	MsgResponses []*p17.Any "protobuf:\"bytes,2,rep,name=msg_responses,json=msgResponses,proto3\" json:\"msg_responses,omitempty\""
}

func (*TxMsgData) Reset()
func (*TxMsgData) ProtoMessage()
func (*TxMsgData) Descriptor() ([]byte, []int)
func (*TxMsgData) XXX_Unmarshal(b []byte) error
func (*TxMsgData) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxMsgData) XXX_Merge(src p0.Message)
func (*TxMsgData) XXX_Size() int
func (*TxMsgData) XXX_DiscardUnknown()
func (*TxMsgData) GetData() []*MsgData
func (*TxMsgData) GetMsgResponses() []*p17.Any
func (*TxMsgData) Marshal() (dAtA []byte, err error)
func (*TxMsgData) MarshalTo(dAtA []byte) (int, error)
func (*TxMsgData) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxMsgData) Size() (n int)
func (*TxMsgData) String() string
func (*TxMsgData) Unmarshal(dAtA []byte) error

type TxResponse struct {
	Height    int64           "protobuf:\"varint,1,opt,name=height,proto3\" json:\"height,omitempty\""
	TxHash    string          "protobuf:\"bytes,2,opt,name=txhash,proto3\" json:\"txhash,omitempty\""
	Codespace string          "protobuf:\"bytes,3,opt,name=codespace,proto3\" json:\"codespace,omitempty\""
	Code      uint32          "protobuf:\"varint,4,opt,name=code,proto3\" json:\"code,omitempty\""
	Data      string          "protobuf:\"bytes,5,opt,name=data,proto3\" json:\"data,omitempty\""
	RawLog    string          "protobuf:\"bytes,6,opt,name=raw_log,json=rawLog,proto3\" json:\"raw_log,omitempty\""
	Logs      ABCIMessageLogs "protobuf:\"bytes,7,rep,name=logs,proto3,castrepeated=ABCIMessageLogs\" json:\"logs\""
	Info      string          "protobuf:\"bytes,8,opt,name=info,proto3\" json:\"info,omitempty\""
	GasWanted int64           "protobuf:\"varint,9,opt,name=gas_wanted,json=gasWanted,proto3\" json:\"gas_wanted,omitempty\""
	GasUsed   int64           "protobuf:\"varint,10,opt,name=gas_used,json=gasUsed,proto3\" json:\"gas_used,omitempty\""
	Tx        *p17.Any        "protobuf:\"bytes,11,opt,name=tx,proto3\" json:\"tx,omitempty\""
	Timestamp string          "protobuf:\"bytes,12,opt,name=timestamp,proto3\" json:\"timestamp,omitempty\""
	Events    []p4.Event      "protobuf:\"bytes,13,rep,name=events,proto3\" json:\"events\""
}

func (*TxResponse) Reset()
func (*TxResponse) ProtoMessage()
func (*TxResponse) Descriptor() ([]byte, []int)
func (*TxResponse) XXX_Unmarshal(b []byte) error
func (*TxResponse) XXX_Marshal(b []byte, deterministic bool) ([]byte, error)
func (*TxResponse) XXX_Merge(src p0.Message)
func (*TxResponse) XXX_Size() int
func (*TxResponse) XXX_DiscardUnknown()
func (*TxResponse) Marshal() (dAtA []byte, err error)
func (*TxResponse) MarshalTo(dAtA []byte) (int, error)
func (*TxResponse) MarshalToSizedBuffer(dAtA []byte) (int, error)
func (*TxResponse) Size() (n int)
func (*TxResponse) Unmarshal(dAtA []byte) error
func (TxResponse) String() string
func (TxResponse) Empty() bool
func (TxResponse) UnpackInterfaces(unpacker p16.AnyUnpacker) error
func (TxResponse) GetTx() HasMsgs

type TxWithMemo interface {
	GetMemo() string
	Tx
}
type TxWithTimeoutHeight interface {
	GetTimeoutHeight() uint64
	Tx
}
type TxWithTimeoutTimeStamp interface {
	GetTimeoutTimeStamp() p13.Time
	Tx
}
type TxWithUnordered interface {
	GetUnordered() bool
	TxWithTimeoutTimeStamp
}

func TypedEventToEvent(tev p0.Message) (Event, error)

const Uint string = "math.Uint"

func Uint64ToBigEndian(i uint64) []byte

var UintValue p2.ValueCodec[p5.Uint]

func UnwrapSDKContext(ctx p7.Context) Context

type ValAddress []byte

func (ValAddress) Equals(va2 Address) bool
func (ValAddress) Empty() bool
func (ValAddress) Marshal() ([]byte, error)
func (*ValAddress) Unmarshal(data []byte) error
func (ValAddress) MarshalJSON() ([]byte, error)
func (ValAddress) MarshalYAML() (any, error)
func (*ValAddress) UnmarshalJSON(data []byte) error
func (*ValAddress) UnmarshalYAML(data []byte) error
func (ValAddress) Bytes() []byte
func (ValAddress) String() string
func (ValAddress) Format(s p1.State, verb rune)
func ValAddressFromBech32(address string) (addr ValAddress, err error)
func ValAddressFromHex(address string) (addr ValAddress, err error)

var ValAddressKey p2.KeyCodec[ValAddress]

func ValidateDenom(denom string) error

const ValidatorUpdateDelay int64 = 1

func VerifyAddressFormat(bz []byte) error

type VerifyVoteExtensionHandler func(Context, *p4.RequestVerifyVoteExtension) (*p4.ResponseVerifyVoteExtension, error)

func WrapSDKContext(ctx Context) p7.Context
func WrapServiceResult(ctx Context, res p0.Message, err error) (*Result, error)

type addressUnion interface {
	String() string
	AccAddress | ValAddress | ConsAddress
}
