// Declarations of github.com/cosmos/cosmos-sdk/client at v0.53.8 (declarations only, no body).

package client

import (
	p3 "context"
	p25 "cosmossdk.io/x/tx/signing"
	p13 "encoding/json"
	p15 "github.com/cometbft/cometbft/abci/types"
	p5 "github.com/cometbft/cometbft/rpc/client"
	p19 "github.com/cometbft/cometbft/rpc/client/http"
	p4 "github.com/cometbft/cometbft/rpc/core/types"
	p2 "github.com/cometbft/cometbft/types"
	p7 "github.com/cosmos/cosmos-sdk/codec"
	p8 "github.com/cosmos/cosmos-sdk/codec/types"
	p10 "github.com/cosmos/cosmos-sdk/crypto/keyring"
	p1 "github.com/cosmos/cosmos-sdk/crypto/types"
	p17 "github.com/cosmos/cosmos-sdk/server/config"
	p0 "github.com/cosmos/cosmos-sdk/types"
	p20 "github.com/cosmos/cosmos-sdk/types/query"
	p21 "github.com/cosmos/cosmos-sdk/types/tx"
	p23 "github.com/cosmos/cosmos-sdk/types/tx/signing"
	p22 "github.com/cosmos/cosmos-sdk/x/auth/signing"
	p12 "github.com/cosmos/gogoproto/proto"
	p18 "github.com/spf13/cobra"
	p16 "github.com/spf13/pflag"
	p11 "github.com/spf13/viper"
	p6 "google.golang.org/grpc"
	p14 "google.golang.org/grpc/encoding"
	p9 "io"
	p24 "time"
)

type Account interface {
	GetAccountNumber() uint64
	GetAddress() p0.AccAddress
	GetPubKey() p1.PubKey
	GetSequence() uint64
}
type AccountRetriever interface {
	EnsureExists(clientCtx Context, addr p0.AccAddress) error
	GetAccount(clientCtx Context, addr p0.AccAddress) (Account, error)
	GetAccountNumberSequence(clientCtx Context, addr p0.AccAddress) (accNum uint64, accSeq uint64, err error)
	GetAccountWithHeight(clientCtx Context, addr p0.AccAddress) (Account, int64, error)
}

func CamelCaseToString(str string) string
func CheckCometError(err error, tx p2.Tx) *p0.TxResponse
func CheckTendermintError(err error, tx p2.Tx) *p0.TxResponse

const ClientContextKey p0.ContextKey = "client.context"

type CometRPC interface {
	Block(ctx p3.Context, height *int64) (*p4.ResultBlock, error)
	BlockByHash(ctx p3.Context, hash []byte) (*p4.ResultBlock, error)
	BlockResults(ctx p3.Context, height *int64) (*p4.ResultBlockResults, error)
	BlockSearch(ctx p3.Context, query string, page *int, perPage *int, orderBy string) (*p4.ResultBlockSearch, error)
	BlockchainInfo(ctx p3.Context, minHeight int64, maxHeight int64) (*p4.ResultBlockchainInfo, error)
	Commit(ctx p3.Context, height *int64) (*p4.ResultCommit, error)
	Status(p3.Context) (*p4.ResultStatus, error)
	Tx(ctx p3.Context, hash []byte, prove bool) (*p4.ResultTx, error)
	TxSearch(ctx p3.Context, query string, prove bool, page *int, perPage *int, orderBy string) (*p4.ResultTxSearch, error)
	Validators(ctx p3.Context, height *int64, page *int, perPage *int) (*p4.ResultValidators, error)
	p5.ABCIClient
}
type Context struct {
	FromAddress           p0.AccAddress
	Client                CometRPC
	GRPCClient            *p6.ClientConn
	GRPCConnProvider      *GRPCConnProvider
	ChainID               string
	Codec                 p7.Codec
	InterfaceRegistry     p8.InterfaceRegistry
	Input                 p9.Reader
	Keyring               p10.Keyring
	KeyringOptions        []p10.Option
	KeyringDir            string
	KeyringDefaultKeyName string
	Output                p9.Writer
	OutputFormat          string
	Height                int64
	HomeDir               string
	From                  string
	BroadcastMode         string
	FromName              string
	SignModeStr           string
	UseLedger             bool
	Simulate              bool
	GenerateOnly          bool
	Offline               bool
	SkipConfirm           bool
	TxConfig              TxConfig
	AccountRetriever      AccountRetriever
	NodeURI               string
	FeePayer              p0.AccAddress
	FeeGranter            p0.AccAddress
	Viper                 *p11.Viper
	LedgerHasProtobuf     bool
	PreprocessTxHook      PreprocessTxFn
	IsAux                 bool
	LegacyAmino           *p7.LegacyAmino
	CmdContext            p3.Context
}

