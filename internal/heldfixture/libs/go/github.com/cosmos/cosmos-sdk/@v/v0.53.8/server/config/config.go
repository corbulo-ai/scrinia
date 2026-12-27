// Declarations of github.com/cosmos/cosmos-sdk/server/config at v0.53.8 (declarations only, no body).

package config

import (
	p0 "github.com/cosmos/cosmos-sdk/telemetry"
	p1 "github.com/cosmos/cosmos-sdk/types"
	p2 "github.com/spf13/viper"
	p3 "google.golang.org/grpc"
)

type ABCIListenerConfig struct {
	Keys          []string "mapstructure:\"keys\""
	Plugin        string   "mapstructure:\"plugin\""
	StopNodeOnErr bool     "mapstructure:\"stop-node-on-err\""
}
type APIConfig struct {
	Enable             bool   "mapstructure:\"enable\""
	Swagger            bool   "mapstructure:\"swagger\""
	EnableUnsafeCORS   bool   "mapstructure:\"enabled-unsafe-cors\""
	Address            string "mapstructure:\"address\""
	MaxOpenConnections uint   "mapstructure:\"max-open-connections\""
	RPCReadTimeout     uint   "mapstructure:\"rpc-read-timeout\""
	RPCWriteTimeout    uint   "mapstructure:\"rpc-write-timeout\""
	RPCMaxBodyBytes    uint   "mapstructure:\"rpc-max-body-bytes\""
}
type BaseConfig struct {
	MinGasPrices        string   "mapstructure:\"minimum-gas-prices\""
	QueryGasLimit       uint64   "mapstructure:\"query-gas-limit\""
	Pruning             string   "mapstructure:\"pruning\""
	PruningKeepRecent   string   "mapstructure:\"pruning-keep-recent\""
	PruningInterval     string   "mapstructure:\"pruning-interval\""
	HaltHeight          uint64   "mapstructure:\"halt-height\""
	HaltTime            uint64   "mapstructure:\"halt-time\""
	MinRetainBlocks     uint64   "mapstructure:\"min-retain-blocks\""
	InterBlockCache     bool     "mapstructure:\"inter-block-cache\""
	IndexEvents         []string "mapstructure:\"index-events\""
	IAVLCacheSize       uint64   "mapstructure:\"iavl-cache-size\""
	IAVLDisableFastNode bool     "mapstructure:\"iavl-disable-fastnode\""
	AppDBBackend        string   "mapstructure:\"app-db-backend\""
}
type BlockRange [2]int
type Config struct {
	BaseConfig "mapstructure:\",squash\""
	Telemetry  p0.Config       "mapstructure:\"telemetry\""
	API        APIConfig       "mapstructure:\"api\""
	GRPC       GRPCConfig      "mapstructure:\"grpc\""
	GRPCWeb    GRPCWebConfig   "mapstructure:\"grpc-web\""
	StateSync  StateSyncConfig "mapstructure:\"state-sync\""
	Streaming  StreamingConfig "mapstructure:\"streaming\""
	Mempool    MempoolConfig   "mapstructure:\"mempool\""
}

func (*Config) SetMinGasPrices(gasPrices p1.DecCoins)
func (*Config) GetMinGasPrices() p1.DecCoins
func (Config) ValidateBasic() error

const DefaultAPIAddress = "tcp://localhost:1317"

func DefaultConfig() *Config

