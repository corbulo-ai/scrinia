package model

// StartRecord is which functions the programs of the generation's configuration files start: the
// command of a build stage, a compose service or a container followed through the files a build makes and brings to the
// source it is made from, and to that source's functions of role Main. A program is named by its data file and the row
// of DataScopes in it. Every program followed has a row in Starts, in Gaps or in both: no gap means the functions are
// all it may start. Rows are sorted by (Path, Scope).
//
// Commands are the commands of a workflow's steps (§3.20), and those of package scripts and make targets, which RunBy says what
// programs run (§3.14). What one starts is in the same tables: a row whose Path is NoStr is of the command at row Scope of
// Commands. What a step starts is what its commands do: a row of the step itself is only a gap of no one command of it.
type StartRecord struct {
	Head       StartHead          // its size, or that the run failed
	Starts     Starts             // the functions started
	Places     StartPlaces        // the lines the way to each goes through
	Gaps       StartGaps          // where a program's command could not be followed, or not for certain
	Builds     StartBuilds        // the build that made the program a function is started of
	Otherwise  StartBuildGaps     // what may make a build another than its row says
	Features   FeatureSets        // the modules and features those programs are built from, each set once
	Commands   CommandStarts      // the commands of steps, and those of package scripts and make targets
	RunBy      CommandRuns        // which programs run those of scripts and targets
	RunPlaces  CommandRunPlaces   // the lines the way to each goes through
	Uses       Uses               // the code from outside the repository that steps run
	Handed     UseSecrets         // the secrets the steps hand it
	Held       HeldSecrets        // those the variables of a workflow's file and jobs hold
	Publish    Publishes          // what the steps send out of the repository
	With       PublishCredentials // with what a publish identifies itself
	Open       PublishGaps        // what is not known of a publish
	Chains     ChainCalls         // the calls of tools that open a chain or talk to one, among what the programs and the commands run
	ChainOpen  ChainGaps          // what is not known of them
	Containers ContainerCalls     // the images they build, and the containers they start or enter
	Reads      ContainerFiles     // the files read for each
	Sets       ContainerSets      // the variables each call gives
	Unread     ContainerGaps      // what is not known of them
	Changes    SettingChanges     // the settings they change in files before a program reads those
	Loads      SettingReads       // the changed files the programs read
	Branches   SettingBranches    // the conditions those stand under
	Unsettled  SettingGaps        // what is not known of them
	Unfollowed StartUnfollowed    // what may run more of all these, and is not followed
	Tests      TestRuns           // the starts that are a runner's of the tests of packages
	TestDirs   TestPackages       // the packages of each
	Strings    Strings            // the record's strings; on an Absent record, what failed: its one string
}

// StartHead states the record's size, or that the run failed.
type StartHead struct {
	Programs uint32 // programs followed
	Absent   Reason // why the run failed alone at publication; ReasonInvalid when it succeeded
	Rules    Hash   // the digest of the command rules the build steps were read by (catalog.Catalog.CommandRules): a run whose rules are others makes the record again
}

// Starts are the functions programs start.
type Starts struct {
	Path     []StrIx   // the data file stating the program; NoStr: Scope is a row of Commands
	Scope    []uint32  // its row of the file's DataScopes
	Unit     []uint32  // the function's unit: a row of the manifest's unit table; NoIndex for a test runner, whose row of TestRuns says what it runs
	Callable []KeyHash // the function's declaration key
}

// CommandStarts are the commands the steps of workflows run, and those package scripts and make targets state, each followed by itself over the
// files as the checkout holds them, whoever runs it (CommandRuns). One row per command that runs something, builds an image, or may; a command known
// to run nothing of the repository (it prints, or writes a file) has none.
type CommandStarts struct {
	Path     []StrIx        // the file stating the command
	Line     []uint32       // its line
	Text     []StrIx        // the command as written, without its secrets
	Network  []StrIx        // the network it names for its transactions, as written; NoStr where it names none
	Settings []StrIx        // where it names none and its tool takes one: the settings that decide it, separated by a comma, the one that wins first; NoStr otherwise
	Sends    []CommandSends // whether transactions of what it runs are sent
	Scope    []uint32       // the step whose command it is, its row of the DataScopes of the file In; NoIndex for one of a package script or a make target
	In       []StrIx        // the file stating that step, which is not Path where the step uses an action of the repository; NoStr where Scope is NoIndex
}

