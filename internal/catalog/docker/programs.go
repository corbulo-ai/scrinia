package docker

import c "github.com/corbulo-ai/scrinia/internal/catalog"

// programs are the tools that run something else: interpreters, those that run the command their words
// are, package managers and compilers. A tool of two forms has a rule per first words, the longer first.
var programs = []c.CommandRule{
	{Words: []string{"node"}, Env: nodeEnv, Loads: node, Also: nodeAlso, Preloads: nodeFirst, Options: nodeOptions, Alone: nodeAlone, Values: nodeValues, Source: nodeSource},
	{Words: []string{"nodejs"}, Env: nodeEnv, Loads: node, Also: nodeAlso, Preloads: nodeFirst, Options: nodeOptions, Alone: nodeAlone, Values: nodeValues, Source: "Debian's name of node; " + nodeSource},
	{Words: []string{"nodemon"}, Settings: []string{"nodemon.json", "package.json"}, Env: nodeEnv, Options: nodeOptions, Loads: node, Preloads: nodeFirst[:1], Alone: []string{"-q", "--quiet", "-V", "--verbose", "-L", "--legacy-watch", "--inspect"},
		Values: []string{"-w", "--watch", "-i", "--ignore", "-e", "--ext", "-d", "--delay"}, Source: "github.com/remy/nodemon README: node runs the file named"},
	{Words: []string{"tsx", "watch"}, Env: nodeEnv, Options: nodeOptions, Loads: asNamed, Alone: []string{"--clear-screen", "--no-cache"}, Values: []string{"--tsconfig", "--ignore", "--include"}, Source: "tsx.is/watch-mode"},
	{Words: []string{"tsx"}, Env: nodeEnv, Options: nodeOptions, Loads: asNamed, Also: nodeAlso, Preloads: nodeFirst, Alone: append([]string{"--no-cache"}, nodeAlone...), Values: append([]string{"--tsconfig"}, nodeValues...), Source: "tsx.is: node's own flags, --tsconfig, --no-cache"},
	{Words: []string{"ts-node"}, Project: &c.ProjectForm{File: "tsconfig.json", Flags: []string{"-P", "--project"}}, Env: tsNodeEnv, Options: nodeOptions, Loads: asNamed, Preloads: nodeFirst[:1], Alone: []string{"-T", "--transpile-only", "--transpileOnly", "--files", "--esm", "--swc", "--pretty"},
		Values: []string{"-O", "--compiler-options"}, Source: "github.com/TypeStrong/ts-node README, Options; 10.9.1 dist/bin.js, dist/configuration.js (readConfig)"},
	{Words: []string{"python"}, Env: []string{"PYTHONPATH", "PYTHONHOME", "PYTHONSAFEPATH", "PYTHONPLATLIBDIR", "PYTHONUSERBASE", "PYTHONEXECUTABLE", "PYTHON_PRESITE"},
		Paths: pythonPath, Placed: []string{"sitecustomize.py", "usercustomize.py"}, Numbered: true, Loads: []c.LoadForm{{Names: []string{"*"}}, {Flag: "-m", Dotted: true, Marks: "__init__.py", Kept: pythonKept, Names: []string{"*/__main__.py", "*.py"}}},
		Alone: []string{"-u", "-O", "-OO", "-B", "-s", "-S", "-E", "-v", "-q", "-b", "-bb", "-d"}, Values: []string{"-W", "-X"}, Also: []string{"-X presite"},
		Source: "docs.python.org/3/using/cmdline.html (a script's path; -m: a module, or a package's __main__)"},
	{Words: []string{"ruby"}, Env: []string{"RUBYOPT", "RUBYLIB"}, Loads: asNamed, Also: []string{"-r"}, Alone: []string{"-w", "-W", "--yjit", "--jit"}, Values: []string{"-I"}, Source: "ruby(1)"},

	{Words: []string{"tini"}, Passes: true, Alone: []string{"-s", "-g", "-v", "-vv", "-vvv", "-w"}, Values: []string{"-p", "-e"}, Source: "github.com/krallin/tini README"},
	{Words: []string{"dumb-init"}, Passes: true, Alone: []string{"-c", "--single-child", "-v", "--verbose"}, Values: []string{"-r", "--rewrite"}, Source: "github.com/Yelp/dumb-init README"},
	{Words: []string{"env"}, Passes: true, Assigns: true, Dir: "-C", Values: []string{"-u", "--unset"}, Source: "GNU coreutils env"},
	{Words: []string{"gosu"}, Passes: true, Own: 1, Source: "github.com/tianon/gosu README: gosu user-spec command"},
	{Words: []string{"su-exec"}, Passes: true, Own: 1, Source: "github.com/ncopa/su-exec README: su-exec user-spec command"},
	{Words: []string{"sudo"}, Passes: true, Assigns: true, Alone: []string{"-E", "-n", "-H", "-S", "-k", "-b", "-EH", "-nE", "-nH"}, Values: []string{"-u", "-g", "-h", "-p", "-C"}, Source: "sudo(8), the command form"},
	{Words: []string{"nohup"}, Passes: true, Source: "GNU coreutils nohup"},
	{Words: []string{"timeout"}, Passes: true, Own: 1, Alone: []string{"-v", "--verbose", "--foreground", "--preserve-status"}, Values: []string{"-s", "--signal", "-k", "--kill-after"}, Source: "GNU coreutils timeout"},
	{Words: []string{"nice"}, Passes: true, Values: []string{"-n", "--adjustment"}, Source: "GNU coreutils nice"},
	{Words: []string{"cross-env"}, Passes: true, Assigns: true, Source: "github.com/kentcdodds/cross-env README"},
	{Words: []string{"npx"}, Passes: true, Alone: []string{"-y", "--yes", "--no", "--no-install"}, Values: []string{"-p", "--package"}, Source: "docs.npmjs.com/cli/commands/npx"},
	{Words: []string{"npm", "exec"}, Passes: true, Alone: []string{"-y", "--yes", "--no"}, Values: []string{"--package"}, Source: "docs.npmjs.com/cli/commands/npm-exec"},
	{Words: []string{"pnpm", "exec"}, Passes: true, Source: "pnpm.io/cli/exec"},
	{Words: []string{"yarn", "exec"}, Passes: true, Source: "yarnpkg.com/cli/exec"},
	{Words: []string{"poetry", "run"}, Passes: true, Source: "python-poetry.org/docs/cli/#run"},
	{Words: []string{"pipenv", "run"}, Passes: true, Source: "pipenv.pypa.io, pipenv run"},
	{Words: []string{"uv", "run"}, Passes: true, Alone: []string{"--frozen", "--locked", "--no-sync", "--no-dev"}, Source: "docs.astral.sh/uv/reference/cli/#uv-run (the command form)"},
	{Words: []string{"bundle", "exec"}, Passes: true, Source: "bundler.io/man/bundle-exec.1.html"},

	{Words: []string{"npm"}, Env: packageEnv, Named: "npm_config_userconfig", Prefix: "npm_config_", Options: nodeOptions, Settings: []string{".npmrc", "/root/.npmrc", "/usr/local/etc/npmrc"}, Dir: "--prefix",
		Alone: []string{"-s", "--silent", "-q", "--quiet", "--if-present", "--no-audit", "--no-fund", "--no-optional", "--production", "--legacy-peer-deps", "--force", "-f",
			"-g", "--global", "--no-save", "--no-progress", "--prefer-offline"},
		Values: []string{"--omit", "--include", "--loglevel", "--registry", "--cache"},
		Scripts: &c.ScriptForms{File: "package.json", Above: true, Builds: []string{"binding.gyp"}, Run: []string{"run", "run-script", "rum", "urn"}, Named: []string{"start", "test", "stop"},
			Install:  []string{"ci", "clean-install", "install", "i", "add"},
			Installs: installs, Around: true, Skips: []string{"--ignore-scripts"}, Start: "node server.js", Works: npmWorks},
		Source: "docs.npmjs.com/cli/using-npm/scripts (Pre & Post Scripts, npm ci, npm start), /commands/npm-run; npm 11.19 lib/commands/publish.js, pack.js"},
	{Words: []string{"yarn"}, Env: packageEnv, Prefix: "npm_config_", Options: nodeOptions, Settings: []string{".yarnrc", ".yarnrc.yml", ".pnp.cjs", ".pnp.js", ".npmrc", "/root/.yarnrc", "/root/.yarnrc.yml", "/root/.npmrc"}, Dir: "--cwd",
		Alone: []string{"-s", "--silent", "--frozen-lockfile", "--immutable", "--non-interactive", "--production", "--prod", "--no-progress"},
		Scripts: &c.ScriptForms{File: "package.json", Above: true, Builds: []string{"binding.gyp"}, Run: []string{"run"}, Install: []string{"", "install"}, Installs: installs, Skips: []string{"--ignore-scripts"},
			Lock: "yarn.lock", Majors: []string{"0", "1"}, OwnShell: true,
			Own: []string{"add", "audit", "autoclean", "bin", "cache", "check", "config", "constraints", "create", "dedupe", "dlx", "explain", "exec", "generate-lock-entry",
				"global", "help", "import", "info", "init", "licenses", "link", "list", "login", "logout", "node", "npm", "outdated", "owner", "pack", "patch", "patch-commit",
				"plugin", "policies", "publish", "rebuild", "remove", "search", "set", "stage", "tag", "team", "unlink", "unplug", "up", "upgrade", "upgrade-interactive",
				"version", "versions", "why", "workspace", "workspaces"},
			Others: true, ArgsFollow: true},
		Source: "classic.yarnpkg.com/en/docs/cli/run and yarnpkg.com/cli/run: yarn 1 runs pre and post scripts (yarnpkg/yarn src/cli/commands/run.js), a later one does not (yarnpkg/berry plugin-essentials, commands/run.ts)"},
	{Words: []string{"pnpm"}, Env: packageEnv, Named: "npm_config_userconfig", Prefix: "npm_config_", Options: nodeOptions, Settings: []string{".npmrc", "pnpm-workspace.yaml", ".pnpmfile.cjs", ".pnpmfile.mjs", "/root/.npmrc"}, Dir: "--dir",
		Alone: []string{"-s", "--silent", "--frozen-lockfile", "--prod", "-P", "--prefer-offline", "--if-present"},
		Scripts: &c.ScriptForms{File: "package.json", Builds: []string{"binding.gyp"}, Run: []string{"run", "run-script"}, Named: []string{"start", "test"}, Install: []string{"install", "i"},
			Installs: installs, Skips: []string{"--ignore-scripts"}, ArgsFollow: true, Start: "node server.js"},
		Source: "pnpm.io/cli/run: whether pre and post scripts are run is a setting whose default depends on the version"},

	{Words: []string{"hardhat"}, Task: "run", Env: hardhatEnv, Options: nodeOptions, Settings: hardhatConfig, Loads: asNamed, Network: hardhat, Chain: hardhatChain, Alone: hardhatAlone, Values: hardhatValues,
		Source: "github.com/NomicFoundation/hardhat 2.22.17 builtin-tasks/run.ts, core/params, and 3.25.0 builtin-plugins/run, network-manager"},
	{Words: []string{"hardhat"}, Task: "test", Env: hardhatEnv, Options: nodeOptions, Settings: hardhatConfig, Tests: true, TestFiles: hardhatTests, Network: hardhat, Chain: hardhatChain, Alone: append([]string{"--bail", "--parallel"}, hardhatAlone...),
		Values: append([]string{"--grep"}, hardhatValues...), Source: "github.com/NomicFoundation/hardhat 2.26.3 builtin-tasks/test.ts, core/config/config-resolution.ts, and 3.0.6 builtin-plugins/test"},
	{Words: []string{"forge", "script"}, Contracts: &c.ContractForm{Name: []string{"--tc", "--target-contract"}, Function: []string{"-s", "--sig"},
		Default: "run", First: "setUp", Sends: []string{"--broadcast"}, Holds: []string{"--debug"}, Resumes: []string{"--resume"}},
		Network: &c.NetworkForm{Flags: []string{"-r", "--rpc-url", "--fork-url"}, Settings: forgeSettings}, Chain: forgeChain,
		Alone: append([]string{"--legacy", "--batch", "--skip-simulation", "--no-compile", "--unlocked", "--start-fresh", "--multi", "--slow", "--non-interactive",
			"--disable-code-size-limit", "--verify", "--verify-external"}, append(walletAlone, forgeAlone...)...),
		Values: append([]string{"--args-json", "--priority-gas-price", "--estimate", "-g", "--gas-estimate-multiplier", "--sender-nonce", "--confirmations", "--with-gas-price",
			"--timeout", "--etherscan-api-key", "--dump"}, append(walletValues, forgeValues...)...),
		Source: "github.com/foundry-rs/foundry v1.11.0 crates/script/src/lib.rs (ScriptArgs, should_broadcast), build.rs, runner.rs; crates/config/src/lib.rs (eth_rpc_url)"},
	{Words: []string{"forge", "test"}, Tests: true, Network: &c.NetworkForm{Flags: []string{"-r", "--rpc-url", "--fork-url"}, Settings: forgeSettings}, Chain: forgeChain,
		Alone: append([]string{"--gas-report", "--summary", "--detailed", "-l", "--list", "--allow-failure", "--fail-fast", "--rerun", "--show-progress", "--junit"}, forgeAlone...),
		Values: append([]string{"--mt", "--match-test", "--nmt", "--no-match-test", "--mc", "--match-contract", "--nmc", "--no-match-contract", "--mp", "--match-path",
			"--nmp", "--no-match-path", "--fuzz-runs", "--fuzz-seed", "--etherscan-api-key"}, forgeValues...),
		Source: "github.com/foundry-rs/foundry v1.11.0 crates/forge/src/cmd/test"},

	{Words: []string{"cargo"}, Builds: &cargo, Source: cargoSource},
	{Words: []string{"go", "test"}, Tests: true, Packages: goTests, Env: []string{"GOFLAGS"},
		Source: "go help test, testflag, packages and build; go 1.25.7 src/cmd/go/internal/test/testflag.go (testFlags), src/testing/match.go"},
	{Words: []string{"go", "run"}, PackageRun: goTests, Nothing: []string{"-n"}, Env: []string{"GOFLAGS"},
		Alone: []string{"-a", "-x", "-v", "-work", "-trimpath", "-linkshared", "-modcacherw", "-buildvcs", "-json", "-cover"},
		Values: []string{"-p", "-covermode", "-coverpkg", "-asmflags", "-buildmode", "-compiler", "-gccgoflags", "-gcflags", "-installsuffix", "-ldflags",
			"-mod", "-modfile", "-overlay", "-pgo", "-pkgdir", "-toolexec"},
		Source: "go help run, build and packages; go 1.25.7 src/cmd/go/internal/run/run.go (runRun), src/cmd/go/internal/work/build.go (AddBuildFlags)"},

	{Words: []string{"tsc"}, Env: nodeEnv, Options: nodeOptions, Settings: []string{"tsconfig.tsbuildinfo"}, Alone: []string{"--pretty", "--listEmittedFiles", "--diagnostics"},
		Compiles: &c.CompileForm{Config: []string{"-p", "--project"}, File: "tsconfig.json", Nothing: []string{"--noEmit", "-v", "--version"}},
		Source:   "typescriptlang.org/docs/handbook/compiler-options.html"},
}

