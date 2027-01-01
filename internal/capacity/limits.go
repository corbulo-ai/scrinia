package capacity

import (
	"encoding/binary"
	"fmt"
	"maps"
	"sort"
)

// LimitID names one limit.
type LimitID uint8

// Limits of the index.
const (
	LimitInvalid                   LimitID = iota // zero value
	ConstraintWork                                // work units of one file's build-constraint satisfiability search
	MinClaim                                      // the smallest memory claim a run accepts
	ResolveBytesPerSourceByte                     // measured resident bytes per source byte of a package type-check
	ResolveMemory                                 // bytes of claim that concurrent resolve units may hold together
	DiscoverMemory                                // bytes of claim that files being read and hashed may hold together
	UnitWidth                                     // units of one step running at once
	SystemicShare                                 // percent of a step's units failing for one reason that makes a run systemic
	SystemicMin                                   // fewest failures of one reason that can make a run systemic
	ReportSlowest                                 // slowest units the run report's text names per step
	ReportFailures                                // failed units the run report's text names per step
	ReportUnresolvedModules                       // unresolved modules listed by call sites in the run report
	PartBytes                                     // size ceiling of one stored part of a build unit
	MaxOpsPerCallable                             // ops one callable body may have before its translation fails as a defect
	MaxDeriveWork                                 // work units one function group's derivation may charge
	NoReturnWork                                  // work units one build unit's never-returns solve may charge
	LinkShardRows                                 // link rows of one links blob (a shard of a part's outgoing or incoming rows)
	AcrossWork                                    // work units one function group of derive across may charge before it is stored Absent as an index defect
	QuestionMemory                                // bytes of claim that concurrent units of value questions (the census) may hold together
	SyntaxTreeBytesPerSourceByte                  // measured C-heap bytes per source byte of a tree-sitter parse at its peak
	HeldMemory                                    // bytes of claim held generations may keep on the heap
	HeldBytesPerPartByte                          // measured heap bytes a held generation keeps per byte of its units' parts
	ReachBytesPerFact                             // measured live heap bytes the reach run holds per call-layer node it records
	ReachBytesPerMember                           // measured live heap bytes the reach run holds per member of who calls a function value
	TabulationBytesPerFact                        // heap bytes a tabulation's fact table holds per fact
	AcrossBytesPerWork                            // measured live heap bytes of a derive across group per work unit it charges
	AcrossReadWork                                // work units one derive across pass over rows (planning, a part's reading, the catalogue) may charge
	ParamClassWork                                // work units one unit's parameters may charge in link's parameter-classes step
	SummaryBytesPerSourceByte                     // measured live heap bytes a library summary unit holds per source byte of its root package
	SimilarityBytesPerFragmentByte                // measured live heap bytes a similarity unit holds per byte of the file fragments it reads
	KeySetBytesPerSet                             // measured live heap bytes the below run's key-set interning holds per distinct set
	KeySetBytesPerMember                          // measured live heap bytes the below run's key-set interning holds per member of a set
	RelationBytesPerFact                          // heap bytes a relation's tabulation's fact table holds per fact
	RouterUsesWork                                // steps the wiring run may take to follow where the routers of a generation go
	RoutesWork                                    // steps the routes question may take
	WrapsWork                                     // steps the wiring run may take to work out what runs in front of the routes

	lastLimit = WrapsWork // the last limit: the report's table iterates up to it
)

// Role is what a limit is for: a limit exists only to partition, to schedule, or as a fuse.
type Role uint8

// Roles.
const (
	RoleInvalid       Role = iota // zero value
	RolePartitioning              // a fixed bound that splits work or storage into parts; part of the keys of the steps that read it
	RoleScheduling                // derived from the claim or width, or a measured per-item cost: speed and memory only
	RoleFuse                      // sized far above anything measured against a runaway defect; a trip is a defect of that unit
	RoleConfiguration             // a bound on configuration values, checked at load
	RoleReport                    // affects only the exit class or the report's presentation
)

// Measurement is one entry of the checked-in measurement list behind a limit's value.
type Measurement struct {
	Repository, Commit string // what was measured (Commit empty: not recorded with the measurement)
	Observed           int64  // the largest value measured
	Unit               string // the unit that reached it
}

// Limit is one entry of the registry.
type Limit struct {
	ID         LimitID       // which limit
	Name       string        // its name in the report
	Role       Role          // what it is for
	Bounds     string        // what it bounds
	Prevents   string        // the real problem it prevents
	Derivation string        // how the value is derived, as text
	Measured   []Measurement // the measurements behind the value
	Value      int64         // effective value for this run
}

// backend is the repository the existing measurements were taken on.
const backend = "this repository's backend"

