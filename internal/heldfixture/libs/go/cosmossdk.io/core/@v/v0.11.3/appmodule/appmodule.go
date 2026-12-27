// Declarations of cosmossdk.io/core/appmodule at v0.11.3 (declarations only, no body).

package appmodule

import (
	p2 "context"
	p0 "cosmossdk.io/depinject"
	p4 "cosmossdk.io/depinject/appconfig"
	p3 "google.golang.org/grpc"
	p5 "google.golang.org/protobuf/runtime/protoiface"
	p1 "io"
)

type AppModule interface {
	IsAppModule()
	p0.OnePerModuleType
}
type EventListenerRegistrar struct{ listeners []any }

func (*EventListenerRegistrar) GetListeners() []any

type GenesisSource = func(field string) (p1.ReadCloser, error)
type GenesisTarget = func(field string) (p1.WriteCloser, error)
type HasBeginBlocker interface {
	BeginBlock(p2.Context) error
	AppModule
}
type HasEndBlocker interface {
	EndBlock(p2.Context) error
	AppModule
}
type HasEventListeners interface {
	RegisterEventListeners(registrar *EventListenerRegistrar)
	AppModule
}
type HasGenesis interface {
	DefaultGenesis(GenesisTarget) error
	ExportGenesis(p2.Context, GenesisTarget) error
	InitGenesis(p2.Context, GenesisSource) error
	ValidateGenesis(GenesisSource) error
	AppModule
}
type HasPreBlocker interface {
	PreBlock(p2.Context) (ResponsePreBlock, error)
	AppModule
}
type HasPrecommit interface {
	Precommit(p2.Context) error
	AppModule
}
type HasPrepareCheckState interface {
	PrepareCheckState(p2.Context) error
	AppModule
}
type HasServices interface {
	RegisterServices(p3.ServiceRegistrar) error
	AppModule
}

var Invoke func(invokers ...interface{}) p4.Option

type Option = p4.Option

var Provide func(providers ...interface{}) p4.Option
var Register func(config any, options ...p4.Option)

func RegisterEventListener[E p5.MessageV1](registrar *EventListenerRegistrar, listener func(p2.Context, E) error)

type ResponsePreBlock interface{ IsConsensusParamsChanged() bool }
type UpgradeModule interface{ IsUpgradeModule() }