// installs are the scripts of a package that installing what it needs runs, in order.
var installs = []string{"preinstall", "install", "postinstall", "prepublish", "preprepare", "prepare", "postprepare"}

// npmWorks run a package's scripts around making the archive of it, none with a pre or post script of its own; a dry run runs
// them too (npm 11.19 lib/commands/publish.js, libnpmpack lib/index.js, pacote lib/dir.js, npm-package-arg lib/npa.js).
var npmWorks = []c.ScriptWork{
	{Name: "publish", Runs: []string{"prepublishOnly", "prepack", "prepare", "postpack", "publish", "postpublish"}, Packed: npmPacked,
		Alone: []string{"--dry-run", "--provenance", "--no-provenance", "--json", "--foreground-scripts"}, Values: []string{"--access", "--tag", "--otp", "--provenance-file"}},
	{Name: "pack", Runs: []string{"prepack", "prepare", "postpack"}, Packed: npmPacked,
		Alone: []string{"--dry-run", "--json", "--foreground-scripts"}, Values: []string{"--pack-destination"}},
}

var npmPacked = []string{".tgz", ".tar.gz", ".tar"}

// packageEnv are the variables that change which scripts a package manager runs, with what shell, of which package, or what
// node loads first, and those naming a file that may (docs.npmjs.com/cli/using-npm/config; yarnpkg.com/configuration/yarnrc).
var packageEnv = []string{"npm_config_ignore_scripts", "npm_config_script_shell", "npm_config_shell", "npm_config_node_options", "npm_config_prefix",
	"npm_config_userconfig", "npm_config_globalconfig", "npm_config_workspace", "npm_config_workspaces", "npm_config_enable_pre_post_scripts",
	"npm_config_global", "npm_config_location", "npm_config_dry_run", "npm_config_package_lock_only", "npm_config_onload_script", "npm_config_verify_deps_before_run",
	"pnpm_config_ignore_scripts", "pnpm_config_script_shell", "pnpm_config_node_options", "pnpm_config_enable_pre_post_scripts",
	"YARN_IGNORE_PATH", "YARN_YARN_PATH", "YARN_RC_FILENAME", "YARN_ENABLE_SCRIPTS", "YARN_IGNORE_SCRIPTS", "YARN_SCRIPT_SHELL", "NODE_OPTIONS"}