// fixed are the limits whose value does not depend on the run.
var fixed = map[LimitID]Limit{
	ConstraintWork: {Name: "ConstraintWork", Role: RoleFuse, Value: 1 << 24,
		Prevents: "a runaway constraint evaluation (a crafted constraint whose search is exponential in its tags)",
		Bounds: "work units of one file's build-constraint satisfiability search (one per assignment examined and per " +
			"expression node evaluated); a file reaching it is recorded in no configuration, reason the fuse, a defect of the index",
		Derivation: "fixed: far above the search of the shapes real constraints use: a conjunction of n tags, or a tag " +
			"with n negated alternatives, costs under 4·n² units (the language package's TestConstraintCostGrowth), 16,384 at n = 64"},
	MinClaim: {Name: "MinClaim", Role: RoleConfiguration, Value: 256 << 20,
		Prevents: "starting with a claim too small to schedule one unit",
		Bounds:   "smallest memory claim accepted", Derivation: "fixed: the small-claim property tests run at it"},
	SyntaxTreeBytesPerSourceByte: {Name: "SyntaxTreeBytesPerSourceByte", Role: RoleScheduling, Value: 256,
		Prevents: "wrong admission estimates of units that parse with tree-sitter",
		Bounds:   "C-heap bytes per source byte a file's tree-sitter parse holds at its peak (the parser's working set and the tree)",
		Derivation: "measured 21–34 bytes per source byte at the peak of the files over 4 KiB of five repositories and up to " +
			"195 on minified-dense code (one token per byte or two), with 30% headroom over the densest; a file adds a fixed " +
			"parser overhead of about 12 KiB, not charged (a measured scheduling input: real runs report it, no test pins it)"},
	ResolveBytesPerSourceByte: {Name: "ResolveBytesPerSourceByte", Role: RoleScheduling, Value: 80,
		Prevents: "wrong admission estimates of resolve units",
		Bounds:   "resident bytes per source byte while a package is type-checked and translated",
		Derivation: "measured 44.4 live heap bytes per source byte for a parsed and type-checked package with full " +
			"type information plus 26.5 for its translation's encoded fragments and parts (70.9; a measured scheduling " +
			"input: real runs report it, no test pins it)"},
	SystemicShare: {Name: "SystemicShare", Role: RoleReport, Value: 25, Prevents: "a run failing for one reason reported as unit failures",
		Bounds: "percent of a step's units (planned, or settled when more settled than were planned: sub-units) failing " +
			"for one reason that makes the run systemic (exit 4)", Derivation: "fixed"},
	SystemicMin: {Name: "SystemicMin", Role: RoleReport, Value: 8, Prevents: "a handful of failures reported as systemic",
		Bounds: "fewest failures of one reason that can make the run systemic", Derivation: "fixed"},
	ReportSlowest: {Name: "ReportSlowest", Role: RoleReport, Value: 5, Prevents: "an unreadable report",
		Bounds: "slowest units the report's text names per step (report.json names every unit that ran, with its time)", Derivation: "fixed"},
	ReportFailures: {Name: "ReportFailures", Role: RoleReport, Value: 10, Prevents: "an unreadable report",
		Bounds: "failed and unresolved library units the report's text names per step (report.json names every one)", Derivation: "fixed"},
	PartBytes: {Name: "PartBytes", Role: RolePartitioning, Value: 4 << 20,
		Prevents:   "parts too large to fetch or map, and a one-function edit rewriting a large blob",
		Measured:   []Measurement{{Repository: backend, Observed: 13_800_000, Unit: "a one-function edit at 8 MiB parts (bytes written)"}},
		Bounds:     "bytes of one stored part: a part closes before a file that would take it past this; a larger file is a part alone",
		Derivation: "fixed: an edit rewrites its part and the part's derived, links and directory blobs; at 8 MiB a one-function edit wrote 13.8 MB (body 8.3 + derived 2.1 alone), over the 12 MB target, so 4 MiB"},
	MaxOpsPerCallable: {Name: "MaxOpsPerCallable", Role: RoleFuse, Value: 4 << 20,
		Prevents: "a runaway translation of one body",
		Measured: []Measurement{{Repository: "the toolchain's command tree", Observed: 191_079, Unit: "largest callable (ops)"},
			{Repository: backend, Observed: 62_826, Unit: "largest callable (ops)"}},
		Bounds: "ops of one callable body; a body reaching it is a defect of the index: its function's sub-unit fails " +
			"(internal, Budget) and the function and its closures are stored Absent (one not-modeled record over the whole body, no partial ops)",
		Derivation: "fixed: 22× the largest callable measured (191,079 ops in the toolchain's command tree; 62,826 in this " +
			"repository's backend)"},
	MaxDeriveWork: {Name: "MaxDeriveWork", Role: RoleFuse, Value: 16 * (4 << 20),
		Prevents:   "a runaway local derivation",
		Measured:   []Measurement{{Repository: backend, Observed: 2_368_103, Unit: "largest function group (work units)"}},
		Bounds:     "work units of one function group's derivation; a group reaching it stores an absent record (reason Budget) for every body",
		Derivation: "fixed: 16 work units per op × MaxOpsPerCallable, so any body under the op limit derives at 2.2× the measured mean of 7.2 units per op; 28× the largest group measured (2,368,103 units in this repository's backend)"},
	NoReturnWork: {Name: "NoReturnWork", Role: RoleFuse, Value: 16 * (4 << 20),
		Prevents: "a runaway never-returns pass",
		Bounds: "work units of one build unit's never-returns solve (one per callable visit plus its blocks); a unit " +
			"reaching it fails as a defect of the index and its callers' calls into it have an unknown status",
		Derivation: "fixed: the derive work fuse's value until the acceptance run measures the largest unit's solve; a visit " +
			"costs at most a group's derivation of the same body"},
	LinkShardRows: {Name: "LinkShardRows", Role: RolePartitioning, Value: 1 << 14,
		Prevents: "one huge links blob: a unit's rows past it are split into shards, never dropped",
		Measured: []Measurement{{Repository: backend, Observed: 336_544, Unit: "largest unit (outgoing link rows)"}},
		Bounds: "link rows of one links blob: a part's sorted outgoing rows, and its incoming rows into one target unit, " +
			"are written as contiguous shards of at most this many rows; every row is stored and every shard is read",
		Derivation: "fixed: one encoded shard stays at or below PartBytes (4 MiB). From the row layout a row is 33 bytes of " +
			"columns (kind 1, two refs of 12, aux 4, provenance 3, reason 1) and at most two new key rows (64), two new unit " +
			"rows (34) and two name rows (34) of its shard: 165 bytes, and 256 with an allowance of 91 bytes for the interned " +
			"names; ⌊4 MiB / 256⌋ = 16,384, a power of two. A fixture-scale encoding measures 33 bytes per row (keys and " +
			"names shared by rows; e2e TestLinkShardBytesPerRow fails above 256). The largest unit measured (336,544 rows) splits into 21 shards"},
	AcrossWork: {Name: "AcrossWork", Role: RoleFuse, Value: 1 << 35,
		Prevents: "a runaway derivation of memory hops in one derive across function group",
		Measured: []Measurement{
			{Repository: "a repository holding a tree-sitter grammar (a vendored tree-sitter grammar's generated src/parser.c)", Observed: 512_740_198,
				Unit: "largest function group (work units: parser.c's init group, 3,867,604 ops)"},
			{Repository: "ClickHouse", Observed: 62_946_057,
				Unit: "largest function group (work units: the generated top-level-domain lookup table's isValid; the largest of 229 stored run reports)"}},
		Bounds: "work units one function group of derive across may charge (an op evaluation, a set-union node, a " +
			"placement step); nothing iterates over other functions. A group reaching it is a defect of the index on " +
			"that group alone: its bodies' across facts are stored Absent (reason Budget), counted in the coverage and " +
			"reported as a fuse trip, never a failure. The group's memory is charged to the step as it works " +
			"(AcrossBytesPerWork); a group larger than the claim runs alone, over the claim",
		Derivation: "fixed: 2^35, 67× the largest group measured (512,740,198 units, a generated tree-sitter parser.c's " +
			"init group); never derived from the claim, so a group's facts are the same at any claim"},
	AcrossBytesPerWork: {Name: "AcrossBytesPerWork", Role: RoleScheduling, Value: 19,
		Prevents: "a derive across group holding more of the claim than its charge on the step's ledger states",
		Bounds:   "live heap bytes a derive across function group holds per work unit it charges",
		Measured: []Measurement{
			{Repository: "a repository holding a tree-sitter grammar (a vendored tree-sitter grammar's generated src/parser.c)", Observed: 14,
				Unit: "live heap per across work unit with the call-set pass over every write (6,850 MiB over 512,740,198 units of parser.c's init group, 3,867,604 ops)"},
			{Repository: "a repository holding a tree-sitter grammar (a vendored tree-sitter grammar's generated src/parser.c)", Observed: 5,
				Unit: "live heap per across work unit of a body with no call, its exit map alone (1,964 MiB over 454,181,243 units of the same group)"}},
		Derivation: "measured: the largest live heap of the across step (collector trace) over the work its largest group " +
			"charged, on a generated tree-sitter parser.c whose init group is nearly all the step: 14.0 bytes per unit " +
			"when the call-set pass builds a map at every write, which a body with a call still does, and 4.5 since a " +
			"body with no call builds its exit map alone; the larger with 30% headroom. A group's work grows linearly " +
			"with its ops (e2e TestAcrossTableCostGrowth: 4.0× the work for 4× the table rows, 111 units per op), so " +
			"the bytes per unit hold across body sizes"},
	AcrossReadWork: {Name: "AcrossReadWork", Role: RoleFuse, Value: 1 << 28,
		Prevents: "a runaway pass of derive across over rows",
		Bounds: "work units one derive across pass over rows may charge: the step's planning, a part's reading of its " +
			"link shards, catalogue lookups and entries, a reused part's lookup check, the catalogue's reading into the " +
			"library; each is linear in the rows it reads. A pass reaching it is a defect of the index: the part (or the " +
			"step) fails",
		Derivation: "2^28 until the acceptance run measures the largest pass over the standard library and this " +
			"backend; then 64× that"},
	ParamClassWork: {Name: "ParamClassWork", Role: RoleFuse, Value: 1 << 26,
		Prevents: "a runaway fixpoint of link's parameter classes (link.ParamStep) in one unit",
		Measured: []Measurement{{Repository: backend, Observed: 336_544,
			Unit: "largest unit (link rows; a caller site a parameter's expansion visits is one argument row)"}},
		Bounds: "work units one unit's parameters may charge in the parameter-classes step: one per caller site visited " +
			"while a parameter is expanded and one per parameter it takes from while it settles (reading the portions and " +
			"the call layer is linear in the stored rows and charges nothing). A unit reaching it is a defect of the index " +
			"on that unit alone, reported as a fuse trip and named in the coverage: every parameter of it is open (work " +
			"fuse of its unit), and a parameter of another unit only when it takes from one of them",
		Derivation: "fixed: 64× the most work one unit can charge, from its per-item cost: at most 2 work units per caller " +
			"site visited (one visit, one parameter taken from when the site passes one on; 1.25 measured on a generated " +
			"relay chain, e2e TestParamClassWork_perCallerSite fails above 2) × the largest unit's link rows measured " +
			"(336,544 in this repository's backend, LinkShardRows: a visited caller site is one argument row), 43,077,632, " +
			"rounded up to a power of two. Measured on one repository; a run reports its unit charging most (the Written " +
			"line \"parameter classes work of the unit charging most\") for the second"},
	RouterUsesWork: {Name: "RouterUsesWork", Role: RoleFuse, Value: 1 << 25,
		Prevents: "a graph held back by one question of its publication: where a router goes in a program whose types hold each other in circles",
		Measured: []Measurement{
			{Repository: "Sei", Observed: 3_354_735, Unit: "the wiring run whole (its steps), the most of the generations at hand"},
			{Repository: "dYdX", Observed: 497_333, Unit: "the wiring run whole (its steps)"}},
		Bounds: "edges and set members the wiring run's router uses may read (memgraph run.scanSteps). Past it no router's uses are " +
			"stated: whether it is mounted anywhere else is open, reason Budget, for each of them. The routes, their handlers and " +
			"the mounts their own answers name are not touched",
		Derivation: "fixed: 10× the most measured (3,354,735 steps of the whole wiring run on Sei), rounded to a power of two. It counts " +
			"work and never time or memory, so a generation is the same on every machine and at any claim"},
	RoutesWork: {Name: "RoutesWork", Role: RoleFuse, Value: 1 << 20,
		Prevents: "a list of routes that never comes, where the program's types hold each other in circles (RouterUsesWork)",
		Measured: []Measurement{
			{Repository: "Sei", Observed: 3_270, Unit: "the routes question (its steps, from 115 registrations), the most of thirteen generations"},
			{Repository: "Grafana", Observed: 736, Unit: "the routes question (its steps, from 51 registrations)"}},
		Bounds: "edges and set members the routes question may read (memgraph run.scanSteps). Past it the routes found stand, and " +
			"each registration it started from has a break, reason Budget: the answer is never complete",
		Derivation: "fixed: 320× the most measured (3,270 steps on Sei), and seconds of a reader's time"},
	WrapsWork: {Name: "WrapsWork", Role: RoleFuse, Value: 1 << 28,
		Prevents: "a graph that is never published, where what runs in front of its routes calls a large part of the program",
		Measured: []Measurement{
			{Repository: "LiteLLM", Observed: 2_310_665, Unit: "the middleware chains (Stats.WrapWork), the most of six projects"},
			{Repository: "Swiss Post e-voting", Observed: 26_373, Unit: "the middleware chains of 89 routes (Stats.WrapWork), its libraries read"},
			{Repository: "coder", Observed: 150, Unit: "the middleware chains (Stats.WrapWork)"}},
		Bounds: "steps the wiring run's middleware chains may take (memgraph Stats.WrapWork). Past it the chain of each route not yet " +
			"worked out is open, with no row, and says why. The routes, their handlers and their mounts are not touched",
		Derivation: "fixed: 100× the most measured, rounded up to a power of two, and seconds of work: a search that follows every way ends " +
			"there. It counts work and never time, so a generation is the " +
			"same on every machine"},
	HeldBytesPerPartByte: {Name: "HeldBytesPerPartByte", Role: RoleScheduling, Value: 10,
		Prevents: "a publication run charging the whole claim whatever the generation's size, so a small repository's charges " +
			"stand far above its use, or charging its held generation at twice what it holds, so a unit's measured growth " +
			"beside it stops at its budget while the process holds far less",
		Bounds: "heap bytes a generation held whole for the publication's runs (below, reach, wiring, similarity, network, sync, " +
			"persist) keeps per byte of its units' parts; the library-call and advisory runs read a part of what it holds and are charged it as a bound",
		Measured: []Measurement{
			{Repository: "pgx", Observed: 7, Unit: "held heap per part byte: 190 MB over 27.0 MB (7.03)"},
			{Repository: "Polygon", Observed: 7, Unit: "held heap per part byte: 4.90 GB over 711 MB (6.89)"},
			{Repository: "Sentry", Observed: 7, Unit: "held heap per part byte: 14.1 GB over 2.17 GB (6.51)"},
			{Repository: "a mid-size project", Observed: 6, Unit: "held heap per part byte: 8.83 GB over 1.46 GB (6.06)"},
			{Repository: "a large project of contracts and a node", Observed: 6, Unit: "held heap per part byte: 3.72 GB over 632 MB (5.89)"},
			{Repository: "300 public repositories", Observed: 9, Unit: "largest held heap per part byte, the process's own heap included"}},
		Derivation: "measured: index-build -persist-record -measure-memory, the live heap the publication load joined with its " +
			"reach and below records added (after a collection, over the process's heap before the load with its written " +
			"queries decoded: the worker's, not the generation's), per byte of its units' parts: 5.89 to 7.03 over the five " +
			"generations above, 7.03 the most (pgx), with 30% headroom: 10, above the earlier corpus measurement's 9.03 too " +
			"(which counted the process's own heap in a small generation's). Before, 12 (9.03 with 30% headroom) charged " +
			"the large project's held generation 7.58 GB for the 3.72 GB it holds"},
	TabulationBytesPerFact: {Name: "TabulationBytesPerFact", Role: RoleScheduling, Value: 412,
		Prevents: "the sub-query tabulations a publication run's questions share held beside the run's charge, unseen by admission",
		Bounds: "heap bytes a tabulation's fact table holds per fact (memgraph subLog: its key in the ids map, its record, its " +
			"component's answer, its edges until answered); what the facts hold beside it is charged by its shape " +
			"(memgraph heldBesideFacts: the sets their answers own, the answers given, the run's tables of made edges and decisions)",
		Measured: []Measurement{
			{Repository: "a large project of contracts and a node", Observed: 327,
				Unit: "live heap per fact of the sync run's shared tabulations' fact tables and answers (subLog ids and facts, subLog.component's subAns), heap profile at its most live: 2.43 GB over 7.43M facts"},
			{Repository: "Polygon", Observed: 281,
				Unit: "the same, 267 MB over 0.95M facts"},
			{Repository: "a large project", Observed: 423,
				Unit: "live heap per fact of the sync run's shared callee-values tabulation whole (its tables and named sets among it)"}},
		Derivation: "layout (go1.25 amd64): a fact's entry in the ids map, 28-byte slots at the most 16/7 slots per entry " +
			"after a table doubles, 66 bytes; its 136-byte subFact in the facts slice at the most 1.25 times its length, 170; " +
			"its component's 152-byte subAns at a 160-byte size class, at most one per fact; its out edges until its answer is " +
			"known, 16: 412, the most it holds, against 281 to 327 measured on Polygon and the large project. Before, a " +
			"per-fact 550 measured whole on a large project's callee-values (423 with 30% headroom) held the tables and named sets " +
			"too, which do not follow the facts: 0.58 of the live heap of the large project's sync run, whose answers' " +
			"named sets alone held 2.4 GB"},
	RelationBytesPerFact: {Name: "RelationBytesPerFact", Role: RoleScheduling, Value: 412,
		Prevents: "a relation's tabulation held beside its unit's charge, unseen by admission",
		Bounds: "heap bytes a relation's tabulation (memgraph.Relation, one partition) holds per fact in its fact table: what " +
			"its facts hold beside it, the rows' log, the sets its answers own and its run's tables, is charged by its shape " +
			"(memgraph tabTables, relLogBytes), and the rows it holds before they spill (memgraph rowSink)",
		Measured: []Measurement{
			{Repository: "a large project of contracts and a node, before the change", Observed: 1166,
				Unit: "live heap per fact of the sync run's chan-origins partitions whole (820 over all of them)"},
			{Repository: "a generated module (e2e sharedCalleeSource, n=1500)", Observed: 1871,
				Unit: "live heap per fact of one partition of the callee-values relation whole, its rows left out"}},
		Derivation: "layout: a relation's fact table is a sub-query tabulation's (TabulationBytesPerFact, 412 the most a fact " +
			"holds). Before, one per-fact 2,432 (1,871 on callee-values with 30% headroom) held its rows' log, named sets and " +
			"tables too, which no per-fact number fits: chan-origins measured 820 to 1,166, callee-values 1,871"},
	ReachBytesPerFact: {Name: "ReachBytesPerFact", Role: RoleScheduling, Value: 7,
		Prevents: "a reach run whose per-node record and reach from entries pass its charge unseen, or a charge far above " +
			"them (a per-part-byte estimate under-charged zstd by a quarter and over-charged a chain of function values 19 " +
			"times over)",
		Bounds: "live heap bytes the reach run holds above its held generation per call-layer node it records (its " +
			"per-node columns and the reach from entries' marks), charged as they are made",
		Measured: []Measurement{{Repository: "a generated module (e2e funcValueChain, n=600, k=80: 602 nodes, 1,800 creation-call members)", Observed: 5,
			Unit: "live heap per call-layer node while the reach run reads the value-flow record and reaches from entries (6,888 bytes with its members at ReachBytesPerMember's measured 2.3 taken out)"}},
		Derivation: "measured: the reach run reads who calls each function value from the value-flow record and keeps no " +
			"composition of its own; per call-layer node it holds its record columns (reached, complete, escapes, why, " +
			"indirect) and the reach from entries' marks: 4.7 bytes per node solved from the chain (602 nodes, 6,888 bytes " +
			"live) and the fan (1,801 nodes, 2.05 MB live) with ReachBytesPerMember's members, with 30% headroom: 7"},
	ReachBytesPerMember: {Name: "ReachBytesPerMember", Role: RoleScheduling, Value: 5,
		Prevents: "a reach run whose creation-call members pass its charge unseen",
		Bounds: "live heap bytes the reach run holds above its held generation per member of who calls each function value " +
			"as it reads the value-flow record: per (creation, call) pair, per (call, callable) pair, per escaping or " +
			"library-invoked creation",
		Measured: []Measurement{
			{Repository: "a generated module (e2e funcValueFan, m=1500, k=900: 2.70M members)", Observed: 3,
				Unit: "live heap per member (7.11 MB)"},
			{Repository: "a generated module (e2e funcValueFan, m=150, k=9000: 2.70M members, 9,000 creations of 150 calls each)", Observed: 4,
				Unit: "live heap per member (10.27 MB: a map entry per creation beside its slice)"}},
		Derivation: "measured: the live heap of the reach run's read of the value-flow record (its value calls phase) over " +
			"its held generation on two fans of function values handed down relays, one with many calls per creation " +
			"(2.63 bytes per member) and one with many creations per call (3.80): the larger, with 30% headroom: 5. The " +
			"e2e test TestReachRun_chargeIsItsLiveHeap holds the run's charge within 0.9 to 2.5 times its live heap on both"},
	SummaryBytesPerSourceByte: {Name: "SummaryBytesPerSourceByte", Role: RoleScheduling, Value: 58,
		Prevents: "library summary units admitted at no cost, so the run's width of them hold memory admission never saw",
		Bounds:   "live heap bytes a library summary unit holds per byte of its root package's held source",
		Derivation: "measured as ResolveBytesPerSourceByte's type-check part: a summary unit loads its root package parsed " +
			"and type-checked with its bodies and full type information (the imports' declarations only, shared by the run), " +
			"which holds 44.4 live heap bytes per source byte (ResolveBytesPerSourceByte), with 30% headroom: 58. The " +
			"summary pass runs only in an index run (a stored generation never re-runs it), so no profile of the pass " +
			"itself measures it yet; a run's \"library summaries units charged bytes\" line states what it charged"},
	KeySetBytesPerSet: {Name: "KeySetBytesPerSet", Role: RoleScheduling, Value: 90,
		Prevents: "the below run's key sets (written-below and read-below) held beside its charge, unseen by admission (20 GB live " +
			"in forward below on a large project with libraries, over a unit charged 17.7 GB)",
		Bounds: "live heap bytes the below run's interning of key sets holds per distinct set beyond its members " +
			"(the set's slice header, its interning key's string header and map entry)",
		Measured: []Measurement{{Repository: "an interning of 94k-200k synthetic sets of 2-128 members (memgraph keySets, the interning replaced by per-component runs)", Observed: 70,
			Unit: "live heap bytes per set, fitted with KeySetBytesPerMember over three set sizes"}},
		Derivation: "measured: the live heap after interning 200,000 sets of mean size 2, 16 and 128 (each also unioned with the " +
			"one before, as the below run's bottom-up unions do) fits 69 bytes per set plus 8.4 per member within 1%; 70 " +
			"with 30% headroom: 90"},
	KeySetBytesPerMember: {Name: "KeySetBytesPerMember", Role: RoleScheduling, Value: 11,
		Prevents: "the below run's key sets held beside its charge, unseen by admission",
		Bounds:   "live heap bytes the below run's interning of key sets holds per member of a distinct set (its id in the set and in the set's interning key)",
		Measured: []Measurement{{Repository: "an interning of 94k-200k synthetic sets of 2-128 members (memgraph keySets, the interning replaced by per-component runs)", Observed: 9,
			Unit: "live heap bytes per member, fitted with KeySetBytesPerSet over three set sizes"}},
		Derivation: "measured with KeySetBytesPerSet: 8.4 bytes per member (4 in the set, 4 in its interning key, with the " +
			"allocator's size classes); 8.4 with 30% headroom: 11"},
	SimilarityBytesPerFragmentByte: {Name: "SimilarityBytesPerFragmentByte", Role: RoleScheduling, Value: 13,
		Prevents: "similarity units admitted at no cost, so the run's width of them hold memory admission never saw",
		Bounds:   "live heap bytes a similarity unit holds per byte of its source files' stored fragments",
		Measured: []Measurement{{Repository: "Grafana", Observed: 10,
			Unit: "heap bytes the similarity units allocated per fragment byte (826.6 MB over 82.6 MB of fragments)"}},
		Derivation: "measured: index-build -publish-record at width 1 with a heap profile on grafana's stored generation: " +
			"the similarity units' work (SimilarityRun's unit function: the fragments' declarations read, similar.Collect) " +
			"allocated 826.6 MB over the 82.6 MB of its units' fragments (the run's \"similarity fragment bytes\" profile " +
			"line; the largest unit 1.4 MB), 10.0 bytes per fragment byte. What a unit allocates bounds what it holds live, " +
			"so this bounds a unit's heap from above; with 30% headroom, 13"},
	ReportUnresolvedModules: {Name: "ReportUnresolvedModules", Role: RoleReport, Value: 30, Prevents: "an unreadable report",
		Bounds: "unresolved modules listed by call sites in the report (the type-stub list is chosen from them)", Derivation: "fixed"},
}

