package query

import (
	"context"
	"slices"
	"sync/atomic"
	"time"
)

// Written is a written query to run: either a written query of the tree by its
// Name ("origins", "routes", …) or a user's query as Text in the notation (a find or a follow), never both. Starts
// are the handles of the nodes it runs from (empty: the query's own start predicate; a find takes none); TestCode
// reads test code too. In are the earlier answers the query's in predicates name, by the
// names it gives them: each must be named by the query and of the generation read (a written query of the tree
// names none). MembersOnly states the answer is read only for its groups' members (MembersIndex.Of): a follow
// grouping its starts by cohort then answers its groups over the nodes those members read — its starts and the nodes
// where its breaks and frontier stand, with the edges between them, and no node says which starts reach it — not its paths (a walk from every test of a
// repository reaches millions of nodes the members never show). Its query, groups, breaks, frontier and completeness
// are the whole answer's, so the members of each group are too; any other query answers whole. GroupsOnly states that it is read
// for the groups alone: which starts each cohort has, or which nodes each nearest trajectory. The answer then holds these nodes and
// those where its breaks and frontier stand, no edge but a group's to its members, and no node says which starts reach it. Its query,
// groups, breaks, frontier and completeness are the whole answer's; any query of another kind answers whole. EndsOnly states with it that
// of a nearest trajectory only its start and its end are read: its group then has no members. Flow is what an
// origins or reach question is asked for (Flow): its sinks, or the whole answer; a question of any other ask takes
// none. CompleteOnly states the answer is read for its completeness alone (whether every test's calls are known):
// Run answers a plain find or follow with its query, its breaks at their nodes and its completeness, all the whole
// answer's, and none of its starts, paths, results or frontier.
type Written struct {
	Name         string
	Text         []byte
	Starts       []string
	TestCode     bool
	In           map[string]*Section
	MembersOnly  bool
	GroupsOnly   bool
	EndsOnly     bool
	Flow         Flow
	CompleteOnly bool
	// EachStart: the answer is read start by start alone, by the per-start in predicates of a later question from the same
	// starts. Asked from two starts or more, what one of them reaches cannot be told from one answer of them all: the ways
	// of two starts that pass one node are one from there on, and its starts are listed by their ids. Run then checks the
	// question and asks nothing: its answer holds the question alone (Query.Each) and is not complete, and the later
	// question asks it from each start as that start is decided. From one start Run answers as without it
	EachStart bool
	// Routes: the answer keeps how the question came to each result and each break (Section.Routes). Run of a follow
	// only. A claim is then not decided, nor its trajectories grouped, and a results-only question answers with its
	// paths: the answer is the plain follow's
	Routes bool
	// NearestWay: of a claim that some path holds, the answer is read for its verdict and one way alone. Of the ends the
	// question looks for it then takes the one the fewest steps from the start, of those equally near the first by name,
	// and by place where names are equal: the same one on every run. The answer holds the nodes of that way, and is not
	// complete, for nothing behind the end is followed. Where the way goes on from a gap, or no end is found, it is the
	// answer without this. Run of a follow from one start only, whose calls and returns need not match
	NearestWay bool
}

