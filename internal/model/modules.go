package model

// ModuleKind is what a module row is.
type ModuleKind uint8

// Module kinds.
const (
	ModuleInvalid    ModuleKind = iota // zero value; never stored
	ModuleRepository                   // a module of the repository: a manifest of the checkout declares it
	ModuleDependency                   // a dependency at one version: code the repository builds with from outside the checkout
)

// ModuleFlag is a set of facts about a module row.
type ModuleFlag uint8

// Module flags.
const (
	// ModulePrivate: a repository module its manifest marks not publishable (npm "private", Cargo publish = false).
	ModulePrivate ModuleFlag = 1 << iota
	// ModuleGraphOnly: a dependency whose lock evidence covers only its module file (Go's /go.mod-only go.sum line):
	// the build reads its requirements, nothing states that its code is built.
	ModuleGraphOnly
	// ModuleLangRecorded: the language package read a repository module's manifest for the language version and
	// toolchain it declares (Modules.LangVersion, Toolchain; NoStr there is "the manifest states none"). Without it
	// neither is known: a language that does not record them, or a generation written before they were stored.
	ModuleLangRecorded
)

// Modules are the repository's own modules and the dependency versions they build with: one row per
// identity — a repository module is (ecosystem, manifest path), a dependency (ecosystem, name, version, location),
// so one dependency at two versions is two rows, and a fork taken from a git URL or a local path is its own row.
// A language package reads its own manifests; no shared code names an ecosystem.
type Modules struct {
	Kind      []ModuleKind // repository module or dependency
	Ecosystem []StrIx      // the ecosystem the language declares ("go", "npm", …)
	Name      []StrIx      // the module path or package name
	// Version: a dependency's exact version, NoStr when it is not known (no lock entry selects one); a repository
	// module's declared version, NoStr when it declares none.
	Version []StrIx
	// Manifest: a repository module's manifest path; NoStr for a dependency.
	Manifest []StrIx
	// Location: where a dependency's code comes from when not from its registry (a git URL, a path outside the
	// checkout); NoStr for a registry dependency and a repository module.
	Location []StrIx
	// Integrity: the content hash a lock entry states for a dependency (Go "h1:", npm "sha512-"); NoStr when none.
	Integrity []StrIx
	Flags     []ModuleFlag // private, graph-only, language recorded
	// Compl and Reason: a repository module whose manifest does not parse is Open (ReasonConfiguration) and has no
	// requirement rows — never "no dependencies".
	Compl  []Completeness
	Reason []Reason // why Open
	// LangVersion: the language version a repository module's manifest declares, as written (Go: the go directive,
	// "1.23"; the analogue in another ecosystem would be Python's requires-python or Cargo's rust-version, not
	// recorded yet). NoStr when the manifest states none or the row is a dependency; read only on a row with
	// ModuleLangRecorded.
	LangVersion []StrIx
	// Toolchain: the toolchain a repository module's manifest names, as written (Go: the toolchain directive,
	// "go1.23.4"). NoStr when it names none or the row is a dependency; read only on a row with ModuleLangRecorded.
	Toolchain []StrIx
}

// RequireForm is how a requirement's requested version is written.
type RequireForm uint8

// Requirement forms.
const (
	FormInvalid   RequireForm = iota // zero value; never stored
	FormExact                        // one exact version
	FormRange                        // a version range ("^4.18.2", ">=2.31")
	FormAny                          // any version ("*", "latest", empty)
	FormRef                          // a git branch, tag or commit
	FormPath                         // a local path
	FormURL                          // a URL to an archive
	FormWorkspace                    // a workspace member ("workspace:*")
	FormCatalog                      // a named catalogue entry (pnpm "catalog:")
)

// RequireSource is where a requirement's code comes from.
type RequireSource uint8

// Requirement sources.
const (
	ReqSourceInvalid RequireSource = iota // zero value; never stored
	ReqRegistry                           // the ecosystem's default registry
	ReqOtherRegistry                      // another registry (Registry names it)
	ReqGit                                // a git repository
	ReqURL                                // an archive URL
	ReqPath                               // a local path
	ReqWorkspace                          // a member of the same workspace
	ReqReplaced                           // a replacement the manifest states (a Go replace, a Cargo [patch]): To is the replacement
)

// RequireRelation is how a module comes to require a dependency.
type RequireRelation uint8

// Requirement relations.
const (
	RelationInvalid    RequireRelation = iota // zero value; never stored
	RelationDirect                            // the manifest declares it
	RelationIndirect                          // the manifest lists it as needed only by its dependencies (Go "// indirect")
	RelationTransitive                        // only a lockfile lists it for this importer
	RelationInherited                         // declared by reference to a workspace declaration (Cargo workspace = true)
)

// RequireGroup is the set of dependency groups a requirement is declared in.
type RequireGroup uint8

