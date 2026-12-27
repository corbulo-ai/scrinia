// Declarations of github.com/cosmos/cosmos-sdk/types/module at v0.53.8 (declarations only, no body).

package module

import (
	p10 "context"
	p0 "cosmossdk.io/core/appmodule"
	p13 "cosmossdk.io/math"
	p6 "encoding/json"
	p11 "github.com/cometbft/cometbft/abci/types"
	p1 "github.com/cosmos/cosmos-sdk/client"
	p4 "github.com/cosmos/cosmos-sdk/codec"
	p3 "github.com/cosmos/cosmos-sdk/codec/types"
	p9 "github.com/cosmos/cosmos-sdk/types"
	p5 "github.com/cosmos/cosmos-sdk/types/simulation"
	p8 "github.com/cosmos/gogoproto/grpc"
	p2 "github.com/grpc-ecosystem/grpc-gateway/runtime"
	p7 "github.com/spf13/cobra"
	p12 "math/rand"
	p14 "time"
)

type AppModule interface {
	p0.AppModule
	AppModuleBasic
}
type AppModuleBasic interface {
	RegisterGRPCGatewayRoutes(p1.Context, *p2.ServeMux)
	RegisterInterfaces(p3.InterfaceRegistry)
	RegisterLegacyAminoCodec(*p4.LegacyAmino)
	HasName
}
type AppModuleGenesis interface {
	AppModuleBasic
	HasABCIGenesis
}
type AppModuleSimulation interface {
	GenerateGenesisState(input *SimulationState)
	RegisterStoreDecoder(p5.StoreDecoderRegistry)
	WeightedOperations(simState SimulationState) []p5.WeightedOperation
}
type BasicManager map[string]AppModuleBasic

func (BasicManager) RegisterLegacyAminoCodec(cdc *p4.LegacyAmino)
func (BasicManager) RegisterInterfaces(registry p3.InterfaceRegistry)
func (BasicManager) DefaultGenesis(cdc p4.JSONCodec) map[string]p6.RawMessage
func (BasicManager) ValidateGenesis(cdc p4.JSONCodec, txEncCfg p1.TxEncodingConfig, genesisData map[string]p6.RawMessage) error
func (BasicManager) RegisterGRPCGatewayRoutes(clientCtx p1.Context, rtr *p2.ServeMux)
func (BasicManager) AddTxCommands(rootTxCmd *p7.Command)
func (BasicManager) AddQueryCommands(rootQueryCmd *p7.Command)

type Configurator interface {
	Error() error
	MsgServer() p8.Server
	QueryServer() p8.Server
	RegisterMigration(moduleName string, fromVersion uint64, handler MigrationHandler) error
	p8.Server
}

func CoreAppModuleAdaptor(name string, module p0.AppModule) AppModule
func CoreAppModuleBasicAdaptor(name string, module p0.AppModule) AppModule
func DefaultMigrationsOrder(modules []string) []string

type GenesisOnlyAppModule struct{ AppModuleGenesis }

func (GenesisOnlyAppModule) IsOnePerModuleType()
func (GenesisOnlyAppModule) IsAppModule()
func (GenesisOnlyAppModule) RegisterInvariants(_ p9.InvariantRegistry)
func (GenesisOnlyAppModule) ConsensusVersion() uint64

type HasABCIEndBlock interface {
	EndBlock(p10.Context) ([]p11.ValidatorUpdate, error)
	AppModule
}
type HasABCIEndblock interface {
	EndBlock(p10.Context) ([]p11.ValidatorUpdate, error)
	AppModule
}
type HasABCIGenesis interface {
	ExportGenesis(p9.Context, p4.JSONCodec) p6.RawMessage
	InitGenesis(p9.Context, p4.JSONCodec, p6.RawMessage) []p11.ValidatorUpdate
	HasGenesisBasics
}
type HasConsensusVersion interface{ ConsensusVersion() uint64 }
type HasGenesis interface {
	ExportGenesis(p9.Context, p4.JSONCodec) p6.RawMessage
	InitGenesis(p9.Context, p4.JSONCodec, p6.RawMessage)
	HasGenesisBasics
}
type HasGenesisBasics interface {
	DefaultGenesis(p4.JSONCodec) p6.RawMessage
	ValidateGenesis(p4.JSONCodec, p1.TxEncodingConfig, p6.RawMessage) error
}
type HasInvariants interface{ RegisterInvariants(p9.InvariantRegistry) }
type HasName interface{ Name() string }
type HasProposalContents interface {
	ProposalContents(simState SimulationState) []p5.WeightedProposalContent
}
type HasProposalMsgs interface {
	ProposalMsgs(simState SimulationState) []p5.WeightedProposalMsg
}
type HasServices interface{ RegisterServices(Configurator) }
type Manager struct {
	Modules                  map[string]any
	OrderInitGenesis         []string
	OrderExportGenesis       []string
	OrderPreBlockers         []string
	OrderBeginBlockers       []string
	OrderEndBlockers         []string
	OrderPrepareCheckStaters []string
	OrderPrecommiters        []string
	OrderMigrations          []string
}

