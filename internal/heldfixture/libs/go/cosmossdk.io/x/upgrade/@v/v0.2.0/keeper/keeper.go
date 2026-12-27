// Declarations of cosmossdk.io/x/upgrade/keeper at v0.2.0 (declarations only, no body).

package keeper

import (
	p5 "context"
	p0 "cosmossdk.io/core/store"
	p6 "cosmossdk.io/log"
	p3 "cosmossdk.io/x/upgrade/exported"
	p2 "cosmossdk.io/x/upgrade/types"
	p1 "github.com/cosmos/cosmos-sdk/codec"
	p7 "github.com/cosmos/cosmos-sdk/types"
	p4 "github.com/cosmos/cosmos-sdk/types/module"
)

type Keeper struct {
	homePath           string
	skipUpgradeHeights map[int64]bool
	storeService       p0.KVStoreService
	cdc                p1.BinaryCodec
	upgradeHandlers    map[string]p2.UpgradeHandler
	versionSetter      p3.ProtocolVersionSetter
	downgradeVerified  bool
	authority          string
	initVersionMap     p4.VersionMap
}

func (Keeper) CurrentPlan(c p5.Context, req *p2.QueryCurrentPlanRequest) (*p2.QueryCurrentPlanResponse, error)
func (Keeper) AppliedPlan(c p5.Context, req *p2.QueryAppliedPlanRequest) (*p2.QueryAppliedPlanResponse, error)
func (Keeper) UpgradedConsensusState(c p5.Context, req *p2.QueryUpgradedConsensusStateRequest) (*p2.QueryUpgradedConsensusStateResponse, error)
func (Keeper) ModuleVersions(c p5.Context, req *p2.QueryModuleVersionsRequest) (*p2.QueryModuleVersionsResponse, error)
func (Keeper) Authority(c p5.Context, req *p2.QueryAuthorityRequest) (*p2.QueryAuthorityResponse, error)
func (*Keeper) SetVersionSetter(vs p3.ProtocolVersionSetter)
func (*Keeper) GetVersionSetter() p3.ProtocolVersionSetter
func (*Keeper) SetInitVersionMap(vm p4.VersionMap)
func (*Keeper) GetInitVersionMap() p4.VersionMap
func (Keeper) SetUpgradeHandler(name string, upgradeHandler p2.UpgradeHandler)
func (Keeper) setProtocolVersion(ctx p5.Context, v uint64) error
func (Keeper) getProtocolVersion(ctx p5.Context) (uint64, error)
func (Keeper) SetModuleVersionMap(ctx p5.Context, vm p4.VersionMap) error
func (Keeper) GetModuleVersionMap(ctx p5.Context) (p4.VersionMap, error)
func (Keeper) GetModuleVersions(ctx p5.Context) ([]*p2.ModuleVersion, error)
func (Keeper) getModuleVersion(ctx p5.Context, name string) (uint64, error)
func (Keeper) ScheduleUpgrade(ctx p5.Context, plan p2.Plan) error
func (Keeper) SetUpgradedClient(ctx p5.Context, planHeight int64, bz []byte) error
func (Keeper) GetUpgradedClient(ctx p5.Context, height int64) ([]byte, error)
func (Keeper) SetUpgradedConsensusState(ctx p5.Context, planHeight int64, bz []byte) error
func (Keeper) GetUpgradedConsensusState(ctx p5.Context, lastHeight int64) ([]byte, error)
func (Keeper) GetLastCompletedUpgrade(ctx p5.Context) (string, int64, error)
func (Keeper) GetDoneHeight(ctx p5.Context, name string) (int64, error)
func (Keeper) ClearIBCState(ctx p5.Context, lastHeight int64) error
func (Keeper) ClearUpgradePlan(ctx p5.Context) error
func (Keeper) Logger(ctx p5.Context) p6.Logger
func (Keeper) GetUpgradePlan(ctx p5.Context) (plan p2.Plan, err error)
func (Keeper) setDone(ctx p5.Context, name string) error
func (Keeper) HasHandler(name string) bool
func (Keeper) ApplyUpgrade(ctx p5.Context, plan p2.Plan) error
func (Keeper) IsSkipHeight(height int64) bool
func (Keeper) DumpUpgradeInfoToDisk(height int64, p p2.Plan) error
func (Keeper) GetUpgradeInfoPath() (string, error)
func (Keeper) ReadUpgradeInfoFromDisk() (p2.Plan, error)
func (*Keeper) SetDowngradeVerified(v bool)
func (Keeper) DowngradeVerified() bool

type Migrator struct{ keeper *Keeper }

func (Migrator) Migrate1to2(ctx p7.Context) error
func NewKeeper(skipUpgradeHeights map[int64]bool, storeService p0.KVStoreService, cdc p1.BinaryCodec, homePath string, vs p3.ProtocolVersionSetter, authority string) *Keeper
func NewMigrator(keeper *Keeper) Migrator
func NewMsgServerImpl(k *Keeper) p2.MsgServer

const UpgradeInfoFileName string = "upgrade-info.json"