func (Context) BroadcastTx(txBytes []byte) (res *p0.TxResponse, err error)
func (Context) BroadcastTxSync(txBytes []byte) (*p0.TxResponse, error)
func (Context) BroadcastTxAsync(txBytes []byte) (*p0.TxResponse, error)
func (Context) WithCmdContext(c p3.Context) Context
func (Context) WithKeyring(k p10.Keyring) Context
func (Context) WithKeyringOptions(opts ...p10.Option) Context
func (Context) WithInput(r p9.Reader) Context
func (Context) WithCodec(m p7.Codec) Context
func (Context) WithLegacyAmino(cdc *p7.LegacyAmino) Context
func (Context) WithOutput(w p9.Writer) Context
func (Context) WithFrom(from string) Context
func (Context) WithOutputFormat(format string) Context
func (Context) WithNodeURI(nodeURI string) Context
func (Context) WithHeight(height int64) Context
func (Context) WithClient(client CometRPC) Context
func (Context) WithGRPCClient(grpcClient *p6.ClientConn) Context
func (Context) WithGRPCConnProvider(provider *GRPCConnProvider) Context
func (Context) GetGRPCConn(height int64) *p6.ClientConn
func (Context) WithUseLedger(useLedger bool) Context
func (Context) WithChainID(chainID string) Context
func (Context) WithHomeDir(dir string) Context
func (Context) WithKeyringDir(dir string) Context
func (Context) WithKeyringDefaultKeyName(keyName string) Context
func (Context) WithGenerateOnly(generateOnly bool) Context
func (Context) WithSimulation(simulate bool) Context
func (Context) WithOffline(offline bool) Context
func (Context) WithFromName(name string) Context
func (Context) WithFromAddress(addr p0.AccAddress) Context
func (Context) WithFeePayerAddress(addr p0.AccAddress) Context
func (Context) WithFeeGranterAddress(addr p0.AccAddress) Context
func (Context) WithBroadcastMode(mode string) Context
func (Context) WithSignModeStr(signModeStr string) Context
func (Context) WithSkipConfirmation(skip bool) Context
func (Context) WithTxConfig(generator TxConfig) Context
func (Context) WithAccountRetriever(retriever AccountRetriever) Context
func (Context) WithInterfaceRegistry(interfaceRegistry p8.InterfaceRegistry) Context
func (Context) WithViper(prefix string) Context
func (Context) WithAux(isAux bool) Context
func (Context) WithLedgerHasProtobuf(val bool) Context
func (Context) WithPreprocessTxHook(preprocessFn PreprocessTxFn) Context
func (Context) PrintString(str string) error
func (Context) PrintBytes(o []byte) error
func (Context) PrintProto(toPrint p12.Message) error
func (Context) PrintObjectLegacy(toPrint any) error
func (Context) PrintRaw(toPrint p13.RawMessage) error
func (Context) printOutput(out []byte) error
func (Context) Invoke(grpcCtx p3.Context, method string, req any, reply any, opts ...p6.CallOption) (err error)
func (Context) NewStream(p3.Context, *p6.StreamDesc, string, ...p6.CallOption) (p6.ClientStream, error)
func (Context) gRPCCodec() p14.Codec
func (Context) GetNode() (CometRPC, error)
func (Context) Query(path string) ([]byte, int64, error)
func (Context) QueryWithData(path string, data []byte) ([]byte, int64, error)
func (Context) QueryStore(key []byte, storeName string) ([]byte, int64, error)
func (Context) QueryABCI(req p15.RequestQuery) (p15.ResponseQuery, error)
func (Context) GetFromAddress() p0.AccAddress
func (Context) GetFeePayerAddress() p0.AccAddress
func (Context) GetFeeGranterAddress() p0.AccAddress
func (Context) GetFromName() string
func (Context) queryABCI(req p15.RequestQuery) (p15.ResponseQuery, error)
func (Context) query(path string, key []byte) ([]byte, int64, error)
func (Context) queryStore(key []byte, storeName string, endPath string) ([]byte, int64, error)

type ExtendedTxBuilder interface{ SetExtensionOptions(extOpts ...*p8.Any) }

func FlagSetWithPageKeyDecoded(flagSet *p16.FlagSet) (*p16.FlagSet, error)

type GRPCConn interface {
	GetGRPCConn(height int64) *p6.ClientConn
}
type GRPCConnProvider struct {
	DefaultConn     *p6.ClientConn
	HistoricalConns p17.HistoricalGRPCConnections
}

