package docker

import c "github.com/corbulo-ai/scrinia/internal/catalog"

// chains are the tools that open a chain of contracts, or talk to one, and run nothing else of the repository.
var chains = []c.CommandRule{
	{Words: []string{"anvil"}, Chain: &c.ChainForm{Serves: true, Host: "127.0.0.1", Port: "8545", Number: "31337",
		Hosts: []string{"--host"}, HostEnv: "ANVIL_IP_ADDR", Ports: []string{"--port", "-p"}, Numbers: []string{"--chain-id", "--chain"},
		Forks: []string{"--fork-url", "-f", "--rpc-url"}, Blocks: []string{"--fork-block-number"}, Copied: true, Genesis: []string{"--init"},
		Published: true, Phrases: []string{"--mnemonic", "-m"}, Random: []string{"--mnemonic-random", "--mnemonic-seed-unsafe"},
		Files: foundryFiles, Named: foundryEndpoints,
		Values: []string{"--accounts", "-a", "--balance", "--timestamp", "--number", "--derivation-path", "--hardfork", "--block-time", "--blockTime", "-b",
			"--slots-in-an-epoch", "--config-out", "--order", "--state", "--state-interval", "-s", "--dump-state", "--load-state", "--max-persisted-states",
			"--transaction-block-keeper", "--cache-path", "--fork-header", "--timeout", "--retries", "--fork-transaction-hash", "--fork-retry-backoff",
			"--fork-chain-id", "--compute-units-per-second", "--cups", "--gas-limit", "--block-gas-limit", "--code-size-limit", "--gas-price",
			"--block-base-fee-per-gas", "--base-fee", "--memory-limit", "--allow-origin"},
		Alone: []string{"--no-mining", "--no-mine", "--mixed-mining", "--preserve-historical-states", "--no-rate-limit", "--no-rpc-rate-limit",
			"--no-storage-caching", "--disable-block-gas-limit", "--disable-gas-limit", "--disable-code-size-limit", "--disable-min-priority-fee",
			"--no-priority-fee", "--steps-tracing", "--tracing", "--disable-console-log", "--no-console-log", "--print-traces", "--enable-trace-printing",
			"--auto-impersonate", "--auto-unlock", "--optimism", "--disable-default-create2-deployer", "--no-create2", "--odyssey", "--alphanet",
			"--no-cors", "--no-request-size-limit", "--silent", "--quiet", "-q", "--json", "-v", "-vv", "-vvv", "-vvvv", "-vvvvv"}},
		Source: "github.com/foundry-rs/foundry v1.1.0 crates/anvil/src/cmd.rs (NodeArgs, AnvilEvmArgs), config.rs (CHAIN_ID, NODE_PORT, DEFAULT_MNEMONIC; the number of a chain copied)"},
	{Words: []string{"hardhat"}, Task: "node", Chain: &c.ChainForm{Serves: true, Host: "127.0.0.1", Port: "8545", Number: "31337",
		Hosts: []string{"--hostname"}, Ports: []string{"--port"}, Forks: []string{"--fork"}, Blocks: []string{"--fork-block-number"}, Published: true,
		Config: hardhatTests, Named: "networks.", Itself: "hardhat",
		Values: hardhatValues, Alone: append([]string{"--no-deploy", "--no-reset", "--watch"}, hardhatAlone...)},
		Source: "github.com/NomicFoundation/hardhat 2.26.3 builtin-tasks/node.ts, core/config/default-config.ts"},
	{Words: []string{"ganache"}, Chain: &c.ChainForm{Serves: true, Host: "127.0.0.1", Port: "8545", Number: "1337",
		Hosts: []string{"--host", "-h", "--server.host"}, Ports: []string{"--port", "-p", "--server.port"}, Numbers: []string{"--chain.chainId"},
		Forks: []string{"--fork", "-f", "--fork.url", "--fork.network"}, Blocks: []string{"--fork.blockNumber"}, Copied: true,
		PublishedBy: []string{"-d", "--deterministic", "--wallet.deterministic"}, Phrases: []string{"-m", "--mnemonic", "--wallet.mnemonic"},
		Values: []string{"-a", "--accounts", "--wallet.totalAccounts", "-e", "--defaultBalanceEther", "--wallet.defaultBalance", "-i", "--networkId",
			"--chain.networkId", "-k", "--hardfork", "--chain.hardfork", "-t", "--time", "--chain.time", "-b", "--blockTime", "--miner.blockTime",
			"-l", "--gasLimit", "--miner.blockGasLimit", "-g", "--gasPrice", "--miner.defaultGasPrice", "--database.dbPath", "--db"},
		Alone: []string{"-v", "--verbose", "--logging.verbose", "-q", "--quiet", "--logging.quiet", "--chain.allowUnlimitedContractSize", "--chain.vmErrorsOnRPCResponse"}},
		Source: "github.com/trufflesuite/ganache v7.9.2 packages/flavor/src/options/cli/cli-options.ts, packages/ethereum/options/src (chain-options.ts, wallet-options.ts, fork-options.ts)"},
	{Words: []string{"geth"}, Chain: &c.ChainForm{Serves: true, Only: "--dev", HTTP: "--http", Host: "127.0.0.1", Port: "8545", Number: "1337",
		Hosts: []string{"--http.addr"}, Ports: []string{"--http.port"},
		Values: []string{"--http.api", "--http.corsdomain", "--http.vhosts", "--ws.addr", "--ws.port", "--ws.api", "--ws.origins", "--datadir", "--dev.period",
			"--dev.gaslimit", "--networkid", "--verbosity", "--rpc.gascap", "--rpc.evmtimeout", "--gcmode", "--syncmode", "--maxpeers", "--port", "--authrpc.port"},
		Alone: []string{"--ws", "--nodiscover", "--ipcdisable", "--allow-insecure-unlock", "--rpc.allow-unprotected-txs", "--graphql"}},
		Source: "github.com/ethereum/go-ethereum v1.14.12 cmd/utils/flags.go (setHTTP, SetEthConfig), node/defaults.go, core/genesis.go (DeveloperGenesisBlock), params/config.go (AllDevChainProtocolChanges)"},
	{Words: []string{"cast", "send"}, Network: &c.NetworkForm{Flags: castNetwork, Settings: castSettings, Sends: true}, Chain: &c.ChainForm{Else: "http://localhost:8545",
		Files: foundryFiles, Chosen: "eth_rpc_url", Named: foundryEndpoints, Keys: []string{"--private-key", "--mnemonic"}, Kept: append([]string{"--keystore"}, walletKept...), Stores: []string{"--keystore"},
		Asks: walletAsks, Unlock: []string{"--unlocked"},
		Values: append([]string{"--gas-limit", "--gas-price", "--priority-gas-price", "--value", "--nonce", "--from", "-f", "--confirmations", "--timeout", "--poll-interval", "--rpc-timeout", "--chain", "-c"}, walletOther...),
		Alone:  []string{"--legacy", "--json", "--async", "--cast-async", "--quiet", "-q", "--blob"}},
		Source: "github.com/foundry-rs/foundry v1.1.0 crates/cast/src/cmd/send.rs, crates/cli/src/opts/rpc.rs, crates/wallets/src/wallet.rs, crates/config/src/lib.rs (get_rpc_url_or_localhost_http)"},
	{Words: []string{"cast", "call"}, Network: &c.NetworkForm{Flags: castNetwork, Settings: castSettings}, Chain: &c.ChainForm{Reads: true, Else: "http://localhost:8545",
		Files: foundryFiles, Chosen: "eth_rpc_url", Named: foundryEndpoints,
		Values: append([]string{"--block", "-b", "--from", "-f", "--value", "--gas-limit", "--gas-price", "--data", "--chain", "-c", "--rpc-timeout"}, walletOther...), Alone: []string{"--trace", "--json", "--quiet", "-q"}},
		Source: "github.com/foundry-rs/foundry v1.1.0 crates/cast/src/cmd/call.rs, crates/cli/src/opts/rpc.rs"},
}

const foundryEndpoints = "rpc_endpoints."

var (
	foundryFiles = []string{"foundry.toml"}
	castNetwork  = []string{"--rpc-url", "-r"}
	castSettings = append([]string{"ETH_RPC_URL"}, forgeSettings...)
	walletKept   = []string{"--account"}
	walletAsks   = []string{"-i", "--interactive", "-l", "--ledger", "-t", "--trezor", "--aws", "--gcp"}
	walletOther  = []string{"--password", "--password-file", "--mnemonic-passphrase", "--mnemonic-derivation-path", "--mnemonic-index", "--etherscan-api-key"}

	hardhatChain = &c.ChainForm{Within: true, Number: "31337", Config: hardhatTests, Chosen: "defaultNetwork", Named: "networks.", Itself: "hardhat"}
	forgeChain   = &c.ChainForm{Within: true, Number: "31337", Files: foundryFiles, Chosen: "eth_rpc_url", Named: foundryEndpoints,
		Keys: []string{"--private-key", "--private-keys", "--mnemonics"}, Kept: []string{"--account", "--accounts", "--keystore", "--keystores"}, Stores: []string{"--keystore", "--keystores"},
		Asks: walletAlone, Unlock: []string{"--unlocked"}}
)
