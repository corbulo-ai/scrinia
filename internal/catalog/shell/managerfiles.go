package shell

// ManagerFiles are the files of settings package managers, and the tools beside them, read from a repository: patterns (path.Match) of a base name, or
// of a directory and a base name. Which of them the index reads, and how far, is said by the rows it has of each (model.ManagerSettings).
var ManagerFiles = []string{
	".npmrc",              // npm, pnpm, yarn 1, bun: docs.npmjs.com/cli/configuring-npm/npmrc
	".yarnrc",             // yarn 1: classic.yarnpkg.com/en/docs/yarnrc
	".yarnrc.yml",         // yarn 2 and later: yarnpkg.com/configuration/yarnrc
	"pnpm-workspace.yaml", // pnpm: pnpm.io/settings
	"bunfig.toml",         // bun: bun.sh/docs/runtime/bunfig
	"pip.conf",            // pip: pip.pypa.io/en/stable/topics/configuration
	".pypirc",             // twine and others: packaging.python.org/en/latest/specifications/pypirc
	"uv.toml",             // uv: docs.astral.sh/uv/concepts/configuration-files
	"poetry.toml",         // poetry: python-poetry.org/docs/configuration
	"foundry.toml",        // forge: getfoundry.sh/config
	"hardhat.config.*",    // hardhat's, which is code
	".cargo/config",       // cargo: doc.rust-lang.org/cargo/reference/config.html
	".cargo/config.toml",
	"tsconfig.json", // ts-node reads its settings from it, of whatever middle name
	"tsconfig.*.json",
	"jsconfig.json",
}

// SettingManifests are the manifests of packages that state such settings beside their requirements, in the same patterns: a package.json
// (packageManager, publishConfig) and a Cargo.toml (default-run, default-members, resolver, publish). No other manifest has a row among the
// settings: a go.mod and a pyproject.toml state none the index reads.
var SettingManifests = []string{"package.json", "Cargo.toml"}

// LaterSettings are the settings of files an index says it read to their end, or whose requirements it holds, that an older index does not hold: of
// such a file nothing else says that one may be missing.
var LaterSettings = []LaterSetting{
	{File: "package.json", Kinds: "the package manager it names (packageManager)", Since: 259},
	{File: "package.json", Kinds: "where the package is published (publishConfig)", Since: 261},
	{File: ".npmrc", Kinds: "the registries it names, and with what it signs in to them", Since: 261},
	{File: "Cargo.toml", Kinds: "the programs a command means (default-run, default-members), the resolver, and where the package may be published (publish)", Since: 261},
}

// LaterSetting are settings of the files named File (a pattern as those of ManagerFiles) that an index holds only from model version Since on. Kinds
// names them.
type LaterSetting struct {
	File, Kinds string
	Since       int
}