// Requirement groups.
const (
	GroupProduction RequireGroup = 1 << iota // the production dependencies
	GroupDev                                 // development dependencies
	GroupTest                                // test dependencies
	GroupBuild                               // build-time dependencies
	GroupOptional                            // optional dependencies
	GroupPeer                                // peer dependencies
)

// Requirements are what each module asks for and what is chosen (edge EdgeDRequires, implicit from this
// table): one row per requirement line of a manifest and per lock entry of an importer, From a repository module To
// the module row the build takes code from (for a replacement, the replacement; the declared name is AsName).
type Requirements struct {
	From []uint32 // row of Modules: the requiring repository module
	To   []uint32 // row of Modules: the module the build takes code from
	// AsName: the name the manifest uses when it is not To's (a Go replace's original path, an npm "npm:" alias, a
	// Cargo package rename); NoStr otherwise.
	AsName    []StrIx
	Requested []StrIx           // the requested version as written; NoStr when the manifest states none
	Form      []RequireForm     // how Requested is written
	Revision  []StrIx           // a git source's ref or commit; NoStr otherwise
	Source    []RequireSource   // where the code comes from
	Registry  []StrIx           // a non-default registry's URL or name; NoStr for the default
	Groups    []RequireGroup    // the dependency groups it is declared in
	GroupName []StrIx           // a named group ("optional:<g>", "group:<g>"); NoStr when none
	Relation  []RequireRelation // how the module comes to require it
	// SiteFile and SiteLine: the manifest line that states the requirement (a Transitive row: the lock entry).
	SiteFile []StrIx
	SiteLine []uint32 // 1-based
	// ReplaceFile and ReplaceLine: the line that replaces it (Go replace); NoStr and 0 when none.
	ReplaceFile []StrIx
	ReplaceLine []uint32 // 1-based; 0 when none
	// LockFile and LockLine: the lock entry that pins the selected version; NoStr and 0 when no lockfile has one.
	LockFile []StrIx
	LockLine []uint32 // 1-based; 0 when none
	// Compl and Reason of the selection: Exact when a lock entry or the ecosystem's own rule (a Go ≥ 1.17 require)
	// selects To's version; Open with ReasonUnpinned when the version depends on the registry at install time,
	// ReasonConfiguration when the lockfile or the manifest's rules do not fix it.
	Compl  []Completeness
	Reason []Reason // why Open
}

// BuildSetting is what a build setting decides.
type BuildSetting uint8

// Build settings.
const (
	BuildSettingInvalid         BuildSetting = iota // zero value; never stored
	BuildSettingCompiler                            // the compiler: a version, or the path of one
	BuildSettingTarget                              // the machine version compiled for
	BuildSettingPipeline                            // the code generator: "ir" (through the intermediate representation) or "legacy"
	BuildSettingOptimizer                           // whether the optimizer runs: "true" or "false"
	BuildSettingOptimizerRuns                       // how often the optimizer takes the code to run
	BuildSettingRunsCommands                        // whether a test or script may run programs of the machine: "true" or "false"
	BuildSettingFuzzRuns                            // how many inputs a test with parameters is run with
	BuildSettingInvariantRuns                       // how many call sequences an invariant is checked over
	BuildSettingInvariantDepth                      // how many calls one of those sequences makes
	BuildSettingOverflowChecks                      // whether an integer operation whose result does not fit its type panics ("true") or wraps ("false")
	BuildSettingDebugAssertions                     // whether the code that is there for debugging alone is compiled: "true" or "false"
	BuildSettingPanic                               // what a panic does: "unwind", or "abort" (the process ends, and nothing recovers it)
)

// BuildSettings are what a module's configuration states of how its code is compiled and tested, per configuration
// (a profile of its file): one row per setting, for each configuration the file declares. A row no configuration states
// is the tool's own default (Default). What the command line or the environment sets is not in the file and in no row.
type BuildSettings struct {
	Module  []uint32 // row of Modules: the repository module
	Profile []StrIx  // the configuration the row is of ("default", "ci")
	// Additional: a further set of settings of the configuration, compiled beside its main one, which states the row;
	// NoStr for the main one.
	Additional []StrIx
	Setting    []BuildSetting // which setting
	Value      []StrIx        // as the tool reads it; NoStr when it does not (Open); of a row Open with ReasonNotBuilt the key stated there, which the index does not model and which changes what the setting's other row means
	Default    []uint8        // 1: no file states it, Value is what the tool documents for that or derives from another setting
	File       []StrIx        // the file stating it, or the setting it is derived from; NoStr for a default
	Line       []uint32       // 1-based; 0 for a default
	Compl      []Completeness // Exact, or Open where the value is not known
	Reason     []Reason       // why Open: a value of the wrong shape, a file it extends that is not read
}