// CommandRuns are the programs that run the line a command of a package script or a make target stands on: a step, a service, or a stage whose
// build does. One row per command and program, for the first way found, one that is certain before one that is not. A command with none is one no
// program was found to run: a person or a tool may, and no file read says so.
type CommandRuns struct {
	Command []uint32 // the row of Commands
	Path    []StrIx  // the data file stating the program
	Scope   []uint32 // its row of the file's DataScopes
	Perhaps []uint8  // 1: whether the program runs the line is not known: a condition on the way decides it, or a file that may be there
}

// CommandRunPlaces are the lines the way from a program to the line of a command goes through, in that order, without that line itself.
type CommandRunPlaces struct {
	Run  []uint32 // the row of CommandRuns
	Path []StrIx  // the file
	Line []uint32 // the line
}

// CommandSends is whether the transactions made by what a command runs are sent, as far as the command says.
type CommandSends uint8

// Whether a command sends.
const (
	SendsInvalid CommandSends = iota // zero value; never stored
	SendsUnknown                     // the command's tool is none that says it, or a word of the command that is not known may
	SendsNot                         // it runs what it runs and sends nothing
	SendsAll                         // nothing in the command holds a transaction back
)

// Uses are the references by which the steps of workflows, and the jobs calling a workflow of another repository, run code from
// outside: an action, an image, a workflow (§3.20). One row per reference, whatever condition its step has. An action or a workflow of the
// repository itself has a row only where its file is not read, By UsedUnknown; for one that is, what its steps use are rows of the step using it.
type Uses struct {
	In        []StrIx  // the file stating the step
	Scope     []uint32 // the step, or the job calling a workflow: its row of the DataScopes of In
	Path      []StrIx  // the file the reference stands in, which is not In inside an action of the repository
	Line      []uint32 // its line
	Reference []StrIx  // the reference as written
	By        []UsedBy // what it names the code by
}

// UsedBy is what a reference names code from outside by.
type UsedBy uint8

// What a reference names code by.
const (
	UsedInvalid UsedBy = iota // zero value; never stored
	UsedUnknown               // an expression decides what is run, or the repository's own file it names is not read
	UsedCommit                // a full commit
	UsedDigest                // an image's digest
	UsedName                  // anything else: a tag, a branch, a shortened commit, or none
)

// UseSecrets are the secrets a step hands the code it uses itself: by an input, by a variable of its own, or by the inputs and variables of
// the actions of the repository around the reference. What the variables of its job and file hold is in HeldSecrets, once.
type UseSecrets struct {
	Use  []uint32 // the row of Uses
	Name []StrIx  // secrets/NAME; secrets/* for all of them or one an expression chooses; the empty text for a variable that takes the place of an enclosing part's and holds none; NoStr where it is not known: the output of an earlier step or job
	Key  []StrIx  // what it is handed as: with.INPUT, env.VARIABLE, secrets.NAME, or secrets for all by inherit
}

// HeldSecrets are the secrets the variables a workflow's file and its jobs set hold, once per variable: every step of the part has them.
type HeldSecrets struct {
	Path []StrIx  // the workflow's file
	Line []uint32 // where the variable is set
	Key  []StrIx  // env.VARIABLE
	Name []StrIx  // as UseSecrets.Name, but never the empty text
}

// Publishes are what the steps of workflows send out of the repository, one row per command or action sending something (§3.20).
type Publishes struct {
	In          []StrIx       // the file stating the step
	Scope       []uint32      // its row of the file's DataScopes
	Command     []uint32      // the row of Commands doing it; NoIndex for an action, and a command that runs nothing of the repository
	Path        []StrIx       // where the command or the action stands
	Line        []uint32      // its line
	What        []PublishedAs // what is sent
	Place       []StrIx       // where it goes, as written, what the files settle put in; NoStr where it is not known
	PlacePath   []StrIx       // the file stating that; NoStr for the tool's own default, or none
	PlaceLine   []uint32      // its line, 0 for none
	Outsiders   []OutsiderUse // whether somebody without the right to write can have it run with its credential
	Why         []StrIx       // the events, with the condition holding one back, or what fails
	Environment []StrIx       // the environment of the service its job runs in, whose secrets its credentials may be; NoStr for none
	RunsFor     []StrIx       // the events by which an outsider can have it run without the credential, separated by a comma; NoStr for none
}

// PublishedAs is what a publish sends.
type PublishedAs uint8