const DefaultConfigTemplate = "# This is a TOML config file.\n# For more information, see https://github.com/toml-lang/toml\n\n###############################################################################\n###                           Base Configuration                            ###\n###############################################################################\n\n# The minimum gas prices a validator is willing to accept for processing a\n# transaction. A transaction's fees must meet the minimum of any denomination\n# specified in this config (e.g. 0.25token1,0.0001token2).\nminimum-gas-prices = \"{{ .BaseConfig.MinGasPrices }}\"\n\n# The maximum gas a query coming over rest/grpc may consume.\n# If this is set to zero, the query can consume an unbounded amount of gas.\nquery-gas-limit = \"{{ .BaseConfig.QueryGasLimit }}\"\n\n# default: the last 362880 states are kept, pruning at 10 block intervals\n# nothing: all historic states will be saved, nothing will be deleted (i.e. archiving node)\n# everything: 2 latest states will be kept; pruning at 10 block intervals.\n# custom: allow pruning options to be manually specified through 'pruning-keep-recent', and 'pruning-interval'\npruning = \"{{ .BaseConfig.Pruning }}\"\n\n# These are applied if and only if the pruning strategy is custom.\npruning-keep-recent = \"{{ .BaseConfig.PruningKeepRecent }}\"\npruning-interval = \"{{ .BaseConfig.PruningInterval }}\"\n\n# HaltHeight contains a non-zero block height at which a node will gracefully\n# halt and shutdown that can be used to assist upgrades and testing.\n#\n# Note: Commitment of state will be attempted on the corresponding block.\nhalt-height = {{ .BaseConfig.HaltHeight }}\n\n# HaltTime contains a non-zero minimum block time (in Unix seconds) at which\n# a node will gracefully halt and shutdown that can be used to assist upgrades\n# and testing.\n#\n# Note: Commitment of state will be attempted on the corresponding block.\nhalt-time = {{ .BaseConfig.HaltTime }}\n\n# MinRetainBlocks defines the minimum block height offset from the current\n# block being committed, such that all blocks past this offset are pruned\n# from CometBFT. It is used as part of the process of determining the\n# ResponseCommit.RetainHeight value during ABCI Commit. A value of 0 indicates\n# that no blocks should be pruned.\n#\n# This configuration value is only responsible for pruning CometBFT blocks.\n# It has no bearing on application state pruning which is determined by the\n# \"pruning-*\" configurations.\n#\n# Note: CometBFT block pruning is dependant on this parameter in conjunction\n# with the unbonding (safety threshold) period, state pruning and state sync\n# snapshot parameters to determine the correct minimum value of\n# ResponseCommit.RetainHeight.\nmin-retain-blocks = {{ .BaseConfig.MinRetainBlocks }}\n\n# InterBlockCache enables inter-block caching.\ninter-block-cache = {{ .BaseConfig.InterBlockCache }}\n\n# IndexEvents defines the set of events in the form {eventType}.{attributeKey},\n# which informs CometBFT what to index. If empty, all events will be indexed.\n#\n# Example:\n# [\"message.sender\", \"message.recipient\"]\nindex-events = [{{ range .BaseConfig.IndexEvents }}{{ printf \"%q, \" . }}{{end}}]\n\n# IavlCacheSize set the size of the iavl tree cache (in number of nodes).\niavl-cache-size = {{ .BaseConfig.IAVLCacheSize }}\n\n# IAVLDisableFastNode enables or disables the fast node feature of IAVL. \n# Default is false.\niavl-disable-fastnode = {{ .BaseConfig.IAVLDisableFastNode }}\n\n# AppDBBackend defines the database backend type to use for the application and snapshots DBs.\n# An empty string indicates that a fallback will be used.\n# The fallback is the db_backend value set in CometBFT's config.toml.\napp-db-backend = \"{{ .BaseConfig.AppDBBackend }}\"\n\n###############################################################################\n###                         Telemetry Configuration                         ###\n###############################################################################\n\n[telemetry]\n\n# Prefixed with keys to separate services.\nservice-name = \"{{ .Telemetry.ServiceName }}\"\n\n# Enabled enables the application telemetry functionality. When enabled,\n# an in-memory sink is also enabled by default. Operators may also enabled\n# other sinks such as Prometheus.\nenabled = {{ .Telemetry.Enabled }}\n\n# Enable prefixing gauge values with hostname.\nenable-hostname = {{ .Telemetry.EnableHostname }}\n\n# Enable adding hostname to labels.\nenable-hostname-label = {{ .Telemetry.EnableHostnameLabel }}\n\n# Enable adding service to labels.\nenable-service-label = {{ .Telemetry.EnableServiceLabel }}\n\n# PrometheusRetentionTime, when positive, enables a Prometheus metrics sink.\nprometheus-retention-time = {{ .Telemetry.PrometheusRetentionTime }}\n\n# GlobalLabels defines a global set of name/value label tuples applied to all\n# metrics emitted using the wrapper functions defined in telemetry package.\n#\n# Example:\n# [[\"chain_id\", \"cosmoshub-1\"]]\nglobal-labels = [{{ range $k, $v := .Telemetry.GlobalLabels }}\n  [\"{{index $v 0 }}\", \"{{ index $v 1}}\"],{{ end }}\n]\n\n# MetricsSink defines the type of metrics sink to use.\nmetrics-sink = \"{{ .Telemetry.MetricsSink }}\"\n\n# StatsdAddr defines the address of a statsd server to send metrics to.\n# Only utilized if MetricsSink is set to \"statsd\" or \"dogstatsd\".\nstatsd-addr = \"{{ .Telemetry.StatsdAddr }}\"\n\n# DatadogHostname defines the hostname to use when emitting metrics to\n# Datadog. Only utilized if MetricsSink is set to \"dogstatsd\".\ndatadog-hostname = \"{{ .Telemetry.DatadogHostname }}\"\n\n###############################################################################\n###                           API Configuration                             ###\n###############################################################################\n\n[api]\n\n# Enable defines if the API server should be enabled.\nenable = {{ .API.Enable }}\n\n# Swagger defines if swagger documentation should automatically be registered.\nswagger = {{ .API.Swagger }}\n\n# Address defines the API server to listen on.\naddress = \"{{ .API.Address }}\"\n\n# MaxOpenConnections defines the number of maximum open connections.\nmax-open-connections = {{ .API.MaxOpenConnections }}\n\n# RPCReadTimeout defines the CometBFT RPC read timeout (in seconds).\nrpc-read-timeout = {{ .API.RPCReadTimeout }}\n\n# RPCWriteTimeout defines the CometBFT RPC write timeout (in seconds).\nrpc-write-timeout = {{ .API.RPCWriteTimeout }}\n\n# RPCMaxBodyBytes defines the CometBFT maximum request body (in bytes).\nrpc-max-body-bytes = {{ .API.RPCMaxBodyBytes }}\n\n# EnableUnsafeCORS defines if CORS should be enabled (unsafe - use it at your own risk).\nenabled-unsafe-cors = {{ .API.EnableUnsafeCORS }}\n\n###############################################################################\n###                           gRPC Configuration                            ###\n###############################################################################\n\n[grpc]\n\n# Enable defines if the gRPC server should be enabled.\nenable = {{ .GRPC.Enable }}\n\n# Address defines the gRPC server address to bind to.\naddress = \"{{ .GRPC.Address }}\"\n\n# MaxRecvMsgSize defines the max message size in bytes the server can receive.\n# The default value is 10MB.\nmax-recv-msg-size = \"{{ .GRPC.MaxRecvMsgSize }}\"\n\n# MaxSendMsgSize defines the max message size in bytes the server can send.\n# The default value is math.MaxInt32.\nmax-send-msg-size = \"{{ .GRPC.MaxSendMsgSize }}\"\n\n# Historical gRPC addresses with block ranges for historical query routing.\n# This should be a JSON string mapping gRPC addresses to block ranges.\n# Format: '{\"address1\": [start_block, end_block], \"address2\": [start_block, end_block]}'\n# Example: '{\"0.0.0.0:26113\": [0, 1000], \"0.0.0.0:26114\": [1001, 2000]}'\n# Leave empty to disable historical gRPC routing.\nhistorical-grpc-address-block-range = \"{{ printf \"{\" }}{{ range $k, $v := .GRPC.HistoricalGRPCAddressBlockRange }}\\\"{{ $v }}\\\": [{{index $k 0 }}, {{ index $k 1}}]{{ end }}{{ printf \"}\" }}\"\n\n###############################################################################\n###                        gRPC Web Configuration                           ###\n###############################################################################\n\n[grpc-web]\n\n# GRPCWebEnable defines if the gRPC-web should be enabled.\n# NOTE: gRPC must also be enabled, otherwise, this configuration is a no-op.\n# NOTE: gRPC-Web uses the same address as the API server.\nenable = {{ .GRPCWeb.Enable }}\n\n###############################################################################\n###                        State Sync Configuration                         ###\n###############################################################################\n\n# State sync snapshots allow other nodes to rapidly join the network without replaying historical\n# blocks, instead downloading and applying a snapshot of the application state at a given height.\n[state-sync]\n\n# snapshot-interval specifies the block interval at which local state sync snapshots are\n# taken (0 to disable).\nsnapshot-interval = {{ .StateSync.SnapshotInterval }}\n\n# snapshot-keep-recent specifies the number of recent snapshots to keep and serve (0 to keep all).\nsnapshot-keep-recent = {{ .StateSync.SnapshotKeepRecent }}\n\n###############################################################################\n###                              State Streaming                            ###\n###############################################################################\n\n# Streaming allows nodes to stream state to external systems.\n[streaming]\n\n# streaming.abci specifies the configuration for the ABCI Listener streaming service.\n[streaming.abci]\n\n# List of kv store keys to stream out via gRPC.\n# The store key names MUST match the module's StoreKey name.\n#\n# Example:\n# [\"acc\", \"bank\", \"gov\", \"staking\", \"mint\"[,...]]\n# [\"*\"] to expose all keys.\nkeys = [{{ range .Streaming.ABCI.Keys }}{{ printf \"%q, \" . }}{{end}}]\n\n# The plugin name used for streaming via gRPC.\n# Streaming is only enabled if this is set.\n# Supported plugins: abci\nplugin = \"{{ .Streaming.ABCI.Plugin }}\"\n\n# stop-node-on-err specifies whether to stop the node on message delivery error.\nstop-node-on-err = {{ .Streaming.ABCI.StopNodeOnErr }}\n\n###############################################################################\n###                         Mempool                                         ###\n###############################################################################\n\n[mempool]\n# Setting max-txs to 0 will allow for a unbounded amount of transactions in the mempool.\n# Setting max_txs to negative 1 (-1) will disable transactions from being inserted into the mempool (no-op mempool).\n# Setting max_txs to a positive number (> 0) will limit the number of transactions in the mempool, by the specified amount.\n#\n# Note, this configuration only applies to SDK built-in app-side mempool\n# implementations.\nmax-txs = {{ .Mempool.MaxTxs }}\n"
const DefaultGRPCAddress = "localhost:9090"
const DefaultGRPCMaxRecvMsgSize = 10485760
const DefaultGRPCMaxSendMsgSize = 2147483647

