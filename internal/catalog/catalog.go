// Package catalog is the interface of library and framework knowledge (SPEC §4): typed rules
// keyed by the exact identity of what they describe — a callee (import path, receiver type, name) or a struct tag
// key — mapping it to what changes the graph or what a walk can traverse: value relations of an opaque callee,
// exits, result contracts, callbacks it invokes, effect kinds, concurrency events, wiring and configuration reads,
// test roles. Detector judgements (sinks, sanitizers, consensus roles) are not index knowledge and have no slot
// here. It holds no language code; catalogue packages under catalog/<name>
// declare the rules, and the registry assembles them.
package catalog

import (
	"crypto/sha256"
	"fmt"
	"runtime"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// Callee is the exact identity of a library function or method: Pkg is the canonical identity of the module that
// declares (or, for a package entry re-exporting it, exports) it, as the language names a build unit (an import
// path, a module specifier, an environment scope; each language package's design note states its scheme); Recv is
// the receiver's type name for a method (without pointer or type arguments, qualified by its namespace inside the
// module when it has one); Name is the member's name.
type Callee struct {
	Pkg, Recv, Name string
}

// Imported is c named by its package's import path: a build unit whose import path another directory of the run
// also declares (a library slice beside the checkout's copy of the library) has a package identity carrying its
// directory (model.PackageID), which no rule names; a rule names the import path.
func (c Callee) Imported() Callee {
	c.Pkg = model.PackageImportPath(c.Pkg)
	return c
}

func (c Callee) String() string {
	if c.Recv != "" {
		return c.Pkg + "." + c.Recv + "#" + c.Name
	}
	return c.Pkg + "#" + c.Name
}

// Key is c as a held call's callee key writes it: package, receiver type and name, joined by dots.
func (c Callee) Key() string {
	k := c.Name
	if c.Recv != "" {
		k = c.Recv + "." + k
	}
	if c.Pkg != "" {
		k = c.Pkg + "." + k
	}
	return k
}

// Key is the identity a lookup record stores: the hash of the callee (or tag) text.
func Key(s string) model.KeyHash {
	sum := sha256.Sum256([]byte(s))
	var k model.KeyHash
	copy(k[:], sum[:])
	return k
}

// How a value reaches a position (the summary vocabulary).
type How uint8

// How values.
const (
	HowCopy        How = iota + 1 // unchanged
	HowDerived                    // computed from it
	HowTransformed                // through code nothing describes
)

// Flow is a value relation: From reaches To (a result), or, when To is an argument or the receiver, the callee
// writes From into the memory below To (an effect).
type Flow struct {
	From, To Endpoint
	How      How
}

// Nil is what a result contract says of nil.
type Nil uint8

// Nil contracts.
const (
	NilUnknown Nil = iota
	NilAlways
	NilNever
	NilMaybe
)

// Result is a contract on one result slot: a fresh allocation, an alias of an input, its nil-ness. Yields, when
// set, says the result is an iterator: ranging over it (or calling it) passes its yield function these values, one
// per parameter of the yield function.
type Result struct {
	Slot   uint8
	Fresh  bool
	Alias  *Endpoint
	Nil    Nil
	Yields []Passed `json:",omitempty"`
	// Bound, when set, says the result is a function value bound to result *Bound: invoking it acts on that result's
	// object, as the rule of the function value's type states (context.WithCancel's cancel function).
	Bound *uint8 `json:",omitempty"`
	// Cell, when set, names a declared cell of the result (Cell.Name) the contract is about, not the result itself:
	// Alias then says that cell holds the input as the library hands the result back (a lock's LockResult holds the
	// guard over the receiver in its Ok payload); the result is the object the library makes.
	Cell string `json:",omitempty"`
	// Points, when set: the result (with Cell, that cell of it) is the address of the declared cell below an input
	// Points names (Below, a cell Field, its Depth): one object per (single base object, cell) for every call
	// reaching it (a guard's deref is the address of its mutex's data cell).
	Points *Endpoint `json:",omitempty"`
	// Shared, when set: the listed tuple elements of the result are each its interior object under the declared
	// cell Shared names, one object per call (a channel's two halves share the channel).
	Shared *Shared `json:",omitempty"`
}

// Summary is an opaque callee's boundary: its signature shape, the value relations, result contracts, exits and
// the inputs it calls (callbacks, or methods of an argument such as a formatted value's String). Complete says no
// other input reaches a result, no other memory is written and it leaves on no other path.
type Summary struct {
	Params   uint8
	Variadic bool
	NResults uint8
	Complete bool
	Flows    []Flow
	Results  []Result
	Panics   bool // it may panic
	// PanicsOnly says in words, with the source line, the one case in which the callee panics where Panics would say
	// far too much (a nil receiver of an atomic load). No form of a condition states it (Conditional is of writes and
	// results), so it is the rule's own documentation: the index stores nothing of it, and a call without Panics is one
	// of which it is not known whether it raises.
	PanicsOnly string `json:",omitempty"`
	NoReturn   bool   // it never returns normally
	// Reflects: the callee selects the code it runs, or the method it gives, by a name or an index at run time
	// through reflection (reflect.Value's Call, MethodByName): never Complete, its call is a gap of reason
	// Reflection, never a candidate list from names
	Reflects bool `json:",omitempty"`
	// SelectsMethods: a Reflects callee that gives a method of its receiver value's dynamic type, found by a name or
	// an index (reflect.Value's Method, MethodByName): any exported method of a type reflection reaches can be the
	// one it gives, so a repository naming such a callee leaves those methods' caller sets open (link).
	SelectsMethods bool `json:",omitempty"`
	// Invokes are the inputs the callee invokes with nothing else stated; Callbacks state, per invoked input, what
	// the invocation passes and where its results go.
	Invokes   []Endpoint
	Callbacks []Callback `json:",omitempty"`
	// Externals are the results, and the memory below inputs, whose value comes from outside the program (the
	// environment, a file, the clock): the call is where such a value enters.
	Externals []External `json:",omitempty"`
	// Facts are what the library's source establishes of a result, of memory below an input or of a value a
	// callback is passed, besides where values come from: a length, a range, each under its condition.
	Facts []Fact `json:",omitempty"`
	// Writes are memory below an argument or the receiver the callee writes with no input as the source (a
	// clear, a value it builds).
	Writes []Endpoint
	// Conditional are the relations that hold only under a condition over the inputs or on one way out (a write
	// a panic leaves behind, a result contract when an argument has a length): may-relations. A conditional write
	// is stored as a write of the call (Hops): the call may have changed what it reaches; its condition is not stored.
	Conditional []Conditional
	// SiteStates are state the callee keeps per call site across its calls (a framework's state hooks).
	SiteStates []SiteState `json:",omitempty"`
	// Deterministic, when set, cites the library source showing that equal operand values give an equal result:
	// two calls with equal operands are one value. Writing nothing is not enough (time.Now).
	Deterministic string `json:",omitempty"`
}

// Conditional is a write or a result contract that holds under Cond.
type Conditional struct {
	Write  *Endpoint // a write below an argument or the receiver, or nil
	Result *Result   // a result contract (nil-ness, fresh), or nil
	Cond   Condition
}

// Condition is a condition over an input as the library source states it: Path "panic" for a fact of the panic
// way out; Form, when set, for the form of the argument at Subject at the call site (an overload: whether it is
// passed, whether it is a function value); otherwise Subject (with Measure, e.g. "len") compared by Operator with a
// Literal of LiteralKind.
type Condition struct {
	Form        ArgForm `json:",omitempty"`
	Path        string
	Subject     Endpoint
	Measure     string
	Operator    string
	LiteralKind string
	Literal     string
}

// EventKind is a concurrency or resource event a call is (for happens-before and lock protection).
type EventKind uint8

// Event kinds; Object is the endpoint the event acts on (the lock, the group, the channel).
const (
	EventInvalid EventKind = iota
	EventLockAcquire
	EventLockRelease
	EventRLockAcquire
	EventRLockRelease
	EventGroupAdd  // a WaitGroup's counter is raised
	EventGroupDone // a WaitGroup's counter is lowered
	EventJoin      // wait for a group, an errgroup, a done signal
	EventSpawn     // the callee runs Invokes on a new goroutine (errgroup.Go)
	EventOnce      // run Invokes at most once, synchronously, every later caller waiting for it
	EventSchedule  // run Invokes later on another goroutine (time.AfterFunc)
	EventAcquire   // obtain a resource that must be released (a semaphore)
	EventRelease   // give it back
	EventTxBegin
	EventTxEnd
	EventLockTryAcquire  // try to take the lock: held only where the call returned true
	EventRLockTryAcquire // try to take the read lock: held only where the call returned true
	EventNotModelled     // a synchroniser no rule models acts on the object (an atomic, a sync.Map, a Cond): an Open event
	EventTxCommit        // commit the transaction Object is
	EventTxRollback      // roll it back
	EventSend            // hand a message to a channel or queue object (Python's queue.Queue.put, Rust's mpsc Sender::send)
	EventReceive         // take a message from it, waiting for one where it blocks (queue.Queue.get, Receiver::recv)
)

// storedEvents are the stored kinds of the catalogue's events.
var storedEvents = map[EventKind]model.EventKind{
	EventLockAcquire: model.EventLockAcquire, EventLockRelease: model.EventLockRelease,
	EventRLockAcquire: model.EventRLockAcquire, EventRLockRelease: model.EventRLockRelease,
	EventGroupAdd: model.EventGroupAdd, EventGroupDone: model.EventGroupDone, EventJoin: model.EventJoin,
	EventSpawn: model.EventSpawn, EventOnce: model.EventOnce, EventSchedule: model.EventSchedule,
	EventAcquire: model.EventAcquire, EventRelease: model.EventRelease, EventTxBegin: model.EventTxBegin,
	EventTxEnd: model.EventTxEnd, EventLockTryAcquire: model.EventLockTryAcquire,
	EventRLockTryAcquire: model.EventRLockTryAcquire, EventNotModelled: model.EventNotModelled,
	EventTxCommit: model.EventTxCommit, EventTxRollback: model.EventTxRollback,
	EventSend: model.EventSend, EventReceive: model.EventReceive,
}

// Stored is the stored kind of event kind k (model.EventKind); false for the zero value, which no rule states.
func (k EventKind) Stored() (model.EventKind, bool) {
	s, ok := storedEvents[k]
	return s, ok
}

// Event is one concurrency or resource event of a callee.
type Event struct {
	Kind   EventKind
	Object Endpoint
}

// PathForm is how a route rule's path argument is written: shared wiring code reads only the declared form.
type PathForm uint8

// Path forms.
const (
	PathPlain          PathForm = iota // the path alone
	PathMethodPrefixed                 // an optional request method token (a model.RequestMethod name), a space, then the path
)

// AccessForm is how a rule decides which way the effect of a directional label (model.DirectionalLabel) moves data
// at a call (Access).
type AccessForm uint8

// Access forms.
const (
	AccessStated      AccessForm = iota // the rule states the direction (Access.Dir)
	AccessByStatement                   // the SQL text operand At starts with decides it (model.StatementAccess)
	// AccessByOpenMode: the open flags or mode operand At decides it: an integer flag set (model.OpenFlagsAccess),
	// a mode string (model.OpenModeAccess)
	AccessByOpenMode
)

// Access is which way the effect of one of a callee's directional labels moves data at a call: read, or write
// (create, update, delete). The label may be another rule's of the callee (a ported rule's label, an access stated by
// the library's hand package). With a By form, Dir is the direction when the call does not pass At (fs.openSync's
// flags default to 'r'); model.AccessInvalid when that is not known.
type Access struct {
	Label model.LabelKind
	Form  AccessForm
	Dir   model.EffectAccess
	At    Endpoint `json:",omitempty"`
}

// TextLabel is a label a call carries only where the operand At is written with the literal Text at the call, at
// every definition reaching it (Node's process.on("unhandledRejection", h) registers a rejection handler; on("exit",
// h) does not). An operand written otherwise (a parameter, a computed name) leaves the label not decided at the call
// (model.EffectLabelOpen), never given and never denied; a call that does not pass At carries nothing.
type TextLabel struct {
	Label model.LabelKind
	At    Endpoint
	Text  string
}

// LabelsWhere are the labels, in place of the rule's own, of a call whose operand At is read there from one of Variables, the library's own
// ("c.stderr"): a write to C's stderr is output, and one to another stream changes a file. Or, Absent, of a call that does not pass At: a
// C++ file stream made with no name opens no file. Or, Fixed, of a call that is given a text written there: a loader given one loads what
// the program names itself.
type LabelsWhere struct {
	At        Endpoint
	Variables []string
	Absent    bool
	Fixed     bool `json:",omitempty"`
	Labels    []model.LabelKind
}

// Put is one field a call writes by its name: argument Value into the field named by argument Name, of interface Of of the callee's
// module.
type Put struct {
	Of          string
	Name, Value uint8
}

// Entry is one rule keyed by a callee.
type Entry struct {
	Callee  Callee
	Summary *Summary
	Labels  []model.LabelKind
	// Language is the language whose code calls the callee, for a package that holds several languages' rules (the
	// hunted package); 0: its package's (Package.Language).
	Language model.LanguageID `json:",omitempty"`
	// Access states which way the effect of a directional label moves data at a call (Access): stated, or by an
	// operand. A label no Access names has no direction known.
	Access []Access
	// TextLabels are labels a call carries only where an operand is written with one literal text at the call
	// (TextLabel): the event name a listener registration is given decides which event its handler is for.
	TextLabels []TextLabel `json:",omitempty"`
	// Where, when set, are other labels, for the calls it says (LabelsWhere)
	Where  *LabelsWhere `json:",omitempty"`
	Events []Event
	Wiring []Wiring
	// Roles are what the callee's operands are to its effect (the path, the data, the query, …); RolesComplete says
	// every operand that has such a role is listed; RolesVariadic that the last role's input is the callee's variadic
	// parameter (the role holds for every argument from it).
	Roles         []OperandRole
	RolesComplete bool
	RolesVariadic bool
	// Beside says that the rule states the callee's effect and what its arguments are to it, and nothing of what it does with them: where the
	// library's own code is read, what it gives, keeps and calls is that code's to say, which a rule with roles leaves out otherwise.
	Beside bool `json:",omitempty"`
	// ModulePaths are the arguments that name a module: a module of the program the language's front end resolves
	// (Python: a string written as the module's dotted path, or the module itself) is a module object there
	// (model.SymModule), the same value an import binds. Django's include("app.urls") names the URL configuration
	// module whose patterns it serves.
	ModulePaths []Endpoint `json:",omitempty"`
	// Puts are the fields a call of the callee writes by their name: the value of one argument into the field that the literal
	// text of another names (fastify's decorate("services", x): server.services is x). The language's front end reads the call
	// as that write too.
	Puts []Put `json:",omitempty"`
	// Contract says a rule of an interface method states what every implementation does: it is stated at a call
	// through the interface, where no candidate is named (context.Context.Done). Without it an interface method's
	// rule is its own library implementations' only, and a call through the interface has the dispatch node's rows. On
	// an overridable method it says what a call naming that method is for, whichever override runs.
	Contract bool
	// ResultTypes are the declared result types (type expressions) when no stub provides them.
	ResultTypes []string
	// Exit, when set, is how the callee never returns (derive cuts control flow at a call of it): a process exit
	// runs no deferred call, a goroutine exit and a panic run them, a hook (a replaceable exit function) may return.
	Exit model.NoReturnKind
	// Catches: the callee stops every panic raised inside it (by a function value it invokes before returning) and
	// returns normally: derive covers a raise at its call (Rust's std::panic::catch_unwind turns the closure's panic
	// into its Err result). A rule stating it states the invocation as a Callback too, so a raise in the function
	// value reaches the call.
	Catches bool `json:",omitempty"`
	// Source is where the rule's evidence is: the rule's definition, or the library source lines it was read from.
	Source string
	// Basis is the evidence of the rule's key: BasisCatalogue (also when unset) when the key is an exact identity,
	// BasisConvention when the identity is bound by a convention (a test runner's injected globals).
	Basis model.Basis `json:",omitempty"`
	// Module and Versions say which library versions the rule was read from: the module path ("std" for the
	// standard library, whose versions are Go toolchain versions) and the range. Both unset: the rule states no
	// version and holds for every version. A callee may have several rule sets for different ranges (LookupAt).
	Module   string
	Versions Versions
	rule     uint32
	pkg      *Package
	digest   model.KeyHash
}

// RuleRef is the entry's rule reference.
func (e *Entry) RuleRef() model.RuleRef { return model.RuleRef{Framework: e.pkg.ID, Rule: e.rule} }

// Package is one catalogue package: a library's rules.
type Package struct {
	ID      model.FrameworkID
	Name    string // a short name of the library, unique among packages (reports and errors print it)
	Entries []Entry
	Tags    []TagRule
	Members []MemberRule // rules keyed by a member read
	Files   []FileRule   // rules keyed by a file path convention
	Tables  []TableRule  // rules keyed by a member written in a table literal
	// Handles are the forms of the types whose values stand for a collection or one of its fields in the statements a
	// query builder of the package makes (HandleRule)
	Handles []HandleRule
	Names   []NameRule // guessed entries by a declared name in a part importing the library
	// Interfaces are entries by implementation: interfaces the framework calls every method of
	Interfaces []EntryInterface
	// Kind is where the package's rules come from, and so their precedence (PackageKind).
	Kind PackageKind
	// Standard marks a package of the language's standard library (tier Standard): Paths are every module of it
	// (internal ones too); its entries, when it has any, are hand contracts of callees that have no source in the
	// language to read.
	Standard bool
	Paths    []string
	// Signatures, when set, are the library's declarations (a stub, the library's source): New checks every
	// callback of the package's rules against them.
	Signatures Signatures
	// Cells are the cells the package declares for library types whose content is no exported field.
	Cells []Cell
	// Docs are document-kind rules: what a data file's documents are to a tool.
	Docs []DocRule
	// Options are the options a command gives a secret by, of the commands of every file (Catalog.CommandOptions).
	Options withheld.Options
	// Runner is what the service running a workflow gives its steps, and Actions what actions from outside do.
	Runner  *RunnerRule
	Actions []ActionRule
	// Publishes are the commands and actions that send something out of the repository.
	Publishes *PublishRules
	// Language is the language whose code calls the package's callees (set when the registry assembles the
	// catalogue; 0 for a package whose entries state theirs): a language's effect coverage is the labels its
	// packages' rules state (Catalog.Labels).
	Language model.LanguageID
	// RootRouters are the library's router types whose every value is a root router: no prefix applies to a route
	// registered on one, whatever object it is (Catalog.RootRouterType).
	RootRouters []TypeName
	// Protocol is the mechanism the package's topics, task and event names travel by, which another package may
	// speak too (Kafka's topics: kafka-go and kafkajs): a publication or invocation by name reaches a subscription or
	// registration only of the same protocol (Catalog.Protocol). "" is the package's own, its Name: a node:events
	// event is no DOM event, though both are named "click".
	Protocol string
}

// protocol is p's Protocol, else its Name.
func (p *Package) protocol() string {
	if p.Protocol != "" {
		return p.Protocol
	}
	return p.Name
}

// Conflict is a fact of a lower-precedence rule (ported below hand, hunted below both)
// that another rule of the callee overrides for a common version range.
type Conflict struct {
	Callee Callee
	Kind   string // "summary", "wiring", "result types", "roles", "exit" or "access"
	Kept   string // the package whose rule is kept
	Ported string // the source of the rule whose fact is not applied (a ported or a hunted rule)
}

// TagRule maps a struct tag key to a wire or configuration mapping of tagged fields.
type TagRule struct {
	Key    string           // "json", "env"
	Format model.WireFormat // for wire maps; WireInvalid for configuration tags
	Config model.ConfigSource
	Role   model.TagRole // what the tag says of its field; a rule that names none is a TagName rule
	Source string
	rule   uint32
	pkg    *Package
}

// RuleRef is the tag rule's reference.
func (t *TagRule) RuleRef() model.RuleRef { return model.RuleRef{Framework: t.pkg.ID, Rule: t.rule} }

// Rule is an entry for callee whose Source is the rule's definition (the caller's file:line).
func Rule(callee Callee, e Entry) Entry {
	e.Callee, e.Source = callee, Here()
	return e
}

// Fn and M name a function and a method of a package.
func Fn(pkg, name string) Callee { return Callee{Pkg: pkg, Name: name} }

// M names a method.
func M(pkg, recv, name string) Callee { return Callee{Pkg: pkg, Recv: recv, Name: name} }

// Here returns the file:line of its caller's caller: a rule's definition site.
func Here() string {
	_, file, line, ok := runtime.Caller(2)
	if !ok {
		return "?"
	}
	// the path below the module's directory, whatever that directory is called where the program was built
	if i := strings.LastIndex(file, "/internal/catalog/"); i >= 0 {
		file = file[i+1:]
	}
	return fmt.Sprintf("%s:%d", file, line)
}

// Catalog is the assembled catalogue.
type Catalog struct {
	pkgs    []*Package
	byCall  map[Callee][]*Entry
	sets    map[Callee][]ruleSet            // per callee with versioned rules: its rule sets
	byKey   map[model.KeyHash]model.KeyHash // lookup key → rule digest
	tags    map[string]*TagRule
	members map[Member]*MemberRule
	tables  map[Member]*TableRule
	names   map[string][]*NameRule
	ifaces  map[[2]string]*EntryInterface // by (package, name); the convention form under ("", name)
	majors  map[[2]string]*EntryInterface // identity entry interfaces by (package without its major version, name)
	forks   map[string][]*EntryInterface  // fork entry interfaces by name
	byPkg   map[string][]*EntryInterface  // identity entry interfaces and handler types by package without its major version
	files   []*FileRule
	docs    map[string][]*DocRule // by format name
	docKeys map[string]model.KeyHash
	roots   map[[2]string]bool // Package.RootRouters, by package and name
	version [32]byte
	// Conflicts are the facts higher-precedence rules override (reported, never merged).
	Conflicts []Conflict
	standard  map[string]bool
	// published are the published identities of one run's library declarations (published.go); none for the
	// catalogue as registered.
	published     map[publishedKey]Published
	publishedList []Published
	publishedKeys map[model.KeyHash]model.KeyHash // PublishedKey of each package that publishes names → their digest
	// callbackPkgs are, per package of ruled callees, the other packages declaring a method a callback of a rule of
	// one of them names (callbackPackages)
	callbackPkgs map[string][]string
}

// CallbackPackages are the packages, other than pkg, declaring a method that a rule of a callee of package pkg has
// the library call on an input (any version), sorted: a callback's method (Rust's to_string, in alloc, invokes its
// receiver's Display::fmt, declared in core), or a method a wiring registration names (MethodsNamed: the Cosmos SDK's
// module.NewManager calls appmodule's HasBeginBlocker.BeginBlock on the modules it is handed). A link unit calling
// into pkg may resolve such a method, so it reads those packages too.
func (c *Catalog) CallbackPackages(pkg string) []string { return c.callbackPkgs[pkg] }

// InputMethods are the methods a rule of callee (any version; by its published name, or its type's rule for every
// member) has the library call on an input: its callbacks' methods, its wiring registrations' named methods and its
// names filters' names (inputMethods), sorted, each once. Link runs each on an operand through the operand's type's method set (callbackOn),
// so a link unit reads the package declaring it there (link.operandMembers).
func (c *Catalog) InputMethods(callee Callee) []Callee {
	callee = c.Named(callee)
	if every, ok := c.EveryMember(callee); ok {
		callee = every
	}
	seen := map[Callee]bool{}
	var out []Callee
	for _, e := range c.byCall[callee] {
		for _, m := range e.inputMethods() {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// inputMethods are the methods rule e has the library call on an input: its summary's callbacks' methods, its
// wiring registrations' named methods (MethodsNamed), and the names its names filters look up on the handler's class
// (MethodsNames: a Callee of the name alone, the class's own or inherited method of it; link reads its chain of bases,
// registeredNames).
func (e *Entry) inputMethods() []Callee {
	var out []Callee
	if e.Summary != nil {
		for _, cb := range e.Summary.Callbacks {
			if cb.Method != nil {
				out = append(out, *cb.Method)
			}
		}
	}
	for _, w := range e.Wiring {
		if w.Methods == nil {
			continue
		}
		switch w.Methods.Form {
		case MethodsNamed:
			out = append(out, w.Methods.Calls...)
		case MethodsNames:
			for _, n := range w.Methods.Names {
				out = append(out, Callee{Name: n})
			}
		case MethodsInvalid, MethodsPrefix, MethodsShape, MethodsExported:
		}
	}
	return out
}

// callbackPackages indexes the packages of the methods the rules of each callee package have the library call on an
// input (inputMethods).
func callbackPackages(byCall map[Callee][]*Entry) map[string][]string {
	sets := map[string]map[string]bool{}
	add := func(callee Callee, m *Callee) {
		if m == nil || m.Pkg == "" || m.Pkg == callee.Pkg {
			return
		}
		if sets[callee.Pkg] == nil {
			sets[callee.Pkg] = map[string]bool{}
		}
		sets[callee.Pkg][m.Pkg] = true
	}
	for callee, es := range byCall {
		for _, e := range es {
			for _, m := range e.inputMethods() {
				add(callee, &m)
			}
		}
	}
	out := make(map[string][]string, len(sets))
	for pkg, set := range sets {
		ps := make([]string, 0, len(set))
		for p := range set {
			ps = append(ps, p)
		}
		sort.Strings(ps)
		out[pkg] = ps
	}
	return out
}

// Lookup returns the rules of a callee (at most one per kind of fact) for a caller that states no required version:
// LookupAt with no version, without its typed miss.
func (c *Catalog) Lookup(callee Callee) []*Entry { return c.LookupAt(callee, "").Entries }

// Tag returns the rule of a struct tag key.
func (c *Catalog) Tag(key string) (*TagRule, bool) {
	t, ok := c.tags[key]
	return t, ok
}

// Digest is the digest of the rule a lookup key names; the zero hash for a miss. A link unit records the digest of
// every key it looked up, hits and misses; a recorded digest that differs from the current one (a changed
// rule, or a new rule matching a recorded miss) re-runs that unit and only it.
func (c *Catalog) Digest(key model.KeyHash) model.KeyHash {
	if d, ok := c.byKey[key]; ok {
		return d
	}
	return c.publishedKeys[key]
}

// Version is the digest of every rule; reports print it. Unit keys never use it (lookups invalidate finely).
func (c *Catalog) Version() [32]byte { return c.version }

// Packages lists the assembled packages.
func (c *Catalog) Packages() []*Package { return c.pkgs }

// HandleRule is a form of a repository type's path (in its crate or module) whose values stand for a collection, or
// a field of one, in the statements a query builder makes: diesel's table! writes `<table>::table` and
// `<table>::columns::<column>`. Form is the path's segments: "{c}" the collection's name, "{f}" the field's, other
// segments literal; the path may have any prefix before the form.
type HandleRule struct {
	Form string
}

// Handle is the collection, and field ("" for a collection's own handle), that a type of path typ is the handle of
// by one of rules hs.
func Handle(hs []HandleRule, typ string) (coll, field string, ok bool) {
	segs := strings.Split(typ, "::")
	for _, h := range hs {
		form := strings.Split(h.Form, "::")
		if len(form) > len(segs) {
			continue
		}
		tail := segs[len(segs)-len(form):]
		coll, field, ok = "", "", true
		for i, f := range form {
			switch f {
			case "{c}":
				coll = tail[i]
			case "{f}":
				field = tail[i]
			default:
				ok = ok && f == tail[i]
			}
		}
		if ok && coll != "" {
			return coll, strings.TrimPrefix(field, "r#"), true
		}
	}
	return "", "", false
}

// Protocol is the protocol of catalogue package id's names (Package.Protocol, else its Name); for an id no package
// of the catalogue has, the id itself, a protocol of its own.
func (c *Catalog) Protocol(id model.FrameworkID) string {
	for _, p := range c.pkgs {
		if p.ID == id {
			return p.protocol()
		}
	}
	return fmt.Sprintf("catalogue package %d", id)
}

// ProtocolsKey are the bytes of every package's protocol, by package id (Protocol): what a result matching names
// within protocols is keyed by.
func (c *Catalog) ProtocolsKey() []byte {
	var lines []string
	for _, p := range c.pkgs {
		lines = append(lines, fmt.Sprintf("%d %s", p.ID, p.protocol()))
	}
	sort.Strings(lines)
	return []byte(strings.Join(lines, "\n"))
}

// Ruled lists every callee the catalogue has a rule of. No rule states that its callee calls recover.
func (c *Catalog) Ruled() []Callee {
	out := make([]Callee, 0, len(c.byCall))
	for callee := range c.byCall {
		out = append(out, callee)
	}
	return out
}

// Catches lists every callee a rule states stops the panics raised inside it (Entry.Catches).
func (c *Catalog) Catches() []Callee {
	var out []Callee
	for callee, es := range c.byCall {
		for _, e := range es {
			if e.Catches {
				out = append(out, callee)
				break
			}
		}
	}
	return out
}

// NoReturns lists every callee that never returns with how it leaves: an entry's Exit, or,
// for a kept summary that says the callee never returns and no entry states the kind, a panic when it may panic
// and Mixed otherwise.
func (c *Catalog) NoReturns() map[Callee]model.NoReturnKind {
	out := map[Callee]model.NoReturnKind{}
	for callee, es := range c.byCall {
		k, rank := model.LeaveInvalid, 0
		for _, e := range es {
			if e.Exit != model.LeaveInvalid && (k == model.LeaveInvalid || precedence(e) < rank) {
				k, rank = e.Exit, precedence(e)
			}
		}
		if k == model.LeaveInvalid {
			for _, e := range es {
				if s := e.Summary; s != nil && s.NoReturn {
					k = model.LeaveMixed
					if s.Panics {
						k = model.LeavePanic
					}
				}
			}
		}
		if k != model.LeaveInvalid {
			out[callee] = k
		}
	}
	return out
}