// Limits is the effective registry of one run.
type Limits struct {
	byID map[LimitID]Limit
}

// Effective returns the limits of a run with the given claim (bytes) and width.
func Effective(claim int64, width int) (*Limits, error) {
	if claim < fixed[MinClaim].Value {
		return nil, fmt.Errorf("claim %d is below the smallest supported claim %d", claim, fixed[MinClaim].Value)
	}
	if width <= 0 {
		return nil, fmt.Errorf("width %d must be positive", width)
	}
	l := &Limits{byID: map[LimitID]Limit{}}
	for id, lim := range fixed {
		lim.ID = id
		l.byID[id] = lim
	}
	l.byID[ResolveMemory] = Limit{ID: ResolveMemory, Name: "ResolveMemory", Role: RoleScheduling, Value: claim / 4 * 3,
		Prevents:   "over-commit of the node by resolve units",
		Bounds:     "bytes concurrent resolve units may hold together",
		Derivation: fmt.Sprintf("3/4 of the %d-byte claim; a unit holds its estimated cost", claim)}
	l.byID[DiscoverMemory] = Limit{ID: DiscoverMemory, Name: "DiscoverMemory", Role: RoleScheduling, Value: claim / 4,
		Prevents:   "over-commit of the node by files being read",
		Bounds:     "bytes of files being read and hashed at once",
		Derivation: fmt.Sprintf("1/4 of the %d-byte claim; a file holds its size", claim)}
	l.byID[QuestionMemory] = Limit{ID: QuestionMemory, Name: "QuestionMemory", Role: RoleScheduling, Value: claim / 4 * 3,
		Prevents:   "over-commit of the node by units of value questions, each holding its own walk graph",
		Bounds:     "bytes concurrent units of value questions (index-build's census, the publication's runs over the held generation) may hold together",
		Derivation: fmt.Sprintf("3/4 of the %d-byte claim, as resolve units have; a unit holds its estimated cost", claim)}
	l.byID[HeldMemory] = Limit{ID: HeldMemory, Name: "HeldMemory", Role: RoleScheduling, Value: claim - fixed[MinClaim].Value,
		Prevents: "a held generation taking the memory its own questions and fan-outs run in",
		Bounds: "bytes of claim the generations a process holds may keep on the heap together; a generation that does " +
			"not fit is spilled to a memory-mapped scratch file , never refused",
		Derivation: fmt.Sprintf("the %d-byte claim less the smallest supported claim (%d): the smallest claim is the "+
			"working set of the process's questions and load fan-outs, so a process at it holds nothing on the heap", claim,
			fixed[MinClaim].Value)}
	l.byID[UnitWidth] = Limit{ID: UnitWidth, Name: "UnitWidth", Role: RoleScheduling, Value: int64(width),
		Prevents: "over-commit of the node's CPUs",
		Bounds:   "units of one step running at once", Derivation: fmt.Sprintf("the configured width %d", width)}
	return l, nil
}