// PackageBuilds is whether an integer overflow in the code of a repository module's package panics or wraps, per workspace
// that builds the package and configuration of that workspace: the configuration's setting after the
// overrides that are of the package. Of the rows of one module, root, configuration, unit and side one states
// it; those Open with ReasonNotBuilt name places that may say otherwise for some commands.
type PackageBuilds struct {
	Module   []uint32       // row of Modules: the package
	Root     []uint32       // row of Modules: the root whose BuildSettings hold (the package's own, or a workspace's)
	Profile  []StrIx        // the configuration
	Unit     []StrIx        // the unit's import path, of a row that is of one unit alone (a build script); NoStr of the package's others
	Host     []uint8        // 1: as built to run during the build (a build script, a procedural macro and what they use)
	Overflow []uint8        // 1: it panics; 0: it wraps; of a row that is Open it is not known
	Default  []uint8        // 1: no file states it
	File     []StrIx        // the file that decides it; NoStr for a default
	Line     []uint32       // 1-based; 0 for a default
	Compl    []Completeness // Exact, or Open
	Reason   []Reason       // why Open: BuildModeDependent, it panics but for the functions compiled into a package that wraps
}

// DeclaredAddresses are the addresses the code of programs that run on a chain states for itself: one row per
// statement, so several of a program whose statements each hold under a condition. An Exact row of no Address is a program that states
// none where the program's own is stated. An address of another account the code knows is no row.
type DeclaredAddresses struct {
	Module  []uint32       // row of Modules: the repository module
	Root    []uint32       // row of Modules: the root it is a member of, whose settings a build in its own directory takes; NoIndex where that is no module that was read
	Name    []StrIx        // the program's name, as a list of deployed programs names it
	Profile []StrIx        // the configuration the tools that make the file put on a chain take
	Address []StrIx        // the address, its letters' case kept; of an Open row what the code writes in its place, or the macro that may state it
	When    []StrIx        // the condition of the build it holds under, as the language writes one; NoStr for every build
	Default []InBuild      // whether When holds in a build of the module in its own directory that names no feature
	File    []StrIx        // where it is stated, or would be
	Line    []uint32       // 1-based; 0 where none is stated
	Compl   []Completeness // Exact, or Open
	Reason  []Reason       // why Open
}

// InBuild is whether code under a condition is in a build.
type InBuild uint8

// Whether code is in a build.
const (
	InBuildInvalid InBuild = iota // zero value; never stored
	InBuildUnknown                // the condition asks for what is not known of the build: the machine it is for, or a setting
	InBuildIn                     // the condition holds there
	InBuildOut                    // it does not
)

// UsualFeature is the feature of a module that is on unless the build is told otherwise.
const UsualFeature = "default"

// FeatureLinks are what building the repository's modules turns on in them: a feature is a part of a module's code that a
// build has only where something asks for it. One row per thing a feature, or the build of a module, turns on. Which are
// on in one build follows from what its command names (featureset.Of).
type FeatureLinks struct {
	Module  []uint32       // row of Modules: the module whose build, or whose feature, does it
	Feature []StrIx        // that feature; NoStr where the build of Module does it. "dep:" and a name is the use of an optional module, which a feature may ask for and no code sees
	With    []StrIx        // another feature of Module without which it is not done; NoStr for none
	To      []uint32       // row of Modules: the module in which something is turned on; NoIndex for a row that says the feature Feature exists, or without one names Unit
	On      []StrIx        // the feature of To; NoStr where To is built. NoStr in a row of a module to itself: Open, any of its features may be on; with Tests, its tests use it as another module would; with Host, it runs during the build whoever asks for it
	Unit    []StrIx        // of a row of a module alone, with neither To nor Feature: the import path of the unit of it that its programs and other modules take in; NoStr otherwise
	As      []StrIx        // the name Module calls To by, where it is not To's own; NoStr otherwise
	Host    []uint8        // 1: To is built to run during the build
	Tests   []uint8        // 1: only where the tests of Module are built
	Line    []uint32       // the line of Module's manifest stating it; 0 for none
	Compl   []Completeness // Exact, or Open
	Reason  []Reason       // why Open: ReasonBuildModeDependent for a machine only some builds are for
}

// Programs are the programs a repository module's manifest, or the layout of its files, says it makes: one row
// per program, named as the file a build makes of it. Two modules may each have one of a name.
type Programs struct {
	Module   []uint32       // row of Modules: the repository module
	Name     []StrIx        // the program's name
	File     []StrIx        // the file its main function is in; NoStr where the row is Open
	Line     []uint32       // 1-based, in the module's manifest; 0 where no manifest states it and the file's place does
	Features []StrIx        // the features without which it is not built, separated by a comma; NoStr for none
	Example  []uint8        // 1: it shows how the module is used, and is built only where a command asks for it
	Compl    []Completeness // Exact, or Open
	Reason   []Reason       // why Open: the file is computed, or is none the index holds
}