// pythonKept are the modules python holds itself or has loaded before it looks in the directory it runs in
// (sys.builtin_module_names; Lib and Tools/build/freeze_modules.py of 3.13), as far as a module can be run by the name.
var pythonKept = []string{"abc", "codecs", "genericpath", "io", "ntpath", "os", "posixpath", "runpy", "site", "stat", "sys", "time", "zipimport"}

// goTests are the flags of go help test, testflag and build.
var goTests = &c.PackageTestForm{Module: "go.mod", Workspace: "go.work", Source: ".go", Tests: "_test.go", Wildcard: "...", All: "all", Left: []string{"testdata", "vendor"},
	Prefix: "test.", Names: "-run", Skips: "-skip", Benchmarks: "-bench", Tags: "-tags", Runner: "-exec", Rest: "-args", Dir: "-C",
	Tagged: []string{"-race", "-msan", "-asan"}, Nothing: []string{"-c", "-n"}, Never: []string{"-count=0"}, Lists: []string{"-list"},
	Alone: []string{"-a", "-x", "-v", "-i", "-json", "-short", "-failfast", "-fullpath", "-cover", "-benchmem", "-work", "-trimpath", "-linkshared", "-modcacherw",
		"-buildvcs", "-artifacts"},
	Values: []string{"-benchtime", "-blockprofile", "-blockprofilerate", "-count", "-covermode", "-coverpkg", "-coverprofile", "-cpu", "-cpuprofile",
		"-fuzz", "-fuzztime", "-fuzzminimizetime", "-list", "-memprofile", "-memprofilerate", "-mutexprofile", "-mutexprofilefraction", "-o", "-outputdir",
		"-parallel", "-shuffle", "-timeout", "-trace", "-vet", "-p", "-asmflags", "-buildmode", "-compiler", "-gccgoflags", "-gcflags", "-installsuffix", "-ldflags",
		"-mod", "-modfile", "-overlay", "-pgo", "-pkgdir", "-toolexec"},
	Host: goHost}