// Reader is the one way into a held generation: every consumer reads through it. The held-graph
// engine implements it (memgraph.NewReader).
type Reader interface {
	// Run decodes and checks the written query and runs it on the whole held generation, answering one Section.
	Run(ctx context.Context, w Written) (*Section, error)
	// From continues an answer of the written query w from one of its frontier handles: the first
	// answer and its continuations together equal the uncut answer. The handle names its query by name and the
	// hash of its text (and of its In answers), so w must be that query again, with the same In answers (the reader
	// keeps no state); it runs from the handle's node, reading the code the first answer read, so w gives no starts
	// and no code choice.
	From(ctx context.Context, w Written, frontier string) (*Section, error)
	// FromOn is From for an answer of w run on an earlier answer (On): the handle names that answer by its hash
	// (AnswerHash), and the continuation runs on it again, so the first answer and its continuations together equal
	// the uncut answer on it. From refuses such a handle.
	FromOn(ctx context.Context, earlier *Section, w Written, frontier string) (*Section, error)
	// On runs the written query w on an earlier answer: over the held graph restricted to that
	// answer's nodes and edges, so it returns only nodes and edges of the answer. Its starts must be nodes of the
	// answer (none: every node of it the query's start predicate holds on).
	On(ctx context.Context, earlier *Section, w Written) (*Section, error)
	// Group groups the nodes of an earlier answer by the key g names (an aggregate is a Section): the
	// earlier answer with one group node per key value, each carrying its key, its member count and its rank in
	// g's order, with member edges to the nodes it groups and a keyed-by edge to the key's held node
	// where it has one. Its result are the group nodes, in rank order. It is complete only when the earlier answer
	// is and every member's key is known.
	Group(ctx context.Context, earlier *Section, g GroupSpec) (*Section, error)

	// The stored primitives, which need no traversal.

	// Aggregate is aggregate(unit summaries): the stored per-unit table a names, read as stored (AggregateSpec).
	Aggregate(ctx context.Context, a AggregateSpec) (*Section, error)

	// File is file(path): the file table's rows for the repository-relative path and the callables declared in
	// the file.
	File(ctx context.Context, path string) (*FileAnswer, error)
	// Get is get(handles): each node placed, with its held attributes, in the order asked.
	Get(ctx context.Context, handles []string) ([]Node, error)
	// Neighbours is neighbours(handles, families, direction): one hop of each stored edge of the named families
	// (none named: every family) at each node, Forward in the stored direction, Backward against it.
	Neighbours(ctx context.Context, handles, families []string, dir Direction) (*Section, error)
	// Select is select(kind | label): every node of the kind, or every value carrying the label, as a find.
	Select(ctx context.Context, s Selection) (*Section, error)
	// At is at(path:line): the innermost callable whose span holds the line and the ops whose site starts on it, in
	// the file at the repository-relative path. A line no callable spans answers an empty, complete Section.
	At(ctx context.Context, path string, line uint32) (*Section, error)
	// Inside is inside(callable): the values and blocks the callable the handle names owns (neighbours over owns,
	// forward), each with its line and column where its op has a site, and its index in the callable.
	Inside(ctx context.Context, handle string) (*Section, error)
	// Kept is what build made for key, and the bytes it holds, once for as long as the generation is held: an answer about
	// the whole generation that many documents read. It is read-only, and build gives the same whoever asks; an error is
	// kept for nobody.
	Kept(key string, build func() (any, int64, error)) (any, error)
	// Schema is what a written query may name: the node kinds and the edge families.
	Schema() Schema
	// Failures are the generation's failed units: every run unit that failed alone, in the order the
	// generation stores them. A generation with none answers an empty list.
	Failures(ctx context.Context) ([]FailedUnit, error)
	// ConfigEnds are the configuration ends of origins answer s, an answer of one start: per result and member path
	// it is reached by, the field the start's value is read from and its variable, with every value the variable may
	// take (ConfigEnd).
	ConfigEnds(ctx context.Context, s *Section) ([]ConfigEnd, error)
	// InputKeys are, for each end of origins answer s, an answer of one start, the names the start's value was taken out of it by: the
	// parameter of a request, a header, a field of a body, those of several reads joined by a dot; "" for the whole of it, and "?" in the
	// place of a name that is computed.
	InputKeys(ctx context.Context, s *Section) (map[string][]string, error)
	// WritesByName are the writes on objects of which it is not known what they are, by the name that they set; PossibleWriters those of them that
	// may change the store's field of handle h.
	WritesByName(ctx context.Context) (map[string][]uint32, error)
	PossibleWriters(ctx context.Context, h string, byName map[string][]uint32) (*PossibleWriters, error)
	// SisterTables are the groups of tables of nearly the same form of which one is read with a condition that another's reads don't have.
	SisterTables(ctx context.Context) (*SisterTablesAnswer, error)
	// SchemaUnread are the statements of the schema's sources that were not read: a table or a view they make may be missing.
	SchemaUnread(ctx context.Context) ([]SchemaUnread, error)
	// ChangeablePointers are the pointers in stored rows that code comes to through pointers of other tables, in files whose path begins with in
	// ("": all), with who changes them.
	ChangeablePointers(ctx context.Context, in string) (*ChangeablePointersAnswer, error)
	// TwoKeys are the objects of one kind that the code of one route looks up twice, by different names of the request, in files whose path
	// begins with in ("": all).
	TwoKeys(ctx context.Context, in string) (*TwoKeysAnswer, error)
	// StandsBehind are the types of the program that may stand behind the library interface a call goes through, by the call's handle; none for
	// a call of another kind.
	StandsBehind(ctx context.Context, call string) ([]StandsBehind, error)
	// Entries are the generation's stored entry rows, one each, in the order the generation stores
	// them: by path (a row with none first), method and unit.
	Entries(ctx context.Context) ([]Entry, error)
	// Programs are the programs the configuration data files of the repository run, with what they state of how each is
	// run.
	Programs(ctx context.Context) (*Programs, error)
	// CallSummaries are what the library summaries stored at each call the handles name state of when it returns and when it
	// runs what it is handed; a call without one has no entry. In a generation whose library summaries are
	// absent, a call of a library's function has one per function that says so (CallSummary.Absent), and tells nothing. It
	// reads stored rows and decides nothing, and no other answer has them.
	CallSummaries(ctx context.Context, handles []string) (map[string][]*CallSummary, error)
	// InheritedFunctions are the functions of held libraries that code outside can call on the repository's types, one per type
	// and function, in the order of the types; with conditions, what each one's summary
	// states too, which is read for no other question. It reads stored rows and decides nothing: of which types they are not all,
	// UnseenMembers says. In a generation whose library summaries are absent there are none, which is not that the types have
	// none (SummariesAbsent).
	InheritedFunctions(ctx context.Context, conditions bool) ([]InheritedFunction, error)
	// StorageLayout is where the type handle names keeps its state variables, inherited ones included, in layout order; nil for a type that
	// states none (one that holds no state, or of a language without slots).
	StorageLayout(ctx context.Context, handle string) (*StorageLayout, error)
	// SummariesAbsent is why the generation's library summaries are absent, as stored where their run failed at publication;
	// "" where they are not: CallSummaries and InheritedFunctions then tell what the summaries state.
	SummariesAbsent(ctx context.Context) (string, error)
	// Deployments are the contracts the repository's records of deployments state.
	Deployments(ctx context.Context) (*Deployments, error)
	// Builds are what the repository modules' configurations state of how their code is compiled and tested, one per
	// module and configuration.
	Builds(ctx context.Context) (*Builds, error)
	// Dependencies are the modules the repository's modules take code from, as their manifests and lock files state them.
	Dependencies(ctx context.Context) (*Dependencies, error)
	// PackageFiles are the scripts of the repository's packages, and the settings of their package managers that are stored. named says which files
	// may state such settings: of those the index does not say that they were read to their end (PackageFiles.Partly).
	PackageFiles(ctx context.Context, named ManagerFiles) (*PackageFiles, error)
	// FileSettings are the keys the configuration data files under path prefix in state, but for how a program is run and what a record of a
	// deployment says, which Programs and Deployments answer.
	FileSettings(ctx context.Context, in string) (*FileSettings, error)
	// OverflowBuilds are the builds of the package the code of the node handle names is in, each with whether an integer
	// overflow in that code panics. None: no build decides it (the code of a language that has no such
	// setting), or, where recorded is false, the generation was made before the index recorded it.
	OverflowBuilds(ctx context.Context, handle string) (builds []OverflowBuild, recorded bool, err error)
	// CompiledIn are the programs of the repository that a known command builds and a file starts, each with whether the function handle
	// names is compiled into it; gaps are why that is not all.
	CompiledIn(ctx context.Context, handle string) (rows []CompiledIn, gaps []StartGap, err error)
	// ProgramAddresses are the programs that run on a chain by an address they state themselves, each with the addresses the
	// repository's lists give it by cluster.
	ProgramAddresses(ctx context.Context) (*ProgramAddresses, error)
	// UnseenMembers are the repository's types that code outside uses as a whole and that have members from bases that
	// are no code of its own (UnseenMembers).
	UnseenMembers(ctx context.Context) ([]UnseenMembers, error)
	// ClaimsRecorded reports whether the generation records what the assertion calls of code in language (an op's attribute)
	// claim: one made before that language's claims were known has none, which says nothing of its tests.
	ClaimsRecorded(language string) bool
	// CopiesUnnamed counts the copies of a library's files whose functions the generation keys by their path without saying
	// what the library publishes them as (AttrCalleePublished): a call of one is not found by the library's name. 0 for a
	// generation that records the names, and for one that holds no two copies of a file.
	CopiesUnnamed() int64
	// WaitsRecorded reports whether the generation records how long its calls wait: one made before the
	// index did has no limit of any call, which says nothing of the calls.
	WaitsRecorded() bool
	// SyncsRecorded reports whether the generation records which calls sync a file, and flush a buffer.
	SyncsRecorded() bool
	// LoopsRecorded reports whether the generation records which blocks each loop holds: one made before the index did
	// has no loop to list, which says nothing of its code.
	LoopsRecorded() bool
	// PatternFlagsRecorded reports whether the generation has the flags that a pattern written in Ruby says behind it (/a/i): one
	// made before the index read them has the pattern without, as if it said none.
	PatternFlagsRecorded() bool
	// ChecksRecorded reports whether the generation records the field reads its tests make: one made before the index
	// did has no such read to list, which says nothing of what its tests read.
	ChecksRecorded() bool
	// DefUseReasons are, per edge of edges (edges of an answer of this reader), the stored reason of the definition
	// and use row it is (a DefUseReason name: Exact, PointerReceiver, …), "" for an edge of another family.
	DefUseReasons(ctx context.Context, edges []Edge) ([]string, error)
	// Definitions are what the value at each handle is taken from: of an operation that reads a local, the operations and joins that
	// may have given it its value; of a join or a Merge operation, one per way by which control comes, in their stored order; of a block, the
	// joins at its start. A handle of a function whose derived facts are absent has no entry. It reads stored rows and decides nothing.
	Definitions(ctx context.Context, handles []string) (map[string][]Definition, error)
	// Returned are, for each block of blocks that returns, what gives its results, one operation per result in their order. A
	// block that control leaves in another way has no entry.
	Returned(ctx context.Context, blocks []string) (map[string][]Definition, error)
}