// What is sent.
const (
	PublishedInvalid  PublishedAs = iota // zero value; never stored
	PublishedPackage                     // a package, to a registry of packages
	PublishedImage                       // an image, to a registry of images
	PublishedRelease                     // a release of a repository, or files of one
	PublishedContract                    // transactions, to a chain
)

// OutsiderUse is whether somebody without the right to write to the repository can have a publish run with its credential.
type OutsiderUse uint8

// Whether an outsider can.
const (
	OutsiderInvalid OutsiderUse = iota // zero value; never stored
	OutsiderUnknown                    // the files do not say: Why names what fails
	OutsiderNo                         // each event needs the right to write, gives a fork no secret, or is held back by a condition
	OutsiderMay                        // an event an outsider can cause reaches it. Whether somebody has to approve is in no file
	OutsiderNone                       // no credential was found, and all it may be taken from was read
)

// PublishCredentials are what a publish may identify itself with.
type PublishCredentials struct {
	Publish []uint32         // the row of Publishes
	Kind    []CredentialKind // what it is
	Name    []StrIx          // secrets/NAME of a Secret and of the Token, the right of an Identity; NoStr for a Text, which is never given
	Path    []StrIx          // where it is handed over, or the variable holding it is set
	Line    []uint32         // its line
}

// CredentialKind is what a credential is.
type CredentialKind uint8

// What a credential is.
const (
	CredentialInvalid  CredentialKind = iota // zero value; never stored
	CredentialSecret                         // a secret of the repository, its organization or the job's environment
	CredentialToken                          // the token of the run
	CredentialIdentity                       // a token saying which run it is, exchanged where it goes
	CredentialText                           // a text of the file
)

// PublishGaps are what is not known of a publish: without one of a kind, no more was found of that, and all it may be stated in was read.
type PublishGaps struct {
	Publish []uint32    // the row of Publishes
	Of      []PublishOf // of what
	Reason  []Reason    // the kind of reason
	Path    []StrIx     // the file it is found in
	Line    []uint32    // the line
	Read    []StrIx     // what is not known there
}

// PublishOf is the part of a publish a gap is of.
type PublishOf uint8

// The parts.
const (
	PublishOfInvalid    PublishOf = iota // zero value; never stored
	PublishOfPlace                       // where it goes
	PublishOfCredential                  // with what
)

// ChainCalls are the calls of tools that open a chain of contracts or talk to one: one row per call, where
// CommandStarts has one for all a script runs. What a row does not say though it could is a row of Open. No row holds a key, nor
// an address with more than its scheme, its host and its port.
type ChainCalls struct {
	Path     []StrIx         // whose call it is, as in Starts: the data file stating the program; NoStr: Scope is a row of Commands
	Scope    []uint32        // its row of the file's DataScopes
	At       []StrIx         // the file the call stands in
	Line     []uint32        // the line
	Does     []ChainDoes     // what it does with the chain
	Address  []StrIx         // where the chain is served, or what names it: scheme, host and port, or a variable; NoStr where the tool runs one within itself
	Chain    []StrIx         // the chain's number
	Fork     []StrIx         // of one it opens: whose state it copies, as Address; NoStr: none, or a row of Open
	Block    []StrIx         // the block copied, NoStr as for Fork: with one and no row of Open, the last there is
	Opened   []uint32        // the row of the call that opened the chain it talks to; NoIndex: none does, or it is not known which
	Place    []ChainPlace    // where the chain is
	Accounts []ChainAccounts // whose the keys are that it opens the chain with, or signs with
}

// ChainGaps are what is not known of the rows of ChainCalls.
type ChainGaps struct {
	Call   []uint32    // the row of ChainCalls
	Of     []ChainFact // which of its facts
	Reason []Reason    // the kind of reason
	At     []StrIx     // the file it is found in
	Line   []uint32    // the line
	Read   []StrIx     // what is not known there
}

// ChainDoes is what a call does with a chain.
type ChainDoes uint8

// What a call does.
const (
	ChainDoesInvalid ChainDoes = iota // zero value; never stored
	ChainDoesUnknown                  // it talks to one, and whether it sends is not known
	ChainDoesServes                   // it opens one, and answers for it
	ChainDoesSends                    // it sends transactions
	ChainDoesHolds                    // no word of the command makes the tool send, by the tool's rule: a dry run, a test on a copy, a question
)

// ChainPlace is where the chain of a call is.
type ChainPlace uint8