func (*GRPCConnProvider) GetGRPCConn(height int64) *p6.ClientConn
func GetClientContextFromCmd(cmd *p18.Command) Context
func GetClientQueryContext(cmd *p18.Command) (Context, error)
func GetClientTxContext(cmd *p18.Command) (Context, error)
func GetFromFields(clientCtx Context, kr p10.Keyring, from string) (p0.AccAddress, string, p10.KeyType, error)
func GetHeightFromMetadata(grpcCtx p3.Context) int64

type MockAccountRetriever struct {
	ReturnAccNum uint64
	ReturnAccSeq uint64
}

func (MockAccountRetriever) GetAccount(_ Context, _ p0.AccAddress) (Account, error)
func (MockAccountRetriever) GetAccountWithHeight(_ Context, _ p0.AccAddress) (Account, int64, error)
func (MockAccountRetriever) EnsureExists(_ Context, _ p0.AccAddress) error
func (MockAccountRetriever) GetAccountNumberSequence(_ Context, _ p0.AccAddress) (uint64, uint64, error)
func MustFlagSetWithPageKeyDecoded(flagSet *p16.FlagSet) *p16.FlagSet
func NewClientFromNode(nodeURI string) (*p19.HTTP, error)
func NewGRPCConnProvider(defaultConn *p6.ClientConn, historicalConns p17.HistoricalGRPCConnections) *GRPCConnProvider
func NewKeyringFromBackend(ctx Context, backend string) (p10.Keyring, error)
func Paginate(numObjs int, page int, limit int, defLimit int) (start int, end int)

type PreprocessTxFn func(chainID string, key p10.KeyType, tx TxBuilder) error

func ReadPageRequest(flagSet *p16.FlagSet) (*p20.PageRequest, error)
func ReadPersistentCommandFlags(clientCtx Context, flagSet *p16.FlagSet) (Context, error)
func SetCmdClientContext(cmd *p18.Command, clientCtx Context) error
func SetCmdClientContextHandler(clientCtx Context, cmd *p18.Command) (err error)

type TestAccount struct {
	Address p0.AccAddress
	Num     uint64
	Seq     uint64
}

func (TestAccount) GetAddress() p0.AccAddress
func (TestAccount) GetPubKey() p1.PubKey
func (TestAccount) GetAccountNumber() uint64
func (TestAccount) GetSequence() uint64

type TestAccountRetriever struct{ Accounts map[string]TestAccount }

func (TestAccountRetriever) GetAccount(_ Context, addr p0.AccAddress) (Account, error)
func (TestAccountRetriever) GetAccountWithHeight(clientCtx Context, addr p0.AccAddress) (Account, int64, error)
func (TestAccountRetriever) EnsureExists(_ Context, addr p0.AccAddress) error
func (TestAccountRetriever) GetAccountNumberSequence(_ Context, addr p0.AccAddress) (accNum uint64, accSeq uint64, err error)

type TxBuilder interface {
	AddAuxSignerData(p21.AuxSignerData) error
	GetTx() p22.Tx
	SetFeeAmount(amount p0.Coins)
	SetFeeGranter(feeGranter p0.AccAddress)
	SetFeePayer(feePayer p0.AccAddress)
	SetGasLimit(limit uint64)
	SetMemo(memo string)
	SetMsgs(msgs ...p0.Msg) error
	SetSignatures(signatures ...p23.SignatureV2) error
	SetTimeoutHeight(height uint64)
	SetTimeoutTimestamp(timestamp p24.Time)
	SetUnordered(v bool)
}
type TxConfig interface {
	NewTxBuilder() TxBuilder
	SignModeHandler() *p25.HandlerMap
	SigningContext() *p25.Context
	WrapTxBuilder(p0.Tx) (TxBuilder, error)
	TxEncodingConfig
}
type TxEncodingConfig interface {
	MarshalSignatureJSON([]p23.SignatureV2) ([]byte, error)
	TxDecoder() p0.TxDecoder
	TxEncoder() p0.TxEncoder
	TxJSONDecoder() p0.TxDecoder
	TxJSONEncoder() p0.TxEncoder
	UnmarshalSignatureJSON([]byte) ([]p23.SignatureV2, error)
}

func TxServiceBroadcast(_ p3.Context, clientCtx Context, req *p21.BroadcastTxRequest) (*p21.BroadcastTxResponse, error)
func ValidateCmd(cmd *p18.Command, args []string) error
func ValidatePromptAddress(input string) error
func ValidatePromptCoins(input string) error
func ValidatePromptNotEmpty(input string) error
func ValidatePromptURL(input string) error