// Sharer is a Reader that gives a view whose questions share their sub-query tabulations (memgraph.SubShare): a
// sub-query's facts do not depend on the question asking it, so each is expanded once for every question the view
// asks, and every answer is the one the Reader gives. A view may be asked by several askers at once (the detectors
// sharing it). Each tabulation is charged, as it grows, to the unit meter the context of the question growing it
// carries (capacity.WithMeter), until the view is collected; nothing when that context carries none.
type Sharer interface {
	Shared(ctx context.Context) Reader
}

// TurnWait counts how long an asker's questions waited for a tabulation another asker's question held (memgraph
// viewshare.go), read from the asker's clock (the index reads none of its own): how long sharing a view made it wait.
type TurnWait struct {
	Now    func() time.Time
	waited atomic.Int64
}

// Add adds d waited.
func (w *TurnWait) Add(d time.Duration) { w.waited.Add(int64(d)) }

// Waited is how long the asker's questions waited.
func (w *TurnWait) Waited() time.Duration { return time.Duration(w.waited.Load()) }

type turnWaitKey struct{}

// WithTurnWait is ctx carrying w: the questions asked under it through a shared view add their waits to it.
func WithTurnWait(ctx context.Context, w *TurnWait) context.Context {
	return context.WithValue(ctx, turnWaitKey{}, w)
}

// TurnWaitOf is the count ctx carries (WithTurnWait); nil when none.
func TurnWaitOf(ctx context.Context) *TurnWait {
	w, _ := ctx.Value(turnWaitKey{}).(*TurnWait)
	return w
}

// UnseenMembers is a type (its handle Type, declared at Path and Line, in a file of class Class) and what code outside
// can call on it that it has from bases that are no code of the repository's own; Unit is the unit that declares it. NotRecorded: the generation
// was made before the index recorded it, so Members are the bases alone (Name ""): whether the type has any member of them is not known.
type UnseenMembers struct {
	Type, Name, Path, Unit, Class, Language string
	Line                                    uint32
	Members                                 []UnseenMember
	NotRecorded                             bool
}

// UnseenMember is one member by its signature Name, declared by Base of Package, and why it is not in the repository's
// own code (Reason). Held: the graph holds it, in a library's copy in the checkout (class Vendored). Name "" is a base that was not found: which members the type has from it is not known.
type UnseenMember struct {
	Name, Base, Package, Reason string
	// Library is the library that holds the base, at its commit, where the checkout left it unfetched ("" for none known).
	Library string
	Held    bool
}