// Where a chain is.
const (
	ChainPlaceInvalid     ChainPlace = iota // not known: a row of ChainGaps says why
	ChainPlaceOpened                        // a call before it opened it (ChainCalls.Opened), or it opens it itself
	ChainPlaceThisMachine                   // on the machine the call runs on; who opened it is not known
	ChainPlaceInProcess                     // the tool runs one within itself, for as long as the call takes
	ChainPlaceOutside                       // its address is that of another host
)

// ChainAccounts is whose the keys of a call are.
type ChainAccounts uint8

// Whose keys.
const (
	AccountsInvalid    ChainAccounts = iota // it sends nothing and opens nothing, or a row of ChainGaps says why it is not known
	AccountsPublished                       // on the list of published keys, of the phrase every local chain starts with (internal/localchain)
	AccountsRepository                      // written in the repository, and not on that list
	AccountsPrivate                         // a device, a service or a key store the command names, a secret of the workflow, a key it asks for, or keys made when the chain starts
)

// ChainFact is a fact of a row of ChainCalls.
type ChainFact uint8

// The facts.
const (
	ChainFactInvalid  ChainFact = iota // zero value; never stored
	ChainFactCall                      // that it runs
	ChainFactDoes                      // what it does with the chain
	ChainFactAddress                   // where the chain is served, or what names it
	ChainFactNumber                    // the chain's number
	ChainFactFork                      // whose state is copied
	ChainFactBlock                     // the block copied
	ChainFactPlace                     // where the chain is, and which call opened it
	ChainFactAccounts                  // whose the keys are
)

// ContainerCalls are the calls of docker and compose that build an image, start a container or run a command in one: one row
// per call and container, or name of an image. What a row does not say though it could is a row of Unread.
type ContainerCalls struct {
	Path    []StrIx         // whose call it is, as in Starts: the data file stating the program; NoStr: Scope is a row of Commands
	Scope   []uint32        // its row of the file's DataScopes
	At      []StrIx         // the file the call stands in
	Line    []uint32        // the line
	Does    []ContainerDoes // what it does
	OfFile  []StrIx         // the file of the compose service or the build stage whose program it is; NoStr: an image from outside, or a row of Unread
	OfScope []uint32        // its row of that file's DataScopes
	Image   []StrIx         // the image, as written; NoStr where the service has none
	Name    []StrIx         // the name the container is given, else the service's; NoStr where the tool makes one up
	Runs    []ContainerRuns // which command it runs
	For     []uint32        // the row of the same call whose service needs this one; NoIndex: the call is for it itself
}

// ContainerFiles are the files a call of ContainerCalls reads, of each use in the order they count: a later one over an earlier one.
type ContainerFiles struct {
	Call []uint32           // the row of ContainerCalls
	Path []StrIx            // the file, a path of the checkout, or as written where it is none
	Use  []ContainerFileUse // what it is read for
}

// ContainerSets are the variables a call of ContainerCalls itself gives the program, over those the files state; of a build, its arguments.
type ContainerSets struct {
	Call  []uint32    // the row of ContainerCalls
	Name  []StrIx     // the variable
	Value []StrIx     // its value; NoStr where Is says that none is stored
	Is    []DataValue // ValueLiteral; ValueOpen: a variable decides it; ValueNone: the caller's own is passed on; ValueWithheld: it is a key
}

// ContainerGaps are what is not known of the rows of ContainerCalls.
type ContainerGaps struct {
	Call   []uint32        // the row of ContainerCalls
	Of     []ContainerFact // which of its facts
	Reason []Reason        // the kind of reason
	At     []StrIx         // the file it is found in
	Line   []uint32        // the line
	Read   []StrIx         // what is not known there
}

// ContainerDoes is what a call does with a container or an image.
type ContainerDoes uint8

// What a call does.
const (
	ContainerDoesInvalid ContainerDoes = iota // zero value; never stored
	ContainerDoesUnknown                      // the call is not read
	ContainerDoesBuilds                       // it builds an image, and starts nothing
	ContainerDoesStarts                       // it starts a new container
	ContainerDoesEnters                       // it runs a command in a container that runs
)

// ContainerRuns is which command a container runs.
type ContainerRuns uint8

// Which command.
const (
	ContainerRunsInvalid    ContainerRuns = iota // none: an image is built, or a row of ContainerGaps says why it is not known
	ContainerRunsOwn                             // the one the files state
	ContainerRunsCommand                         // the words of the call, in place of the command: the entrypoint gets them
	ContainerRunsEntrypoint                      // the words of the call, in place of the entrypoint
)

