// Declarations of github.com/cometbft/cometbft/config at v0.38.23 (declarations only, no body).

package config

import (
	p1 "context"
	p2 "github.com/cometbft/cometbft/libs/log"
	p3 "github.com/cometbft/cometbft/libs/service"
	p0 "time"
)

type BaseConfig struct {
	Version                 string "mapstructure:\"version\""
	RootDir                 string "mapstructure:\"home\""
	ProxyApp                string "mapstructure:\"proxy_app\""
	Moniker                 string "mapstructure:\"moniker\""
	DBBackend               string "mapstructure:\"db_backend\""
	DBPath                  string "mapstructure:\"db_dir\""
	LogLevel                string "mapstructure:\"log_level\""
	LogFormat               string "mapstructure:\"log_format\""
	Genesis                 string "mapstructure:\"genesis_file\""
	PrivValidatorKey        string "mapstructure:\"priv_validator_key_file\""
	PrivValidatorState      string "mapstructure:\"priv_validator_state_file\""
	PrivValidatorListenAddr string "mapstructure:\"priv_validator_laddr\""
	NodeKey                 string "mapstructure:\"node_key_file\""
	ABCI                    string "mapstructure:\"abci\""
	FilterPeers             bool   "mapstructure:\"filter_peers\""
}

func (BaseConfig) GenesisFile() string
func (BaseConfig) PrivValidatorKeyFile() string
func (BaseConfig) PrivValidatorStateFile() string
func (BaseConfig) NodeKeyFile() string
func (BaseConfig) DBDir() string
func (BaseConfig) ValidateBasic() error

type BlockSyncConfig struct {
	Version string "mapstructure:\"version\""
}

func (*BlockSyncConfig) ValidateBasic() error

type Config struct {
	BaseConfig      "mapstructure:\",squash\""
	RPC             *RPCConfig             "mapstructure:\"rpc\""
	P2P             *P2PConfig             "mapstructure:\"p2p\""
	Mempool         *MempoolConfig         "mapstructure:\"mempool\""
	StateSync       *StateSyncConfig       "mapstructure:\"statesync\""
	BlockSync       *BlockSyncConfig       "mapstructure:\"blocksync\""
	Consensus       *ConsensusConfig       "mapstructure:\"consensus\""
	Storage         *StorageConfig         "mapstructure:\"storage\""
	TxIndex         *TxIndexConfig         "mapstructure:\"tx_index\""
	Instrumentation *InstrumentationConfig "mapstructure:\"instrumentation\""
}

func (*Config) SetRoot(root string) *Config
func (*Config) ValidateBasic() error
func (*Config) CheckDeprecated() []string

type ConsensusConfig struct {
	RootDir                     string "mapstructure:\"home\""
	WalPath                     string "mapstructure:\"wal_file\""
	walFile                     string
	TimeoutPropose              p0.Duration "mapstructure:\"timeout_propose\""
	TimeoutProposeDelta         p0.Duration "mapstructure:\"timeout_propose_delta\""
	TimeoutPrevote              p0.Duration "mapstructure:\"timeout_prevote\""
	TimeoutPrevoteDelta         p0.Duration "mapstructure:\"timeout_prevote_delta\""
	TimeoutPrecommit            p0.Duration "mapstructure:\"timeout_precommit\""
	TimeoutPrecommitDelta       p0.Duration "mapstructure:\"timeout_precommit_delta\""
	TimeoutCommit               p0.Duration "mapstructure:\"timeout_commit\""
	SkipTimeoutCommit           bool        "mapstructure:\"skip_timeout_commit\""
	CreateEmptyBlocks           bool        "mapstructure:\"create_empty_blocks\""
	CreateEmptyBlocksInterval   p0.Duration "mapstructure:\"create_empty_blocks_interval\""
	PeerGossipSleepDuration     p0.Duration "mapstructure:\"peer_gossip_sleep_duration\""
	PeerQueryMaj23SleepDuration p0.Duration "mapstructure:\"peer_query_maj23_sleep_duration\""
	DoubleSignCheckHeight       int64       "mapstructure:\"double_sign_check_height\""
	BlockTimeTolerance          p0.Duration "mapstructure:\"block_time_tolerance\""
}

func (*ConsensusConfig) WaitForTxs() bool
func (*ConsensusConfig) Propose(round int32) p0.Duration
func (*ConsensusConfig) Prevote(round int32) p0.Duration
func (*ConsensusConfig) Precommit(round int32) p0.Duration
func (*ConsensusConfig) Commit(t p0.Time) p0.Time
func (*ConsensusConfig) WalFile() string
func (*ConsensusConfig) SetWalFile(walFile string)
func (*ConsensusConfig) ValidateBasic() error

type DBContext struct {
	ID     string
	Config *Config
}

const DefaultAddrBookName = "addrbook.json"