// ConfigEnd is the configuration an origins answer's end gives its start's value, along one member path from the
// start: Field, the field declaration whose value it is (empty where it is the end's value itself, a variable a key
// read names), Key the environment variable it is read from (the field's tag key after its enclosing fields'
// prefixes), and Values every value the variable may take, each with where it is stated: never one picked. Unknown
// says why the member or the variable is not known (Key and Values then empty); DefaultsOpen that the generation did
// not record the field's default. Absent are the configuration data files whose entries could not be read (their unit
// failed): a value they set is missing from Values, so the values are complete only with none.
type ConfigEnd struct {
	End   string `json:"end"`
	Field string `json:"field,omitempty"`
	Key   string `json:"key,omitempty"`
	// Flag is the name of the command-line flag the end defines or reads by its name; Key and Values are then empty
	// (a flag is no environment variable, and its default is an origin of its own). Unknown then says what else the
	// value may come from.
	Flag string `json:"flag,omitempty"`
	// FlagByArgument: the end reads a flag whose name is not written at the call; it is the value of its argument 0.
	FlagByArgument bool           `json:"flagByArgument,omitempty"`
	Unknown        string         `json:"unknown,omitempty"`
	DefaultsOpen   bool           `json:"defaultsOpen,omitempty"`
	Values         []ConfigValue  `json:"values"`
	Absent         []ConfigAbsent `json:"absent,omitempty"`
}

// ConfigAbsent is a configuration data file whose entries could not be read, its path and why its unit failed; or, with a
// Line, the one line of it that states nothing the tool it is for can read.
type ConfigAbsent struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
	Line   uint32 `json:"line,omitempty"`
}

// OutOfScope are the configuration files one entry of the run's scope calls not code, in path order: nothing of them was read.
type OutOfScope struct {
	Entry string // the entry's pattern (".github/")
	Paths []string
}

// ConfigSource is where a configuration value is stated.
type ConfigSource string

// Configuration value sources.
const (
	ConfigDefault  ConfigSource = "Default"  // the field's default tag (envDefault): the value when the variable is not set
	ConfigDataFile ConfigSource = "DataFile" // a configuration data file of the repository: a .env file, a compose service, a Kubernetes container or ConfigMap, a CI workflow
)

// ConfigValue is one value a configuration variable may take: its source; the value, Literal when it is the value
// exactly (a data file's interpolated or unevaluated text is not; an entry passing the variable from outside has
// none); and, for a data file, the file, line and scope (a compose service) stating it.
type ConfigValue struct {
	Source  ConfigSource `json:"source"`
	Value   string       `json:"value,omitempty"`
	Literal bool         `json:"literal,omitempty"`
	// Withheld: the file states a value its document kind does not have stored (a Kubernetes Secret, an environment file); Value is empty
	Withheld bool   `json:"withheld,omitempty"`
	Path     string `json:"path,omitempty"`
	Line     uint32 `json:"line,omitempty"`
	Scope    string `json:"scope,omitempty"`
}

// Dependencies are what the repository's modules take from others. Unread are the manifests that could not be read: what they require is in no
// row. NotRecorded: the generation has no module of the repository.
type Dependencies struct {
	Rows        []Dependency
	Unread      []ConfigAbsent
	NotRecorded bool
}

// Dependency is a module that a module of the repository (Module, its Manifest) takes code from: its name, the version chosen ("" where Open
// says why it is not known) and what the manifest asks for. As is the name the manifest gives it where that is another. Stated, Replaced
// and Locked are the lines that ask for it, that put another in its place, and that choose the version, "" for none.
type Dependency struct {
	Module, Manifest                                    string
	Ecosystem, Name, Version, Location, Integrity       string
	As, Requested, Form, Revision, Source, Registry     string
	Groups                                              []string
	GroupName, Relation, Stated, Replaced, Locked, Open string
}

// ManagerFiles are the names of the files package managers read settings from, and of the manifests of packages that state some beside their
// requirements: patterns (path.Match) of a base name, or of a directory and a base name.
type ManagerFiles struct {
	Files, Manifests []string
	Later            []LaterSettings
}

// LaterSettings is a row of the catalogue's settings an older index does not hold (internal/catalog/shell, LaterSetting).
type LaterSettings struct {
	File, Kinds string
	Since       int
}

// UnreadSettings are settings an index is too old to hold (LaterSettings.Kinds), and the files it has that may state some, by path.
type UnreadSettings struct {
	Kinds string
	Paths []string
}

// PackageFiles are what the files of package managers state: the scripts of the packages, and settings by name and place. Partly are the files
// of package managers and of the tools beside them of which the index does not say that they were read to their end, whether it has a setting of them
// or none: they may state others.
type PackageFiles struct {
	Scripts  []PackageScript
	Settings []ManagerSetting
	Partly   []string
	// Unread are the settings the index is too old to hold: the rows of the others stand. ScriptsUnread is why it has no scripts, "" where it holds them.
	Unread        []UnreadSettings
	ScriptsUnread string
}

// PackageScript is a command a package's manifest names, as written: what of it is a secret is not told here (gql leaves it out).
type PackageScript struct {
	Module, Name, Text, Path string
	Line                     uint32
}

// ManagerSetting is a setting of a package manager. Its value is not here: it may be a credential.
type ManagerSetting struct {
	Name, Path string
	Line       uint32
}