// goHost are the build tags the system, the machine and the tool chain set (go 1.25.7 src/internal/syslist, src/cmd/go/internal/imports/build.go).
var goHost = []string{"aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos", "ios", "js", "linux", "nacl", "netbsd", "openbsd", "plan9", "solaris",
	"wasip1", "windows", "zos", "386", "amd64", "amd64p32", "arm", "armbe", "arm64", "arm64be", "loong64", "mips", "mipsle", "mips64", "mips64le", "mips64p32",
	"mips64p32le", "ppc", "ppc64", "ppc64le", "riscv", "riscv64", "s390", "s390x", "sparc", "sparc64", "wasm", "unix", "cgo", "gc", "gccgo", "boringcrypto",
	"go1.*", "goexperiment.*"}

// nodeOptions holds flags of node, which may have it run a file before the one named.
const nodeOptions = "NODE_OPTIONS"

var nodeEnv = []string{nodeOptions}

// tsNodeEnv are node's and those naming ts-node another configuration, directory or compiler (dist/index.js, DEFAULTS).
var tsNodeEnv = []string{nodeOptions, "TS_NODE_PROJECT", "TS_NODE_CWD", "TS_NODE_DIR", "TS_NODE_COMPILER"}

// pythonPath: site imports sitecustomize, and usercustomize where the user's own packages are on, before the directory of
// the program is among those looked in (docs.python.org/3/library/site.html, using/cmdline.html). With -E the variable is not
// read, with -S neither is imported.
var pythonPath = &c.ModulePaths{Env: "PYTHONPATH", First: []string{"sitecustomize/__init__.py", "sitecustomize.py"},
	Maybe: []string{"usercustomize/__init__.py", "usercustomize.py"}, Without: []string{"-E", "-S"}}

