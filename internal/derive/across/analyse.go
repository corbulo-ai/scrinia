package across

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Function is one function's input to derive across: its key, its translated body and its stored derived facts.
type Function struct {
	Key     model.KeyHash
	Body    *model.Body
	Derived *model.Derived
	Sem     model.UnitSemantics // the value semantics of the body's language (its file header's)
	// Closures are the declaration keys of the closures of the function's group by the ordinal a Closure op's
	// symbol names (the file's declaration rows): a closure's key, which its symbol alone does not state in every
	// language (TypeScript keys a closure by its owner's key path, its symbol names its printed owner).
	Closures map[uint32]model.KeyHash
	// Outside: code outside the repository can name its declaration (DeclOutside), so callers outside it pass its
	// parameters
	Outside bool
}

// Calls are link's rows of one function's calls (Links.Of): per call op the library callees its closed rows name,
// its Open rows and whether a row names a dispatch node, with every library callee's identity.
type Calls struct {
	LibCall  map[model.OpIx][]model.KeyHash
	Open     map[model.OpIx][]OpenRow
	Dispatch map[model.OpIx]bool
	Callees  map[model.KeyHash]Callee
	// Registered: per call op the repository methods the library call calls on an operand (Links.Registered)
	Registered map[model.OpIx][]Registered
	// Ruled: per call op the repository callees the catalogue rules (Links.Ruled): wiring and effect roles only
	Ruled map[model.OpIx][]model.KeyHash
	// Library: the call ops a call row of names a declaration outside the repository (Links.Library)
	Library map[model.OpIx]bool
	// Narrowed: the call ops link narrowed to the methods of the classes their receiver parameter's callers fix
	// (Links.Narrowed): their rows name their callees, as a typed call's do; and the member reads link narrowed to
	// those classes' fields, whose base is no value of unknown type
	Narrowed map[model.OpIx]bool
	// Candidates: per call op through a dispatch node, the library declarations among the node's candidates (link's
	// nodes step: a library interface converted to the repository interface, a library type implementing it), by
	// their catalogue identity: their rules apply at the call, each a candidate's (groupInputs reads them)
	Candidates map[model.OpIx][]catalog.Callee
	// LibraryGlobals: the package variable reads naming a library's declaration (Links.LibraryGlobals)
	LibraryGlobals map[model.OpIx]bool
}

// narrowedOpaque reports whether op i of body b is an opaque call naming a member on an untyped value that link
// narrowed to the methods its receiver's classes run (Calls.Narrowed): its rows name its callees, as a call's do, so
// their rules' events and its own gaps are a call's. Its operands B and Extra are a call's receiver and arguments.
func (c Calls) narrowedOpaque(b *model.Body, i int) bool {
	return b.Ops.Kind[i] == model.OpOpaqueCall && c.Narrowed[model.OpIx(i)]
}

// ruledCallees are the callees call op op names whose rules state what a body cannot give (wiring, effect roles):
// its library callees, then its ruled repository callees.
func (c Calls) ruledCallees(op model.OpIx) []model.KeyHash {
	if len(c.Ruled[op]) == 0 {
		return c.LibCall[op]
	}
	return append(append([]model.KeyHash(nil), c.LibCall[op]...), c.Ruled[op]...)
}