// FileSettings are the keys files state. Absent are the files and lines that could not be read, OutOfScope the files the run was told
// not to read. NotLines are the files asked for whose lines no reader of configuration files reads: a manifest or a build file, which the
// code's own language reads, a format that has none, or code.
type FileSettings struct {
	Rows       []FileSetting
	Absent     []ConfigAbsent
	OutOfScope []OutOfScope
	NotLines   []string
}

// FileSetting is a key a line states: the key a tool sees, what the line says of it (Is: a model.KeyRole), its value, and the names the
// value refers to. Variable says that the key is a variable of a program's environment.
type FileSetting struct {
	ConfigValue
	Key, Is  string
	Refers   []string
	Variable bool
	Example  *bool // the file is an example of one that is provided elsewhere; nil: it was stored before the index recorded that
}

// Entry is one stored entry row: something the outside world enters the repository's code by. Kind and Basis are the
// names of its model.EntryKind and model.Basis without their prefixes. Concurrent is whether several activations may
// run at once (model.EntryRuns), nil where nothing states it. Path and Line are
// where it is: the registration's line, else the declaration of the function stating it, else of its handler, else
// the file alone (Line 0). Handler is the function entered, nil where the row names none or one the repository does
// not declare. Method is a route's ("" for no route), Key its path or a registration's key (Keyed: it is a constant).
// Exact: one registration and one handler; Open is the reason's name of a row that is open ("" for an exact row
// and for a closed set of handlers). Test: the function stating it is test code.
type Entry struct {
	Kind, Basis  string
	Concurrent   *bool
	Path         string
	Line         uint32
	Handler      *Node
	Method, Key  string
	Keyed, Exact bool
	Open         string
	Test         bool
}

// Programs are what the configuration data files of a generation run, by place. Absent are the files that could not be
// read (their unit failed): what they run is missing.
type Programs struct {
	Rows   []Program
	Absent []ConfigAbsent
	// OutOfScope are the configuration files the run was told not to read: what they run is missing too.
	OutOfScope []OutOfScope
	// NotRecorded: a configuration file was stored before the index recorded how programs are run: what it runs is not
	// known
	NotRecorded bool
	// StepsNotRecorded: a workflow's file was stored before the index recorded what starts its steps, on which condition
	// and with which rights
	StepsNotRecorded bool
	// Commands are the commands of package scripts and make targets, by place; CommandsUnread is why the generation does not have them, "" when it
	// does, RunUnread why it has those alone that none of the programs was found to run.
	Commands       []StartedCommand
	CommandsUnread string
	RunUnread      string
	// CallsUnread is why it is not known what the commands do beside starting functions (chains, containers, settings), "" when it is.
	CallsUnread string
	// BuildsUnread is why it is not known which command built the programs whose functions are started (ProgramStart.Build), "" when it is.
	BuildsUnread string
	// Unnamed are the lines of which it is not known what program they run, Unrun the shell scripts no command followed
	// runs: what they start, open and change is in no row.
	Unnamed, Unrun []StartAside
	// ImageChains, ImageContainers and ImageSettings are the lines of images (a RUN of a build) that talk to a chain, that build images or start
	// containers, and that change settings: no row tells what they do. So are those of which make runs a command that does it for what it prints.
	ImageChains, ImageContainers, ImageSettings []StartAside
	// PrintsUnread is why it is not known whether make runs such commands for what they print, "" when it is.
	PrintsUnread string
}

// Unstarted are the commands none of the programs was found to run. What one does that a program runs is told of the program: a list of what all of
// them do takes these.
func (p *Programs) Unstarted() []StartedCommand {
	return slices.DeleteFunc(slices.Clone(p.Commands), func(c StartedCommand) bool { return len(c.RunBy) > 0 })
}

// CommandRun is a program that runs a command: by its file and its scope there (Program), and the lines from it to the command's. Perhaps: whether
// it does is not known, as a condition on the way decides it.
type CommandRun struct {
	Path    string
	Scope   uint32
	Through []string
	Perhaps bool
}

// StartAside is a line, or with Line 0 a file, that is not followed.
type StartAside struct {
	Path string
	Line uint32
}

// StartedCommand is a command of a workflow's step, or one of a package's script or a make target that no program was found to
// run, that runs something of the repository, or may: its text as written, where it stands, the functions it starts, as a Program's. Network
// is the network it names for its transactions, as written; where it names none and its tool takes one, Settings are those
// that decide it, the one that wins first. Sends is whether the transactions are sent (model.CommandSends).
type StartedCommand struct {
	Text, Path, Network, Sends string
	Line                       uint32
	Settings                   []string
	Starts                     []ProgramStart
	Tests                      []TestRun
	StartGaps                  []StartGap
	Chains                     []ChainCall
	Containers                 []ContainerCall   // the images it builds and the containers it starts; a step\'s are its commands\'
	SettingChanges             []SettingChange   // the settings it changes in files
	RunsWith                   []ProgramSettings // the programs it starts, by the changed files they read
	RunBy                      []CommandRun      // the programs that run it; of a step's own command, the step
}

// ChainCall is a call of a tool that opens a chain of contracts or talks to one (model.ChainCalls), at Path and Line: what is not said of it
// is "", with a row of Gaps where it is not known. Opened is where the call stands that opened the chain it talks to.
type ChainCall struct {
	Path                                                       string
	Line                                                       uint32
	Does, Address, Chain, Fork, Block, Where, Accounts, Opened string
	Gaps                                                       []ChainGap
}

// ChainGap is why the fact Of (model.ChainFact) of a call is not known.
type ChainGap struct {
	Of string
	StartGap
}

