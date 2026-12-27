// Declarations of github.com/cosmos/cosmos-sdk/types/simulation at v0.53.8 (declarations only, no body).

package simulation

import (
	p6 "cosmossdk.io/collections"
	p9 "cosmossdk.io/math"
	p2 "encoding/json"
	p8 "github.com/cosmos/cosmos-sdk/baseapp"
	p0 "github.com/cosmos/cosmos-sdk/crypto/types"
	p1 "github.com/cosmos/cosmos-sdk/types"
	p7 "github.com/cosmos/cosmos-sdk/types/kv"
	p3 "math/rand"
	p5 "testing"
	p4 "time"
)

type Account struct {
	PrivKey       p0.PrivKey
	PubKey        p0.PubKey
	Address       p1.AccAddress
	ConsKey       p0.PrivKey
	AddressBech32 string
}

func (Account) Equals(acc2 Account) bool

type AppParams map[string]p2.RawMessage

func (AppParams) GetOrGenerate(key string, ptr any, r *p3.Rand, ps ParamSimulator)

type AppStateFn func(r *p3.Rand, accs []Account, config Config) (appState p2.RawMessage, accounts []Account, chainId string, genesisTimestamp p4.Time)
type Config struct {
	GenesisFile        string
	ParamsFile         string
	ExportParamsPath   string
	ExportParamsHeight int
	ExportStatePath    string
	ExportStatsPath    string
	Seed               int64
	InitialBlockHeight int
	GenesisTime        int64
	NumBlocks          int
	BlockSize          int
	ChainID            string
	Lean               bool
	Commit             bool
	DBBackend          string
	BlockMaxGas        int64
	FuzzSeed           []byte
	TB                 p5.TB
	FauxMerkle         bool
	OnOperation        bool
	AllInvariants      bool
}

func (Config) shallowCopy() Config
func (Config) With(tb p5.TB, seed int64, fuzzSeed []byte) Config

type Content interface {
	GetDescription() string
	GetTitle() string
	ProposalRoute() string
	ProposalType() string
	String() string
	ValidateBasic() error
}
type ContentSimulatorFn func(r *p3.Rand, ctx p1.Context, accs []Account) Content

func DeriveRand(r *p3.Rand) *p3.Rand
func FindAccount(accs []Account, address p1.Address) (Account, bool)

type FutureOperation struct {
	BlockHeight int
	BlockTime   p4.Time
	Op          Operation
}
type LegacyParamChange interface {
	ComposedKey() string
	Key() string
	SimValue() SimValFn
	Subspace() string
}
type MsgSimulatorFn func(r *p3.Rand, ctx p1.Context, accs []Account) p1.Msg

func NewOperationMsg(msg p1.Msg, ok bool, comment string) OperationMsg
func NewOperationMsgBasic(moduleName string, msgType string, comment string, ok bool, msg []byte) OperationMsg
func NewStoreDecoderFuncFromCollectionsSchema(schema p6.Schema) func(kvA p7.Pair, kvB p7.Pair) string
func NoOpMsg(moduleName string, msgType string, comment string) OperationMsg

type Operation func(r *p3.Rand, app *p8.BaseApp, ctx p1.Context, accounts []Account, chainID string) (OperationMsg OperationMsg, futureOps []FutureOperation, err error)
type OperationMsg struct {
	Route   string "json:\"route\" yaml:\"route\""
	Name    string "json:\"name\" yaml:\"name\""
	Comment string "json:\"comment\" yaml:\"comment\""
	OK      bool   "json:\"ok\" yaml:\"ok\""
	Msg     []byte "json:\"msg\" yaml:\"msg\""
}

func (OperationMsg) String() string
func (OperationMsg) MustMarshal() p2.RawMessage
func (OperationMsg) LogEvent(eventLogger func(route string, op string, evResult string))

type ParamSimulator func(r *p3.Rand)
type Params interface {
	BlockSizeTransitionMatrix() TransitionMatrix
	EvidenceFraction() float64
	InitialLivenessWeightings() []int
	LivenessTransitionMatrix() TransitionMatrix
	NumKeys() int
	PastEvidenceFraction() float64
}

func RandIntBetween(r *p3.Rand, min int, max int) int
func RandPositiveInt(r *p3.Rand, max p9.Int) (p9.Int, error)
func RandStringOfLength(r *p3.Rand, n int) string
func RandSubsetCoins(r *p3.Rand, coins p1.Coins) p1.Coins
func RandTimestamp(r *p3.Rand) p4.Time
func RandomAcc(r *p3.Rand, accs []Account) (Account, int)

type RandomAccountFn func(r *p3.Rand, n int) []Account

func RandomAccounts(r *p3.Rand, n int) []Account
func RandomAmount(r *p3.Rand, max p9.Int) p9.Int
func RandomDecAmount(r *p3.Rand, max p9.LegacyDec) p9.LegacyDec
func RandomFees(r *p3.Rand, _ p1.Context, spendableCoins p1.Coins) (p1.Coins, error)

type SelectOpFn func(r *p3.Rand) Operation
type SimValFn func(r *p3.Rand) string
type StoreDecoderRegistry map[string]func(kvA p7.Pair, kvB p7.Pair) string
type TransitionMatrix interface{ NextState(r *p3.Rand, i int) int }
type WeightedOperation interface {
	Op() Operation
	Weight() int
}
type WeightedProposalContent interface {
	AppParamsKey() string
	ContentSimulatorFn() ContentSimulatorFn
	DefaultWeight() int
}
type WeightedProposalMsg interface {
	AppParamsKey() string
	DefaultWeight() int
	MsgSimulatorFn() MsgSimulatorFn
}