// fn is one function's analysis state.
type fn struct {
	// rules are what wiringItems reads a call's rule by, while it runs
	rules struct {
		calls Calls
		lib   *Library
	}
	constructors  map[int]int // an object → the first call run on it (makerOf), read once
	b             *model.Body
	tableOps      map[int]bool // the member writes that are table rows (wiringItems): their base and value get origin rows
	w             *work
	flow          derive.Flow
	live          []bool                            // per op: control reaches it (its block is reachable and no earlier call of it never returns)
	exits         []bool                            // per block: control reaches its exit
	recovered     int                               // the recovered-return block when a deferred call may recover (derive gave it Returns rows); -1 otherwise
	tk            *model.TypeKeys                   // the body's type keys
	sem           model.UnitSemantics               // the value semantics of the body's language
	outside       bool                              // callers outside the repository pass its parameters (Function.Outside)
	fieldCells    map[key]model.TypeIx              // per field: the type of what it holds (fieldCell), made on first use
	storage       []bool                            // per local: its storage is a cell (storageLocals)
	applied       map[int][]int                     // per op the calls of its value (appliedAt), made on first use
	localStores   map[model.LocalIx][]model.Operand // per local the values it is given (storesOf), made on first use
	fixed         map[model.LocalIx]bool            // the by-reference captures whose value the parent fixes (fixedCaptures)
	heldFixed     map[model.LocalIx]bool            // the locals every closure of the body captures fixed (fixedCaptures)
	heldValue     map[[2]uint32]uint32              // per (Closure op, capture position) of a heldFixed local, the value it holds
	pt            *partitions                       // the memory variables
	d             *model.Derived                    // the body's derived facts
	defs          map[uint32]uint32                 // Use op → its definition's derived value, for a def→use row derive found Exact (exactDefs)
	guessed       bool                              // the memory was planned before a solve, by objects an op's operand may be (someMade)
	memberWrites  *memberNames                      // the names of the members the body writes (mayBeWrittenHere)
	accessors     map[uint32]bool                   // the object literals that define a getter or a setter (definesAccessor)
	opBlock       []int                             // per op its block
	raisesTo      [][]uint32                        // per block, the raising blocks whose explicit raise it catches (caught); nil until a catch asks
	inLoop        []bool                            // per block: it is inside a loop
	m             *memory                           // the memory SSA (planMemory)
	org           *origins                          // objects and origins (solve)
	exp           *exposure                         // where each access's base is exposed (exposure); nil before it is computed
	first         *firstPrivate                     // the literals assumed private before the first solve (private_first.go)
	storedPrivate []uint32                          // per private object (private.go), its stored Objects row
	fam           *family                           // the given family of the recorded solve (givenFamily), when before needs it
	multi         map[[2]uint32]stand               // a trie node's standing at every site (standNode), by node and stateIsGiven
	tops          map[setID]setID                   // top's answers (the set a chain of interior objects ends at)
	standPath     cyclePath[standVisit]             // the standings being decided (standNode, objectStanding)
	ownPath       cyclePath[trieID]                 // the ownRoots being decided (ownRootNode)
	upPath        cyclePath[setID]                  // the upRoots being decided
	libAcc        map[int][]access                  // per library call, the read accesses its rule's rows state (libraryReads); per await of a promise its rejection's (awaitReads)
	rejection     *key                              // the rejection cell's variable key when an await reads it (awaitReads); nil otherwise
	libRows       []libRow                          // the library rows (libraryRows), in stored order
	depthAt       map[[3]uint32]uint32              // per (library call, operand slot, level): 1 + its load's index in libAcc (depthLoads)
	aliases       map[[2]uint32][]aliasEnd          // per (library call, result slot): the inputs the result is (libraryAliases)
	held          map[[2]uint32]map[key][]aliasEnd  // per (library call, result slot) and declared cell: the inputs the cell holds
	fresh         map[[2]uint32]bool                // per (library call, result slot): every callee's rule says the result is fresh
	extracts      map[[2]uint32]uint32              // per (call, result slot): its OpExtract (resultOp), made at first use
	keeps         map[int]*keptBy                   // per library call whose rules state what it keeps: the operand slots it retains (libraryKeeps)
	locks         map[int]bool                      // the calls that only take or give back a lock (libraryLocks)
	belowEvents   map[[2]uint32]bool                // (library call, operand slot) of an event on what the operand points at (eventReads)
	belowSets     map[[2]uint32]model.SetID         // their objects, as stored (recordOrigins: eventBelowSets)
	shared        map[[2]uint32]shared              // per (library call, result slot): its shared-object contract (catalog.Result.Shared)
	cellObjs      map[key]bool                      // the declared cells interior objects are made under (pointsAt, sharedElem): their type is not stated
	ownRoots      ownMemo                           // givenAt's memo over the recorded solve's sets (handed.go)
	strs          *model.Interner                   // the facts' strings: library fact literals, wiring paths
	closures      map[uint32]model.KeyHash          // the group's closures' keys by ordinal (Function.Closures)
	state         map[trieID]bool                   // per trie node of the recorded solve: it holds a state-read or interior object (namesState)
	narrowed      map[model.OpIx]bool               // the ops link narrowed (Calls.Narrowed): a narrowed member read's base is of known classes
}