// ClaimHolding is the smallest claim whose limit id (one Effective derives from the claim) is at least bytes: the
// claim a unit that stopped at that limit's budget needing bytes of it (run.UnitError.Needs) runs within. ResolveMemory
// and QuestionMemory are 3/4 of a claim, DiscoverMemory 1/4, HeldMemory the claim less MinClaim; never below MinClaim.
func ClaimHolding(id LimitID, bytes int64) (int64, error) {
	if bytes < 0 {
		return 0, fmt.Errorf("capacity: a claim holding %d bytes of limit %d", bytes, id)
	}
	var claim int64
	switch id {
	case ResolveMemory, QuestionMemory:
		claim = (bytes + 2) / 3 * 4 // claim/4*3 >= bytes exactly when claim/4 >= ceil(bytes/3)
	case DiscoverMemory:
		claim = bytes * 4
	case HeldMemory:
		claim = bytes + fixed[MinClaim].Value
	default:
		return 0, fmt.Errorf("capacity: limit %d is not derived from the claim", id)
	}
	return max(claim, fixed[MinClaim].Value), nil
}

// Narrowed returns the limits with UnitWidth at most width: a run that holds a share of its process's width (a
// detector run beside the other queries of a held generation) fans out to that share. A width at or above the
// current one returns l itself.
func (l *Limits) Narrowed(width int, why string) (*Limits, error) {
	if width <= 0 {
		return nil, fmt.Errorf("width %d must be positive", width)
	}
	current := l.Get(UnitWidth)
	if int64(width) >= current.Value {
		return l, nil
	}
	n := &Limits{byID: maps.Clone(l.byID)}
	current.Value = int64(width)
	current.Derivation = fmt.Sprintf("%s (narrowed to %d: %s)", current.Derivation, width, why)
	n.byID[UnitWidth] = current
	return n, nil
}