func DefaultBaseConfig() BaseConfig
func DefaultBlockSyncConfig() *BlockSyncConfig
func DefaultConfig() *Config

const DefaultConfigDir = "config"
const DefaultConfigFileName = "config.toml"

func DefaultConsensusConfig() *ConsensusConfig

const DefaultDataDir = "data"
const DefaultDirPerm = 448

func DefaultFuzzConnConfig() *FuzzConnConfig

const DefaultGenesisJSONName = "genesis.json"

func DefaultInstrumentationConfig() *InstrumentationConfig

const DefaultLogLevel = "info"

func DefaultMempoolConfig() *MempoolConfig

const DefaultNodeKeyName = "node_key.json"

func DefaultP2PConfig() *P2PConfig

const DefaultPrivValKeyName = "priv_validator_key.json"
const DefaultPrivValStateName = "priv_validator_state.json"

func DefaultRPCConfig() *RPCConfig
func DefaultStateSyncConfig() *StateSyncConfig
func DefaultStorageConfig() *StorageConfig

const DefaultTendermintDir = ".cometbft"

func DefaultTxIndexConfig() *TxIndexConfig
func EnsureRoot(rootDir string)

type FuzzConnConfig struct {
	Mode         int
	MaxDelay     p0.Duration
	ProbDropRW   float64
	ProbDropConn float64
	ProbSleep    float64
}

const FuzzModeDelay = 1
const FuzzModeDrop = 0

type InstrumentationConfig struct {
	Prometheus           bool   "mapstructure:\"prometheus\""
	PrometheusListenAddr string "mapstructure:\"prometheus_listen_addr\""
	MaxOpenConnections   int    "mapstructure:\"max_open_connections\""
	Namespace            string "mapstructure:\"namespace\""
}

func (*InstrumentationConfig) ValidateBasic() error
func (*InstrumentationConfig) IsPrometheusEnabled() bool

const LogFormatJSON = "json"
const LogFormatPlain = "plain"

type MempoolConfig struct {
	Type                                                 string      "mapstructure:\"type\""
	RootDir                                              string      "mapstructure:\"home\""
	Recheck                                              bool        "mapstructure:\"recheck\""
	RecheckTimeout                                       p0.Duration "mapstructure:\"recheck_timeout\""
	Broadcast                                            bool        "mapstructure:\"broadcast\""
	WalPath                                              string      "mapstructure:\"wal_dir\""
	Size                                                 int         "mapstructure:\"size\""
	MaxTxsBytes                                          int64       "mapstructure:\"max_txs_bytes\""
	CacheSize                                            int         "mapstructure:\"cache_size\""
	KeepInvalidTxsInCache                                bool        "mapstructure:\"keep-invalid-txs-in-cache\""
	MaxTxBytes                                           int         "mapstructure:\"max_tx_bytes\""
	MaxBatchBytes                                        int         "mapstructure:\"max_batch_bytes\""
	ExperimentalMaxGossipConnectionsToPersistentPeers    int         "mapstructure:\"experimental_max_gossip_connections_to_persistent_peers\""
	ExperimentalMaxGossipConnectionsToNonPersistentPeers int         "mapstructure:\"experimental_max_gossip_connections_to_non_persistent_peers\""
}

func (*MempoolConfig) WalDir() string
func (*MempoolConfig) WalEnabled() bool
func (*MempoolConfig) ValidateBasic() error

const MempoolTypeFlood = "flood"
const MempoolTypeNop = "nop"

type P2PConfig struct {
	RootDir                      string          "mapstructure:\"home\""
	ListenAddress                string          "mapstructure:\"laddr\""
	ExternalAddress              string          "mapstructure:\"external_address\""
	Seeds                        string          "mapstructure:\"seeds\""
	PersistentPeers              string          "mapstructure:\"persistent_peers\""
	AddrBook                     string          "mapstructure:\"addr_book_file\""
	AddrBookStrict               bool            "mapstructure:\"addr_book_strict\""
	MaxNumInboundPeers           int             "mapstructure:\"max_num_inbound_peers\""
	MaxNumOutboundPeers          int             "mapstructure:\"max_num_outbound_peers\""
	UnconditionalPeerIDs         string          "mapstructure:\"unconditional_peer_ids\""
	PersistentPeersMaxDialPeriod p0.Duration     "mapstructure:\"persistent_peers_max_dial_period\""
	FlushThrottleTimeout         p0.Duration     "mapstructure:\"flush_throttle_timeout\""
	MaxPacketMsgPayloadSize      int             "mapstructure:\"max_packet_msg_payload_size\""
	SendRate                     int64           "mapstructure:\"send_rate\""
	RecvRate                     int64           "mapstructure:\"recv_rate\""
	PexReactor                   bool            "mapstructure:\"pex\""
	SeedMode                     bool            "mapstructure:\"seed_mode\""
	PrivatePeerIDs               string          "mapstructure:\"private_peer_ids\""
	AllowDuplicateIP             bool            "mapstructure:\"allow_duplicate_ip\""
	HandshakeTimeout             p0.Duration     "mapstructure:\"handshake_timeout\""
	DialTimeout                  p0.Duration     "mapstructure:\"dial_timeout\""
	TestDialFail                 bool            "mapstructure:\"test_dial_fail\""
	TestFuzz                     bool            "mapstructure:\"test_fuzz\""
	TestFuzzConfig               *FuzzConnConfig "mapstructure:\"test_fuzz_config\""
}