type GRPCConfig struct {
	Enable                          bool                  "mapstructure:\"enable\""
	Address                         string                "mapstructure:\"address\""
	MaxRecvMsgSize                  int                   "mapstructure:\"max-recv-msg-size\""
	MaxSendMsgSize                  int                   "mapstructure:\"max-send-msg-size\""
	SkipCheckHeader                 bool                  "mapstructure:\"skip-check-header\""
	HistoricalGRPCAddressBlockRange map[BlockRange]string "mapstructure:\"-\""
}
type GRPCWebConfig struct {
	Enable bool "mapstructure:\"enable\""
}

func GetConfig(v *p2.Viper) (Config, error)

type HistoricalGRPCConnections map[BlockRange]*p3.ClientConn
type MempoolConfig struct {
	MaxTxs int "mapstructure:\"max-txs\""
}

func ParseConfig(v *p2.Viper) (*Config, error)
func SetConfigTemplate(customTemplate string)

type StateSyncConfig struct {
	SnapshotInterval   uint64 "mapstructure:\"snapshot-interval\""
	SnapshotKeepRecent uint32 "mapstructure:\"snapshot-keep-recent\""
}
type StreamingConfig struct {
	ABCI ABCIListenerConfig "mapstructure:\"abci\""
}

func WriteConfigFile(configFilePath string, config any)