// ContainerFileUse is what a call reads a file for.
type ContainerFileUse uint8

// What a file is read for.
const (
	ContainerFileUseInvalid   ContainerFileUse = iota // zero value; never stored
	ContainerFileUseCompose                           // the services
	ContainerFileUseBuild                             // the steps of the image
	ContainerFileUseVariables                         // variables of the program
	ContainerFileUseInserted                          // values of the variables the files of services name
)

// ContainerFact is a fact of a row of ContainerCalls.
type ContainerFact uint8

// The facts.
const (
	ContainerFactInvalid   ContainerFact = iota // zero value; never stored
	ContainerFactCall                           // that it is made
	ContainerFactDoes                           // what it does
	ContainerFactProgram                        // which service or build stage it is of
	ContainerFactImage                          // the image
	ContainerFactName                           // the name
	ContainerFactRuns                           // the command
	ContainerFactFiles                          // the files read
	ContainerFactVariables                      // the variables given
)

// SettingChanges are the settings commands change in files that programs read after them: a row per setting, in the order they
// are made. What a file holds at a time is its last row then, the one that was the last before (After), and so on.
type SettingChanges struct {
	Path   []StrIx       // whose command it is, as in Starts: the data file stating the program; NoStr: Scope is a row of Commands
	Scope  []uint32      // its row of the file's DataScopes
	At     []StrIx       // the file the command stands in
	Line   []uint32      // the line
	By     []StrIx       // the program that makes the change
	Does   []SettingDoes // what it does
	File   []StrIx       // the file changed, as the commands name it; a path of the checkout where it is one; NoStr: any, for it is not known which
	From   []StrIx       // the file of the checkout it was copied from before any change; NoStr where none is known
	Key    []StrIx       // the setting; members joined by a dot, [n] for an entry of a list; NoStr where Does is SettingDoesUnread
	Part   []SettingPart // how much of the setting's name Key is
	Was    []StrIx       // the value the file has to hold for the change to be made; NoStr: whatever it holds
	Value  []StrIx       // the new value, without the quotes of the file; NoStr where Is says that none is stored
	Is     []DataValue   // ValueLiteral; ValueOpen: a variable, or what the file held, decides it; ValueWithheld: it is a key; ValueNone: Does sets none
	After  []uint32      // the row that was the file's last before; NoIndex for the first
	Branch []uint32      // the row of SettingBranches it stands under; NoIndex: under none
}

// SettingReads are the files changed before that a program reads when it is started: a row per program and file.
type SettingReads struct {
	Path    []StrIx  // whose command starts it, as in SettingChanges
	Scope   []uint32 // its row of the file's DataScopes
	At      []StrIx  // the file the command stands in
	Line    []uint32 // the line
	Program []StrIx  // the program, with its subcommand
	Last    []uint32 // the last change of the file before: a row of SettingChanges, whose File it is
	Branch  []uint32 // as in SettingChanges
}

// SettingBranches are the conditions of the scripts that rows stand under, as a tree: a row holds where all above it do. A change under a branch
// that a start stands under too was made when that start runs.
type SettingBranches struct {
	Up []uint32 // the row it stands under; NoIndex for none
}

// SettingGaps are what is not known of the rows of SettingChanges, and with SettingFactRead of SettingReads.
type SettingGaps struct {
	Row    []uint32      // the row
	Of     []SettingFact // which of its facts
	Reason []Reason      // the kind of reason
	At     []StrIx       // the file it is found in
	Line   []uint32      // the line
	Read   []StrIx       // what is not known there
}

// SettingDoes is what a command does to a setting of a file.
type SettingDoes uint8

// What it does.
const (
	SettingDoesInvalid SettingDoes = iota // zero value; never stored
	SettingDoesSets                       // it gives it a value
	SettingDoesRemoves                    // it takes it away
	SettingDoesUnread                     // it may change any setting of the file: how is not read
)

// SettingPart is how much of a setting's name a command states.
type SettingPart uint8

// How much.
const (
	SettingPartInvalid SettingPart = iota // no setting is named
	SettingPartWhole                      // the path from the top of the file
	SettingPartName                       // the last member: the setting of that name in every section
	SettingPartEnd                        // the end of the last member: every setting that ends so
)

// SettingFact is a fact of a row of SettingChanges or SettingReads.
type SettingFact uint8