// Widened returns the limits with UnitWidth at least width: a fan-out whose units take a narrower set of slots of
// their own once started (a detector run under a deadline: every detector may be running, the run's width of them
// holding a slot) admits them all. A width at or below the current one returns l itself.
func (l *Limits) Widened(width int, why string) *Limits {
	current := l.Get(UnitWidth)
	if int64(width) <= current.Value {
		return l
	}
	n := &Limits{byID: maps.Clone(l.byID)}
	current.Derivation = fmt.Sprintf("%s (widened to %d: %s)", current.Derivation, width, why)
	current.Value = int64(width)
	n.byID[UnitWidth] = current
	return n
}

// Get returns limit id. It panics on an id the registry does not hold, which is a defect in the caller.
func (l *Limits) Get(id LimitID) Limit {
	lim, ok := l.byID[id]
	if !ok {
		panic(fmt.Sprintf("capacity: limit %d is not registered", id))
	}
	return lim
}

// Value returns the effective value of limit id.
func (l *Limits) Value(id LimitID) int64 { return l.Get(id).Value }

// Table returns every limit in id order, for the run report.
func (l *Limits) Table() []Limit {
	out := make([]Limit, 0, len(l.byID))
	for id := LimitInvalid + 1; id <= lastLimit; id++ {
		out = append(out, l.byID[id])
	}
	return out
}