// ContainerCall is a call of docker or compose that builds an image, starts a container or runs a command in one (model.ContainerCalls), at
// Path and Line: what is not said of it is "", with a row of Gaps where it is not known. Of is the service or the build stage whose program
// it is, Declared where that is stated ("" for an image from outside); For the name of the container whose service needs it.
type ContainerCall struct {
	Path                                       string
	Line                                       uint32
	Does, Of, Declared, Image, Name, Runs, For string
	Files                                      []ContainerFile
	Sets                                       []ContainerSet
	Gaps                                       []ContainerGap
}

// ContainerFile is a file a call reads, and what for (model.ContainerFileUse).
type ContainerFile struct{ Path, Use string }

// ContainerSet is a variable a call gives the program, or the build: Is says what Value is (model.DataValue), "" where none is stored.
type ContainerSet struct{ Name, Value, Is string }

// ContainerGap is why the fact Of (model.ContainerFact) of a call is not known.
type ContainerGap struct {
	Of string
	StartGap
}

// SettingChange is a setting a command changes in a file (model.SettingChanges), at Path and Line. Was is nil where the change is made whatever
// the file held.
type SettingChange struct {
	Path                                       string
	Line                                       uint32
	By, Does, File, From, Key, Part, Value, Is string
	Was                                        *string
	Gaps                                       []SettingGap
}

// ProgramSettings are the settings of File that commands changed before the command at Path and Line starts Program, which reads it: the last
// change of each, and, where that may not have been made, the ones before it.
type ProgramSettings struct {
	Path          string
	Line          uint32
	Program, File string
	Settings      []SettingChange
	Gaps          []SettingGap
}

// SettingGap is why the fact Of (model.SettingFact) of a change or a start is not known.
type SettingGap struct {
	Of string
	StartGap
}

// Builds are what the configurations of the repository's modules state of how they are built, by module and
// configuration. NotRecorded: no module of the generation has any (its languages' build files are not read, or it was
// made before the index read them): how it is built is not known.
type Builds struct {
	Rows        []Build
	NotRecorded bool
}

// Build is one configuration (a profile) of a module's build file: what the files state for it. The command line and
// the environment may say otherwise.
type Build struct {
	Module, Manifest, Profile string
	Settings                  []BuildSetting
	Files                     []CompiledFile
}

// BuildSetting is one setting: Value as the tool reads it, Default when no file states it (Path then is of the setting it is derived from, if any), Further the additional set
// of settings stating it ("" for the main one), and Open why it is not known ("" when it is).
// AlteredBy: the row has no value but names a key, stated there and not modelled, that changes what the value of the
// setting's other row means ("" of every other row).
type BuildSetting struct {
	Setting, Value, Further, Path, Open, AlteredBy string
	Default                                        bool
	Line                                           uint32
}

// OverflowBuild is one build of some code: Profile of the workspace in directory Workspace, Host where the code runs during
// that build. Checks: an integer overflow panics, by the setting at Path and Line (none: Default, the tool's own).
// Open: why that is not known ("" when it is). Elsewhere: the row is no build but a place that changes the setting of
// the row of the same workspace, profile and side for some commands.
type OverflowBuild struct {
	Workspace, Profile, Path, Open   string
	Line                             uint32
	Host, Checks, Default, Elsewhere bool
}

// ProgramAddresses are the programs, by name and package. Absent and Unread: the lists that could not be read. NotRecorded: the
// generation was made before the index recorded them.
type ProgramAddresses struct {
	Rows        []ProgramAddress
	Absent      []ConfigAbsent
	Unread      []StartGap
	NotRecorded bool
}

// ProgramAddress is one program: its name, the directory of the package that makes it ("" where no package of the repository of that name
// was read), what its code declares, what the lists state, and how its code is built for a chain: whether integer overflow
// panics (Build; nil where that is not known).
type ProgramAddress struct {
	Program, Package string
	Declared         []DeclaredAddress
	Listed           []ListedAddress
	Build            *OverflowBuild
	Key              *DeployKey // nil for a program no list's tool deploys
	Gaps             []StartGap
}

// DeployKey is the key file whose address a deploy with the list's tool puts the program at. Held: the checkout has a file there. Gap says that
// the address is not known: a key is never read.
type DeployKey struct {
	File string
	Held bool
	Gap  StartGap
}

// DeclaredAddress is an address the program's code states of itself, in a build where condition When holds ("" for every build).
// Read is what is not known of it, with Address then empty.
type DeclaredAddress struct{ Address, When, Place, Read, InDefault string }

// ListedAddress is the address a list gives the program on a cluster, and whether the code declares it: Agrees is AddressSame,
// AddressSameWhen (only in a build where When holds), AddressDiffers or AddressNotKnown, Read then saying what is not known.
// InDefault, of AddressSameWhen, is whether When holds in a build that names no feature (model.InBuild).
type ListedAddress struct{ Cluster, Address, Place, Agrees, When, Read, InDefault string }

// The values of ListedAddress.Agrees.
const (
	AddressSame     = "Same"
	AddressSameWhen = "SameWhen"
	AddressDiffers  = "Differs"
	AddressNotKnown = "NotKnown"
)

// CompiledFile is a file the configuration compiles: with which additional set of settings ("" for the main one),
// which version of the compiler ("" when the files do not fix one) and for which machine version ("" when no file
// states one). Open: why that is not certain ("" when it is).
type CompiledFile struct {
	Path, Further, Compiler, Target, Open string
}