func (*Manager) SetOrderInitGenesis(moduleNames ...string)
func (*Manager) SetOrderExportGenesis(moduleNames ...string)
func (*Manager) SetOrderPreBlockers(moduleNames ...string)
func (*Manager) SetOrderBeginBlockers(moduleNames ...string)
func (*Manager) SetOrderEndBlockers(moduleNames ...string)
func (*Manager) SetOrderPrepareCheckStaters(moduleNames ...string)
func (*Manager) SetOrderPrecommiters(moduleNames ...string)
func (*Manager) SetOrderMigrations(moduleNames ...string)
func (*Manager) RegisterInvariants(_ p9.InvariantRegistry)
func (*Manager) RegisterServices(cfg Configurator) error
func (*Manager) InitGenesis(ctx p9.Context, cdc p4.JSONCodec, genesisData map[string]p6.RawMessage) (*p11.ResponseInitChain, error)
func (*Manager) ExportGenesis(ctx p9.Context, cdc p4.JSONCodec) (map[string]p6.RawMessage, error)
func (*Manager) ExportGenesisForModules(ctx p9.Context, cdc p4.JSONCodec, modulesToExport []string) (map[string]p6.RawMessage, error)
func (*Manager) checkModulesExists(moduleName []string) error
func (*Manager) assertNoForgottenModules(setOrderFnName string, moduleNames []string, pass func(moduleName string) bool)
func (Manager) RunMigrations(ctx p10.Context, cfg Configurator, fromVM VersionMap) (VersionMap, error)
func (*Manager) PreBlock(ctx p9.Context) (*p9.ResponsePreBlock, error)
func (*Manager) BeginBlock(ctx p9.Context) (p9.BeginBlock, error)
func (*Manager) EndBlock(ctx p9.Context) (p9.EndBlock, error)
func (*Manager) Precommit(ctx p9.Context) error
func (*Manager) PrepareCheckState(ctx p9.Context) error
func (*Manager) GetVersionMap() VersionMap
func (*Manager) ModuleNames() []string

type MigrationHandler func(p9.Context) error

func NewBasicManager(modules ...AppModuleBasic) BasicManager
func NewBasicManagerFromManager(manager *Manager, customModuleBasics map[string]AppModuleBasic) BasicManager
func NewConfigurator(cdc p4.Codec, msgServer p8.Server, queryServer p8.Server) Configurator
func NewGenesisOnlyAppModule(amg AppModuleGenesis) GenesisOnlyAppModule
func NewManager(modules ...AppModule) *Manager
func NewManagerFromMap(moduleMap map[string]p0.AppModule) *Manager
func NewSimulationManager(modules ...AppModuleSimulation) *SimulationManager
func NewSimulationManagerFromAppModules(modules map[string]any, overrideModules map[string]AppModuleSimulation) *SimulationManager

type SimulationManager struct {
	Modules       []AppModuleSimulation
	StoreDecoders p5.StoreDecoderRegistry
}

func (*SimulationManager) GetProposalContents(simState SimulationState) []p5.WeightedProposalContent
func (*SimulationManager) GetProposalMsgs(simState SimulationState) []p5.WeightedProposalMsg
func (*SimulationManager) RegisterStoreDecoders()
func (*SimulationManager) GenerateGenesisStates(simState *SimulationState)
func (*SimulationManager) WeightedOperations(simState SimulationState) []p5.WeightedOperation

type SimulationState struct {
	AppParams              p5.AppParams
	Cdc                    p4.JSONCodec
	TxConfig               p1.TxConfig
	Rand                   *p12.Rand
	GenState               map[string]p6.RawMessage
	Accounts               []p5.Account
	InitialStake           p13.Int
	NumBonded              int64
	BondDenom              string
	GenTimestamp           p14.Time
	UnbondTime             p14.Duration
	LegacyParamChange      []p5.LegacyParamChange
	LegacyProposalContents []p5.WeightedProposalContent
	ProposalMsgs           []p5.WeightedProposalMsg
}
type VersionMap map[string]uint64