func (*P2PConfig) AddrBookFile() string
func (*P2PConfig) ValidateBasic() error

type RPCConfig struct {
	RootDir                   string      "mapstructure:\"home\""
	ListenAddress             string      "mapstructure:\"laddr\""
	CORSAllowedOrigins        []string    "mapstructure:\"cors_allowed_origins\""
	CORSAllowedMethods        []string    "mapstructure:\"cors_allowed_methods\""
	CORSAllowedHeaders        []string    "mapstructure:\"cors_allowed_headers\""
	GRPCListenAddress         string      "mapstructure:\"grpc_laddr\""
	GRPCMaxOpenConnections    int         "mapstructure:\"grpc_max_open_connections\""
	Unsafe                    bool        "mapstructure:\"unsafe\""
	MaxOpenConnections        int         "mapstructure:\"max_open_connections\""
	MaxSubscriptionClients    int         "mapstructure:\"max_subscription_clients\""
	MaxSubscriptionsPerClient int         "mapstructure:\"max_subscriptions_per_client\""
	SubscriptionBufferSize    int         "mapstructure:\"experimental_subscription_buffer_size\""
	WebSocketWriteBufferSize  int         "mapstructure:\"experimental_websocket_write_buffer_size\""
	CloseOnSlowClient         bool        "mapstructure:\"experimental_close_on_slow_client\""
	TimeoutBroadcastTxCommit  p0.Duration "mapstructure:\"timeout_broadcast_tx_commit\""
	MaxRequestBatchSize       int         "mapstructure:\"max_request_batch_size\""
	MaxBodyBytes              int64       "mapstructure:\"max_body_bytes\""
	MaxHeaderBytes            int         "mapstructure:\"max_header_bytes\""
	TLSCertFile               string      "mapstructure:\"tls_cert_file\""
	TLSKeyFile                string      "mapstructure:\"tls_key_file\""
	PprofListenAddress        string      "mapstructure:\"pprof_laddr\""
}

func (*RPCConfig) ValidateBasic() error
func (*RPCConfig) IsCorsEnabled() bool
func (*RPCConfig) IsPprofEnabled() bool
func (RPCConfig) KeyFile() string
func (RPCConfig) CertFile() string
func (RPCConfig) IsTLSEnabled() bool

type ServiceProvider func(p1.Context, *Config, p2.Logger) (p3.Service, error)
type StateSyncConfig struct {
	Enable              bool        "mapstructure:\"enable\""
	TempDir             string      "mapstructure:\"temp_dir\""
	RPCServers          []string    "mapstructure:\"rpc_servers\""
	TrustPeriod         p0.Duration "mapstructure:\"trust_period\""
	TrustHeight         int64       "mapstructure:\"trust_height\""
	TrustHash           string      "mapstructure:\"trust_hash\""
	DiscoveryTime       p0.Duration "mapstructure:\"discovery_time\""
	ChunkRequestTimeout p0.Duration "mapstructure:\"chunk_request_timeout\""
	ChunkFetchers       int32       "mapstructure:\"chunk_fetchers\""
	MaxSnapshotChunks   uint32      "mapstructure:\"max_snapshot_chunks\""
}

func (*StateSyncConfig) TrustHashBytes() []byte
func (*StateSyncConfig) ValidateBasic() error

type StorageConfig struct {
	DiscardABCIResponses bool "mapstructure:\"discard_abci_responses\""
}

func TestBaseConfig() BaseConfig
func TestBlockSyncConfig() *BlockSyncConfig
func TestConfig() *Config
func TestConsensusConfig() *ConsensusConfig
func TestInstrumentationConfig() *InstrumentationConfig
func TestMempoolConfig() *MempoolConfig
func TestP2PConfig() *P2PConfig
func TestRPCConfig() *RPCConfig
func TestStateSyncConfig() *StateSyncConfig
func TestStorageConfig() *StorageConfig
func TestTxIndexConfig() *TxIndexConfig

type TxIndexConfig struct {
	Indexer  string "mapstructure:\"indexer\""
	PsqlConn string "mapstructure:\"psql-conn\""
}

func WriteConfigFile(configFilePath string, config *Config)