// Program is one innermost part of a deployment that something is run in: its name after the parts enclosing it
// (api/web), the kind of part (Container, Service, Stage, Job, Object), the named deployment object it belongs to
// ("" for none), where it is written, and what is stated of how it is run, the enclosing parts' properties first. Final
// is false for a build stage that is not the image's last: it runs only where a deployment names it.
type Program struct {
	Name, Part, Object, Path string
	Line                     uint32
	Final                    bool
	Properties               []RunProperty
	Followed                 bool // it is of a kind whose commands are followed to what they start
	// Env are the variables the files set for it, those of the parts enclosing it first and without the ones an inner part
	// sets too; EnvGaps are what else gives it variables, of which these files do not say which.
	Env     []ProgramVariable
	EnvGaps []StartGap
	Scope   uint32 // its row among the parts its file declares: with Path, what names it
	// Starts are the functions its command starts, StartGaps why they are not known, or not for certain: with none,
	// they are all it may start
	Starts    []ProgramStart
	StartGaps []StartGap
	// Tests are the test functions it has a runner call, by the command that does
	Tests []TestRun
	// Commands are, of a workflow's step, those of its commands that run something of the repository, or may: what they start
	// is in Starts and StartGaps too
	Commands []StartedCommand
	// Uses are, of a workflow's step or a job calling a workflow, the references by which it runs code from outside the repository; UseGaps
	// are those of which it is not known what they run, UsesUnread why none is known. CallsWorkflow: it is a job that calls one: nothing but its inputs and secrets is
	// handed on, and what the jobs of one of the repository run and send out is its own too.
	Uses          []Use
	UseGaps       []StartGap
	UsesUnread    string
	CallsWorkflow bool
	// PropertiesUnread is why Properties has none of some kinds that the file may state, "" where it has all.
	PropertiesUnread string
	// Publishes are what a workflow's step sends out of the repository; UsesUnread says why none is known, too.
	Publishes      []Publish
	Chains         []ChainCall       // the chains its command opens and talks to; a step's are its commands'
	Containers     []ContainerCall   // the images it builds and the containers it starts; a step\'s are its commands\'
	SettingChanges []SettingChange   // the settings it changes in files
	RunsWith       []ProgramSettings // the programs it starts, by the changed files they read
}

// Publish is something a step sends out of the repository: what (model.PublishedAs), the line At doing it, with the text of the command where it
// runs something of the repository, and the Place it goes to, "" where that is not known, as the line PlaceAt states it ("" for the tool's own default).
// Outsiders is a model.OutsiderUse, "" where it has no credential, with Why, and RunsFor the events by which an outsider has it run without
// one. Environment is that of the job.
type Publish struct {
	What, At, Command, Place, PlaceAt string
	PlaceGaps                         []StartGap
	Credentials                       []Credential
	CredentialGaps                    []StartGap
	Environment, Outsiders, Why       string
	RunsFor                           []string
}

// Credential is what a publish may identify itself with (model.CredentialKind), its name, "" for a text, and where it is handed over or set.
type Credential struct{ Kind, Name, At string }

// Use is a reference to code from outside, as written, where it stands and what it names the code by (model.UsedBy). Secrets are those it
// is handed, by the step first, then by the variables of the parts around it; SecretGaps are what is handed on and may hold one.
type Use struct {
	Reference, By, Path string
	Line                uint32
	Secrets             []HandedSecret
	SecretGaps          []StartGap
}

// HandedSecret is one secret code from outside is handed, by name (secrets/NAME; secrets/* for all, or one an expression chooses), and what it is handed as (with.token). By is the variable of an enclosing part that hands it, nil for the step itself.
type HandedSecret struct {
	Name, Key string
	By        *ProgramVariable
}

// ProgramVariable is one variable a program runs with: its value (Stated: there is one; Literal: exactly it), what the value
// refers to (a variable, or an object's key: secrets/NAME), and the place and the scope setting it.
type ProgramVariable struct {
	Name, Value     string
	Stated, Literal bool
	Refers          []string
	Path            string
	Line            uint32
	Scope           string
}

// ProgramStart is one function a program starts, with the lines the way from its command goes through (path:line).
// Build is the build that made the program, nil where the function is of none a rule says the build of.
type ProgramStart struct {
	Function Node
	Through  []string
	Build    *ProgramBuild
}

// ProgramBuild is the build that made a program: the command (path:line), the directories of the workspace and the package,
// and whether integer overflow in that package's code panics in it (Overflow, as OverflowBuilds has it; nil where the
// configuration has no row, or something the command is given may change what the row says). Gaps are why the build may be
// another.
type ProgramBuild struct {
	Place, Workspace, Package, Profile string
	Overflow                           *OverflowBuild
	// Features are those on in the package, and MayFeatures those that may be; FeaturesKnown false: they are not known, and Gaps say why.
	Features, MayFeatures []string
	FeaturesKnown         bool
	Gaps                  []StartGap
}

// CompiledIn is whether a function is compiled into one program that a known command builds and a file starts: InBuild (model.InBuild), and
// why where it is not In (Read). When is the condition it stands under, "" for none.
type CompiledIn struct {
	Program             Node // the function the program starts with
	Build               *ProgramBuild
	InBuild, When, Read string
}

// TestRun is a call of a runner that calls the test functions of packages: their directories, the patterns that choose the functions and
// the build tags it is given ("" for none), those functions, and the lines the way to it goes through.
type TestRun struct {
	Packages, Tags, Through  []string
	Names, Skips, Benchmarks string
	Functions                []*Node
}

// StartGap is why a program's functions are not known, or not for certain: the reason's name, where ("" for the whole
// generation) and what is not known there.
type StartGap struct{ Reason, Place, Read string }

// RunProperty is one property of how a program is run: which (a model.KeyRole of a run without its Run: Copies), the key
// as written (command[0]; the part named, for After), its value (Stated: there is one; Literal: exactly it; Default: the
// files state none, and it is what the tool documents for that), the variables the value refers to, and the place and
// the scope stating it.
type RunProperty struct {
	Property, Key, Value     string
	Stated, Literal, Default bool
	Refers                   []string
	Path                     string
	Line                     uint32
	Scope                    string
}