// Analyse derives one function's across facts from its body, its derived facts, link's rows of its calls and the
// catalogue rules of its library callees, charging w. Absent derived facts give Absent across facts with their
// reason.
func Analyse(f Function, calls Calls, lib *Library, w *work) (*model.AcrossFacts, error) {
	if f.Body == nil || f.Derived == nil {
		return nil, fmt.Errorf("%w: derive across of %x: no body or no derived facts", store.ErrCorrupt, f.Key[:4])
	}
	if h := f.Derived.Head; h.Status != model.DeriveComplete {
		return &model.AcrossFacts{Head: model.AcrossHead{Status: model.DeriveAbsent, Reason: h.Reason, Limit: h.Limit}}, nil
	}
	w0 := w.n
	a := newFn(f.Body, f.Derived, w)
	a.sem, a.closures, a.outside, a.narrowed = f.Sem, f.Closures, f.Outside, calls.Narrowed
	x := &model.AcrossFacts{}
	a.strs = model.NewInterner(&x.Strings)
	if err := a.gaps(calls, lib, &x.Gaps); err != nil {
		return nil, fmt.Errorf("derive across of %x: %w", f.Key[:4], err)
	}
	libRows, err := a.libraryRows(calls, lib)
	if err != nil {
		return nil, fmt.Errorf("derive across of %x: %w", f.Key[:4], err)
	}
	a.libraryAliases(calls, lib)
	a.libraryLocks(calls, lib)
	a.libraryReads(libRows, lib)
	a.libraryKeeps(calls, lib) // reads the loads libraryReads made (resultIs)
	a.eventReads(calls, lib)
	a.libRows = libRows
	recordLibrary(libRows, &x.Library, w)
	if err := a.libraryFacts(calls, lib, x); err != nil {
		return nil, fmt.Errorf("derive across of %x: %w", f.Key[:4], err)
	}
	a.storageLocals()
	if len(a.pt.rows) == 0 {
		// the first planning is then the one a second would make when the assumption holds (private_first.go)
		a.first = a.literalsFirst()
	}
	a.m = a.planMemory()
	if err := a.heldLocals(); err != nil {
		return nil, fmt.Errorf("derive across of %x: %w", f.Key[:4], err)
	}
	a.solve()
	switch some := a.exposure(); {
	case some && !a.guessed && a.first != nil && a.firstHolds(a.exp):
		// the first solve is the second's: its planning gave every access the exposure and owner decided
	case some || a.guessed || a.first != nil:
		// planned and solved again with the exposure decided; a first planning that assumed private literals the
		// solve did not decide private is planned again too (its sets are the ones the assumption left unchanged)
		a.pt = newPartitions(w)
		a.m = a.planMemory()
		a.solve()
	}
	a.first = nil
	a.decideGaps(calls, lib, &x.Gaps)
	items := a.wiringItems(calls, lib)
	if err := a.record(x, calls); err != nil {
		return nil, fmt.Errorf("derive across of %x: %w", f.Key[:4], err)
	}
	a.recordLibraryReads(libRows, &x.Library)
	a.recordWiring(x, items, lib)
	a.recordEffects(x, calls, lib)
	if err := a.recordEvents(x, calls, lib); err != nil {
		return nil, fmt.Errorf("derive across of %x: %w", f.Key[:4], err)
	}
	a.recordCalleePanics(x, calls, lib)
	a.recordNoUnwind(x)
	a.recordParts(x)
	a.recordPathParts(x, items)
	a.recordPaths(x)
	a.recordValues(calls, lib, x)
	x.Head = model.AcrossHead{Status: model.DeriveComplete, Work: w.n - w0}
	return x, nil
}

// newFn is the analysis state of body b with derived facts d, charging w: its block graph as derive placed its
// merges, and which ops control reaches.
func newFn(b *model.Body, d *model.Derived, w *work) *fn {
	a := &fn{b: b, w: w, tk: model.NewTypeKeys(&b.Syms, &b.Types, &b.TypeMembers, &b.Strings, &b.Lits), pt: newPartitions(w), d: d}
	a.flow = derive.FlowOf(b, d, w)
	a.inLoop = make([]bool, len(b.Blocks.Exit))
	for _, blk := range d.InLoops.Block {
		w.Add(1)
		if int(blk) < len(a.inLoop) {
			a.inLoop[blk] = true
		}
	}
	l := derive.LiveOf(b, d, a.flow, w)
	a.live, a.exits, a.opBlock = l.Ops, l.Exits, l.OpBlock
	a.recovered = recoveredBlock(b, d, w)
	if rb := a.recovered; rb >= 0 {
		// no edge enters it: control arrives from a panic anywhere, after a deferred call recovered it (recovered.go)
		a.exits[rb] = true
		for i := b.Blocks.Ops[rb].Off; i < b.Blocks.Ops[rb].Off+b.Blocks.Ops[rb].N; i++ {
			w.Add(1)
			a.live[i] = true
		}
	}
	return a
}