var (
	hardhat = &c.NetworkForm{Flags: []string{"--network"}, Settings: []string{"HARDHAT_NETWORK", "defaultNetwork"}, Sends: true}
	// hardhatConfig is loaded before the script, runs as any module, and may give the task another body.
	hardhatConfig = []string{"hardhat.config.js", "hardhat.config.cjs", "hardhat.config.mjs", "hardhat.config.ts", "hardhat.config.cts", "hardhat.config.mts"}
	hardhatTests  = &c.TestForm{Config: hardhatConfig, ConfigFlag: "--config", Setting: "paths.tests", Endings: []string{".js", ".cjs", ".mjs"},
		Typed: []string{".ts", ".cts", ".mts"}, TypedBy: []string{".ts", ".cts"}, Package: "hardhat", Version: "2"}
	hardhatEnv    = append([]string{"HARDHAT_CONFIG"}, nodeEnv...)
	hardhatAlone  = []string{"--no-compile", "--show-stack-traces", "--verbose", "--typecheck"}
	hardhatValues = []string{"--config", "--max-memory", "--tsconfig", "--build-profile"}
	forgeSettings = []string{"FOUNDRY_ETH_RPC_URL", "DAPP_ETH_RPC_URL", "eth_rpc_url"}
	// forgeAlone and forgeValues are the flags of crates/cli/src/opts (evm.rs, build), crates/wallets and crates/verify. One that
	// takes a value or not (--optimize), several (--skip) or another project (--root) is left out.
	forgeAlone = []string{"-v", "-vv", "-vvv", "-vvvv", "-vvvvv", "--json", "-q", "--quiet", "--color", "--force", "--no-cache", "--no-auto-detect", "--offline",
		"--use-literal-content", "--no-metadata", "--build-info", "--ast", "--via-ir", "--fork-state-by-number", "--no-storage-caching", "--no-fork-bal", "--fork-prefetch",
		"--ffi", "--live-logs", "--always-use-create-2-factory", "--isolate", "--no-isolate", "--disable-block-gas-limit", "--no-block-gas-limit", "--no-gas-limit",
		"--enable-tx-gas-limit", "--tx-gas-limit"}
	forgeValues = []string{"--libraries", "--ignored-error-codes", "--use", "--evm-version", "--optimizer-runs", "--fork-block-number", "--fork-retries", "--fork-retry-backoff",
		"--initial-balance", "--sender", "--create2-deployer", "--hardfork", "--code-size-limit", "--chain", "--chain-id", "--gas-price", "--block-base-fee-per-gas", "--base-fee",
		"--tx-origin", "--block-coinbase", "--block-timestamp", "--block-number", "--block-difficulty", "--block-prevrandao", "--block-gas-limit", "--gas-limit", "--memory-limit",
		"--rpc-timeout", "--compute-units-per-second", "--cups"}
	walletAlone  = []string{"-i", "--interactive", "-l", "--ledger", "-t", "--trezor", "--aws", "--gcp", "--turnkey", "--azure"}
	walletValues = []string{"--interactives", "--private-key", "--private-keys", "--mnemonics", "--mnemonic-paths", "--mnemonic-passphrases", "--mnemonic-derivation-paths",
		"--hd-paths", "--mnemonic-indexes", "--keystore", "--keystores", "--account", "--accounts", "--password", "--password-file", "--verifier", "--verifier-api-key",
		"--verifier-url", "--retries", "--delay"}
)