// Deployments are the contracts that a tool's records in the checkout say were put on a chain, by chain and time. Each is
// what its record says, as of when it was written: what a chain holds now, and what else it holds, no record says. Absent
// are the files that could not be read.
type Deployments struct {
	Rows       []Deployment
	Absent     []ConfigAbsent
	OutOfScope []OutOfScope // the configuration files the run was told not to read, which may be records
	Unread     []StartGap   // the records in a file that was read, which could not be
	// NotRecorded: the generation was made before the index read such records
	NotRecorded bool
}

// What a record says of whether the transaction that made a contract was carried out.
const (
	DeploymentSucceeded   = "Succeeded"   // its receipt says so
	DeploymentReverted    = "Reverted"    // the transaction was undone: there is no contract
	DeploymentUnconfirmed = "Unconfirmed" // the record has no receipt of it: it may not have been sent
	DeploymentStated      = "Stated"      // the tool lists the contract and keeps no receipts
)

// Of which commit the checkout's files are, against the one a record names.
const (
	SourceOfRecordedCommit = "RecordedCommit" // the same
	SourceOfOtherCommit    = "OtherCommit"    // another: a file may have changed between them
	SourceOfUnknownCommit  = "UnknownCommit"  // the record names none, or the checkout's is not known
)

// Deployment is one contract a record states: the chain's id, the contract's name as recorded ("" for none) and its
// account, the arguments of its constructor (none where the record states none), the account that sent the transaction
// and its hash, the source commit of the run and when the record was last written. A resumed run writes it later than
// the commit it names.
type Deployment struct {
	Chain, Contract, Address, Outcome string
	Listed                            string // where the record lists it and what it calls it there: proxies uups
	Arguments                         []DeployedArgument
	Sender, Transaction, Commit       string
	SavedAt                           time.Time
	Script                            string   // the name of the script's file, as the record's path gives it
	Scripts                           []string // the files of the checkout it may be: one is certain
	Places                            []string // where it is stated (path:line): each copy of the record
	// Declaration is the contract's in this checkout, where the script's files declare one of the name whose constructor
	// takes the arguments; nil otherwise, with why in Gaps.
	Declaration *Node
	// Candidates are the contracts of the checkout it may be where several fit: none is picked.
	Candidates []Node
	// SourceOf says of which commit the checkout's files are, against Commit (SourceOfRecordedCommit, …).
	SourceOf string
	Changes  []DeployedChange
	Gaps     []StartGap
}

// DeployedArgument is an argument of a constructor as the tool wrote it, with the parameter's name and type where the
// contract's declaration is known.
type DeployedArgument struct{ Value, Name, Type string }

// DeployedChange is what an event of a recorded transaction says of an account: the value became its Owner, its proxy's
// Admin or Implementation, or was given (Grant) or taken (Revoke) Role. Value and Role are "" where the event does not
// say them. Index is the event's in its block, SavedAt when the record was last written.
type DeployedChange struct {
	Change, Value, Role, Transaction, Index string
	SavedAt                                 time.Time
	Places                                  []string
}

// FailedUnit is one run unit that failed alone: its step, class and reason, the run unit's name, what happened, and
// what its failure leaves absent — the checkout paths of the files whose facts it would have published, and the
// handles of the published units whose portions it leaves absent. One naming neither is a unit of the generation
// as a whole.
type FailedUnit struct {
	Step    string   `json:"step"`
	Class   string   `json:"class"`
	Reason  string   `json:"reason"`
	Unit    string   `json:"unit"`
	Message string   `json:"message"`
	Files   []string `json:"files"`
	Units   []string `json:"units"`
	// DataOnly: every file it stands for is a data format's, as the generation records, so it holds no function. False
	// also where the generation does not record which formats are data.
	DataOnly bool `json:"dataOnly"`
}

// FileAnswer is file(path)'s answer: the file's rows (one per build unit owning it) and its callables, each a
// placed node with its handle. Breaks are the absent facts of the units owning it (a unit failed alone, or the file
// was indexed but no unit of it published): Complete only with none.
type FileAnswer struct {
	Rows      []FileRow `json:"rows"`
	Callables []Node    `json:"callables"`
	Breaks    []Break   `json:"breaks"`
	Complete  bool      `json:"complete"`
}

// Selection is what select names: a node kind ("value", "callable", "block", …, as the notation names kinds), a
// value label (a model label name), or both (a label is carried by values only), narrowed by name predicates
// (every one must hold; a node they decide carries basis "name").
type Selection struct {
	Kind  string
	Label string
	Names []NameMatch
}

// NameMatch is a name predicate as the notation's "name" field writes it: the held name it reads (Of: decl, field,
// callable, local, callee or path), how it matches (Match: exact, prefix, substring or regex — Go RE2), the text,
// and whether case is folded.
type NameMatch struct {
	Of    string `json:"of"`
	Match string `json:"match"`
	Text  string `json:"text"`
	Fold  bool   `json:"fold,omitempty"`
}

// StorageLayout is where a type keeps its variables: Base, the first slot where one is declared, and Rows. Why, where it is not "", is why
// not all of it is known.
type StorageLayout struct {
	Base, Why string
	Rows      []StoragePlace
}

// StoragePlace is one variable's place: its slot, 32 bytes in hex, and the byte in it at which it starts, from the low end.
type StoragePlace struct {
	Variable, Slot string
	Offset         int
	Transient      bool // the storage that is cleared when the transaction ends
}