// CompiledWith is which compiler and which set of settings each source file is compiled with, per configuration: a row per set of settings and compiler the file is compiled with. A file the
// configuration does not compile has no row of it.
type CompiledWith struct {
	Module     []uint32       // row of Modules: the repository module
	Profile    []StrIx        // the configuration
	File       []StrIx        // the source file
	Additional []StrIx        // the further set of settings (BuildSettings.Additional); NoStr for the main one
	Version    []StrIx        // the compiler's version; NoStr when the files do not fix one (Open)
	Target     []StrIx        // the machine version, as the compiler of Version supports it; NoStr when no file states one
	As         []StrIx        // the configuration that compiles every file as this one does, which then has this row alone (File NoStr); NoStr for a file's row
	Compl      []Completeness // Exact, or Open where how the file is compiled is not certain
	Reason     []Reason       // why Open
}

// Scripts are the commands a repository module's manifest names for its package manager to run (an npm package's
// "scripts"): one row per name, each on a line of the module's manifest.
type Scripts struct {
	Module []uint32 // row of Modules: the repository module
	Name   []StrIx  // the name it is run by
	Text   []StrIx  // the shell line as written; NoStr for an empty one
	Line   []uint32 // 1-based
}

// Outputs are where a compiler writes what it compiles, as the configuration files it reads say it: a file of
// directory Source with the extension SourceExt becomes the file of the same path below Dir with the extension Ext. One
// row per pair of extensions among the files the configuration compiles, and one per file of Source of such an extension
// that it leaves out and no file it compiles is known to import: Source is then that file, and Ext and
// SourceExt are NoStr.
type Outputs struct {
	Config    []StrIx // the configuration file
	Dir       []StrIx // the directory written, from the checkout's root ("." for it)
	Source    []StrIx // the directory compiled, or the file left out
	Ext       []StrIx // with its dot
	SourceExt []StrIx // with its dot
}

// ManagerSettings are what a file a package manager reads says of which scripts it runs, or how, what a tsconfig says of
// what ts-node runs, and what cargo's files say of which programs a command builds and where it writes them (§3.21): one row per setting that may change that, and one of no Name for a settings file that was
// read to its end, a tsconfig with those it extends, so that what it does not state is known. A file of which a line is not read has the rows of the others, and none of no Name. A setting that is not on the list of those that are read is left out, and nothing says so. So are the settings that say which registry
// a package is published to, and with what (§3.20). Such a file holds credentials: no value is stored but those Value names. Of a hardhat.config it is where the
// tests are (paths.tests, the default stated too) and the major version of hardhat the package asks for (hardhat), both with their value, and
// never a row of no Name: a configuration is code. Of it and of a foundry.toml it is what it states of the networks it names too
// (internal/localchain): an address without what may be a key, a number, and one word for the accounts.
type ManagerSettings struct {
	File []StrIx // the settings file, the manifest or the lock file
	Name []StrIx // the setting; packageManager for the tool and version a manifest names, or a lock file's own format tells; publishConfig.NAME of a package.json, publish of a Cargo.toml
	// Value: packageManager's, as the manifest writes it ("yarn@4.1.0"), or of a lock file the first version that writes its
	// format ("yarn@1", "yarn@2"); of a registry its address, without a credential in it; of a credential for one (//host/:_authToken) the
	// variable it is; of publish the registries, by comma. Of default-run the program, of default-members a member's manifest, a row each, of
	// resolver the version, stated or what the edition means (Line 0), of build.target-dir and build.target what the file writes. NoStr
	// otherwise, for default-members that name no member, and for a value in a form that is not read.
	Value []StrIx
	Line  []uint32 // 1-based; 0 for the row of no Name
}

// ModuleFacts are one language's module portion of a generation: its repository modules, the dependency versions
// they build with, their requirements, how they are compiled, their scripts, where they are compiled to and the settings
// of their package managers, with its own strings. The generation merges every language's portion, a dependency row of one
// identity stored once.
type ModuleFacts struct {
	Modules      Modules           // the module rows
	Requirements Requirements      // the requirement rows, naming rows of Modules
	Build        BuildSettings     // the build settings, naming rows of Modules
	Compiled     CompiledWith      // what each file is compiled with, naming rows of Modules
	Packages     PackageBuilds     // whether each package's code checks overflow, naming rows of Modules
	Programs     Programs          // the programs, naming rows of Modules
	Features     FeatureLinks      // what turns the features of the modules on, naming rows of Modules
	Addresses    DeclaredAddresses // the addresses programs of a chain declare, naming rows of Modules
	Scripts      Scripts           // the script rows, naming rows of Modules
	Outputs      Outputs           // the rows of what is compiled where
	Settings     ManagerSettings   // what their package managers' files say of the scripts run
	Strings      Strings           // the portion's strings
}