// KeyOf is the canonical key bytes of the named limits (their names and values, in id order): a step's cache key
// holds the limits it reads, so a change of one redoes only the steps that read it. Only a fixed
// limit that can change output may be named (partitioning, fuse); naming any other is a defect
// of the caller, and panics.
func KeyOf(ids ...LimitID) []byte { return keyOf(fixed, ids) }

func keyOf(table map[LimitID]Limit, ids []LimitID) []byte {
	sorted := append([]LimitID(nil), ids...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	var out []byte
	for i, id := range sorted {
		if i > 0 && sorted[i-1] == id {
			continue
		}
		lim, ok := table[id]
		if !ok || (lim.Role != RolePartitioning && lim.Role != RoleFuse) {
			panic(fmt.Sprintf("capacity: limit %d is not a fixed bound a key can name", id))
		}
		out = append(out, lim.Name...)
		out = append(out, 0)
		out = binary.LittleEndian.AppendUint64(out, uint64(lim.Value))
	}
	return out
}

// GenerationCost is the estimated resident bytes of a publication unit over a generation whose units' parts are
// partBytes: the generation held whole (HeldBytesPerPartByte). A unit's charge follows the generation it holds, so a
// small repository's publication charges a small part of the claim and a large one's may pass the step's budget,
// running alone and reported over-claim.
func GenerationCost(partBytes int64) int64 {
	return partBytes * fixed[HeldBytesPerPartByte].Value
}

// ReachFactCost is the live heap bytes the reach run holds for facts facts (ReachBytesPerFact: the call-layer nodes
// it records) and members members of who calls each function value it reads from the value-flow record
// (ReachBytesPerMember).
func ReachFactCost(facts, members int64) int64 {
	return facts*fixed[ReachBytesPerFact].Value + members*fixed[ReachBytesPerMember].Value
}

// SummaryCost is the estimated live heap bytes of a library summary unit whose root package's held source is
// sourceBytes (SummaryBytesPerSourceByte).
func SummaryCost(sourceBytes int64) int64 {
	return sourceBytes * fixed[SummaryBytesPerSourceByte].Value
}

// SimilarityCost is the estimated live heap bytes of a similarity unit reading fragmentBytes of file fragments
// (SimilarityBytesPerFragmentByte).
func SimilarityCost(fragmentBytes int64) int64 {
	return fragmentBytes * fixed[SimilarityBytesPerFragmentByte].Value
}

// KeySetCost is the live heap bytes the below run's key-set interning holds for sets distinct sets of members
// members in all (KeySetBytesPerSet, KeySetBytesPerMember).
func KeySetCost(sets, members int64) int64 {
	return sets*fixed[KeySetBytesPerSet].Value + members*fixed[KeySetBytesPerMember].Value
}

// RelationTabulationCost is the heap bytes a relation's tabulation (one partition) of facts facts holds in its fact
// table (RelationBytesPerFact); what its facts hold beside it is charged by its shape.
func RelationTabulationCost(facts int64) int64 { return facts * fixed[RelationBytesPerFact].Value }

// TabulationCost is the heap bytes a sub-query tabulation of facts facts holds in its fact table
// (TabulationBytesPerFact); what its facts hold beside it is charged by its shape.
func TabulationCost(facts int64) int64 { return facts * fixed[TabulationBytesPerFact].Value }

// MinClaimBytes is the smallest claim a run accepts.
func MinClaimBytes() int64 { return fixed[MinClaim].Value }

// FuseError is work refused at a fuse (a RoleFuse limit): it reached Max of what Limit bounds (At). A trip is a
// defect of the unit it happens in; the step that owns the work fails that unit alone.
type FuseError struct {
	Limit   LimitID
	At, Max int64
}

func (e *FuseError) Error() string {
	return fmt.Sprintf("passed the %s fuse (%d of %d)", fixed[e.Limit].Name, e.At, e.Max)
}

// Constant returns the value of an output constant or a measured cost: the limits whose value does not depend on
// the run. It is for code that applies a fixed bound outside a run (for example classification); it panics for a
// claim-derived limit, which is a defect in the caller.
func Constant(id LimitID) int64 {
	lim, ok := fixed[id]
	if !ok || lim.Role == RoleConfiguration {
		panic(fmt.Sprintf("capacity: limit %d is not a fixed constant", id))
	}
	return lim.Value
}