const nodeSource = "nodejs.org/api/cli.html, and modules.html, All together: the file named, with an extension, or a directory's package.json or index"

var (
	node = []c.LoadForm{{Kept: []string{"inspect"}, Names: []string{"*", "*.js", "*.json", "*.node", "*/package.json", "*/index.js", "*/index.json", "*/index.node"}}}
	// asNamed runs the file of the name itself.
	asNamed = []c.LoadForm{{Names: []string{"*"}}}
	// nodeFirst: every --require runs before the first --import; the latter takes the file of the very name.
	nodeFirst = []c.PreloadForm{{Flags: []string{"-r", "--require"}, Names: node[0].Names}, {Flags: []string{"--import"}, Names: []string{"*"}}}
	nodeAlso  = []string{"--loader", "--experimental-loader"}
	// nodeAlone and nodeValues are the flags of node 22 and 24 that load no file and leave the one named what it is. Left out,
	// so that each is a gap: those naming code or settings to load (--env-file, --openssl-config, --snapshot-blob), those deciding
	// what a name stands for (--preserve-symlinks, --experimental-specifier-resolution, --input-type, --entry-url), the test
	// runner's, and those keeping node from reading (--permission).
	nodeAlone = []string{"--enable-source-maps", "--no-warnings", "--no-deprecation", "--trace-warnings", "--trace-deprecation", "--trace-uncaught",
		"--max-old-space-size", "--max-semi-space-size", "--stack-size", "--expose-gc", "--inspect", "--inspect-brk", "--inspect-wait",
		"--experimental-strip-types", "--watch", "--watch-preserve-output",
		"--abort-on-uncaught-exception", "--cpu-prof", "--disable-sigusr1", "--disable-wasm-trap-handler", "--disallow-code-generation-from-strings",
		"--enable-network-family-autoselection", "--experimental-abortcontroller", "--experimental-async-context-frame", "--experimental-detect-module",
		"--experimental-eventsource", "--experimental-import-meta-resolve", "--experimental-json-modules", "--experimental-modules",
		"--experimental-require-module", "--experimental-top-level-await", "--experimental-transform-types", "--experimental-vm-modules",
		"--experimental-wasi-unstable-preview1", "--experimental-webstorage", "--force-node-api-uncaught-exceptions-policy", "--frozen-intrinsics",
		"--heap-prof", "--insecure-http-parser", "--interpreted-frames-native-stack", "--jitless",
		"--network-family-autoselection", "--no-experimental-fetch", "--no-experimental-global-customevent", "--no-experimental-global-navigator",
		"--no-experimental-global-webcrypto", "--no-experimental-repl-await", "--no-experimental-sqlite", "--no-experimental-websocket",
		"--no-extra-info-on-fatal-exception", "--no-network-family-autoselection", "--node-memory-debug", "--openssl-legacy-provider",
		"--pending-deprecation", "--perf-basic-prof", "--perf-basic-prof-only-functions", "--perf-prof", "--report-compact", "--report-exclude-env",
		"--report-exclude-network", "--report-on-fatalerror", "--report-on-signal", "--report-uncaught-exception", "--stack-trace-limit",
		"--throw-deprecation", "--tls-max-v1.2", "--tls-max-v1.3", "--tls-min-v1.0", "--tls-min-v1.1", "--tls-min-v1.2", "--tls-min-v1.3",
		"--trace-exit", "--trace-sigint", "--trace-sync-io", "--trace-tls", "--track-heap-objects", "--use-bundled-ca", "--use-env-proxy",
		"--use-openssl-ca", "--use-system-ca", "--zero-fill-buffers"}
	// nodeValues take the next word where none is joined to them; an option of V8 (--stack-size) never does.
	nodeValues = []string{"-C", "--conditions", "--title", "--unhandled-rejections", "--max-http-header-size", "--max-old-space-size-percentage", "--watch-path",
		"--cpu-prof-dir", "--cpu-prof-interval", "--cpu-prof-name", "--diagnostic-dir", "--disable-warning", "--dns-result-order",
		"--heap-prof-dir", "--heap-prof-interval", "--heap-prof-name", "--heapsnapshot-near-heap-limit", "--heapsnapshot-signal", "--icu-data-dir",
		"--inspect-port", "--debug-port", "--inspect-publish-uid", "--localstorage-file", "--network-family-autoselection-attempt-timeout",
		"--redirect-warnings", "--report-dir", "--report-directory", "--report-filename", "--report-signal", "--secure-heap", "--secure-heap-min",
		"--tls-cipher-list", "--tls-keylog", "--trace-event-categories", "--trace-event-file-pattern", "--v8-pool-size", "--watch-kill-signal"}
)