// The facts.
const (
	SettingFactInvalid SettingFact = iota // zero value; never stored
	SettingFactChange                     // that it is made
	SettingFactFile                       // which file it is
	SettingFactKey                        // which setting it is
	SettingFactValue                      // the value
	SettingFactRead                       // that the program is started, and reads this file
)

// StartUnfollowed are the commands and the scripts that are not followed at all, and those of images that no other table tells, each once: a chain opened, a container started or a setting
// changed there is in no other table.
type StartUnfollowed struct {
	What []UnfollowedKind // which it is
	At   []StrIx          // the file
	Line []uint32         // the line; 0 for a file as a whole
}

// UnfollowedKind is why something is not followed.
type UnfollowedKind uint8

// The kinds.
const (
	UnfollowedInvalid   UnfollowedKind = iota // zero value; never stored
	UnfollowedProgram                         // a line of which it is not known what program it runs: a variable decides it, or it is not read
	UnfollowedScript                          // a shell script that no command followed runs
	UnfollowedChain                           // a line of an image's build that opens a chain of contracts or talks to one
	UnfollowedContainer                       // a line of an image's build, or of the program run in it, that builds an image or starts or enters a container
	UnfollowedSetting                         // a line of an image's build that changes a setting in a file
)

// TestRuns are the calls of a runner that calls the test functions of packages, one row per call: which functions those are the graph's roles
// say (CallableRole), so none is stored.
type TestRuns struct {
	Start      []uint32 // its row of Starts
	Names      []StrIx  // the pattern the names of tests, fuzz targets and examples fit; NoStr for none, or one that is not known (a gap)
	Skips      []StrIx  // the pattern of those left out, as Names
	Benchmarks []StrIx  // the pattern of the benchmarks run; NoStr: none is
	Tags       []StrIx  // the build tags set, separated by a comma, $ standing for those a variable decides; NoStr for none
	Host       []StrIx  // the build conditions its system, machine and tool chain decide, separated by a comma; with * at the end each that starts so
}

// TestPackages are the packages whose tests a row of TestRuns runs, those with a test file.
type TestPackages struct {
	Run []uint32 // the row of TestRuns
	Dir []StrIx  // the package's directory
}

// StartPlaces are the lines the way from a program's command to its function goes through, in that order.
type StartPlaces struct {
	Start []uint32 // the row of Starts
	Path  []StrIx  // the file
	Line  []uint32 // the line
}

// StartGaps are why a program's functions are not known, or not for certain.
type StartGaps struct {
	Path   []StrIx  // the data file stating the program; NoStr: Scope is a row of Commands
	Scope  []uint32 // its row of the file's DataScopes
	Reason []Reason // the kind of reason
	At     []StrIx  // the file it is found in
	Line   []uint32 // the line
	Read   []StrIx  // what is not known there
}

// StartBuilds are the builds that made the programs started: a row for each function started that is of a
// program some command built from a module's sources, by a rule that says with which configuration.
type StartBuilds struct {
	Start   []uint32 // the row of Starts
	Path    []StrIx  // the file stating the command
	Line    []uint32 // its line
	Module  []uint32 // row of the manifest's Modules: the module whose program it is
	Root    []uint32 // row of Modules: the root whose configurations the build uses
	Profile []StrIx  // the configuration (BuildSettings.Profile, PackageBuilds.Profile)
	Set     []uint32 // the set of FeatureSets it was built with; NoIndex where that is not known, and StartBuildGaps says why, or the tool has no features
	Changed []uint8  // 1: the command, or what is set for it, says more of the settings than the configuration: what the module's rows state may not hold
}

// FeatureSets are what programs are built from, worked out from FeatureLinks and what the command names: per set a row
// for each repository module the program takes in, or that runs while it is built, and one for each of its features that is on or may be, for the
// whole command. Programs with equal rows share a set. Rows are sorted by all their columns.
type FeatureSets struct {
	Set     []uint32 // which, from 0 on
	Module  []uint32 // row of the manifest's Modules: a repository module
	Host    []uint8  // 1: as built to run during the build, 0: into the program
	Feature []StrIx  // a feature of it; NoStr of the row that says the module is there
	Open    []uint8  // 1: it may be on, or built: the machine the build is for decides, or code that is not in the checkout
}

// StartBuildGaps are why a build may be another than its row says.
type StartBuildGaps struct {
	Build  []uint32 // the row of StartBuilds
	Reason []Reason // why it is not known
	At     []StrIx  // the file it is found in
	Line   []uint32 // the line
	Read   []StrIx  // what is not known there
}
