package memgraph

import (
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// fileRole is one typed role of a file: a stated typed fact about
// one of the file's own callables. A file has a set of them; names never decide one.
type fileRole uint8

// File roles.
const (
	roleInvalid     fileRole = iota
	roleRouter               // a callable makes a wiring item of kind Router, Route, Group, With, Mount, Use, Serve or Match
	roleHandler              // a callable is the handler of an entry: a wiring item that is one, or an entry row
	roleMiddleware           // a callable is the handler of a Use or With item that mounts no router
	roleData                 // a callable holds a call labelled Store or Transaction
	roleClient               // a callable holds a call labelled Network that is no Serve item
	roleConfig               // a callable makes a configuration bind item
	roleMain                 // a callable is the program's entry point (the call layer's CallableMain)
	roleTestSupport          // every callable of the file is reached by tests only, each with a complete caller set
	// the stored roles: the file table's path conventions (discover.RoleConventions), one per
	// model.FileRoles bit (storedRoles)
	roleSample
	roleController
	roleService
	roleRepository
	roleModel
	roleDTO
	roleWorker
	roleComponent
	roleMigration
	roleModule
	roleUtility
	roleValidator
	roleCount
)

// fileRoleNames name the roles; main's is the callable role's own name (model.RoleMain), lower-cased; a stored
// role's is its model.FileRoles name, lower-cased.
var fileRoleNames = [...]string{"invalid", "router", "handler", "middleware", "data", "client", "config",
	strings.ToLower(model.RoleMain.String()), "test-support", "sample", "controller", "service", "repository", "model",
	"dto", "worker", "component", "migration", "module", "utility", "validator"}

func (r fileRole) String() string {
	if int(r) < len(fileRoleNames) {
		return fileRoleNames[r]
	}
	return "fileRole?"
}

// routerItems are the wiring kinds whose maker file is a router (a registration on, or the making of, a router).
var routerItems = map[model.WiringItemKind]bool{model.ItemRouter: true, model.ItemRoute: true, model.ItemGroup: true, model.ItemWith: true,
	model.ItemMount: true, model.ItemUse: true, model.ItemServe: true, model.ItemMatch: true}

// handlerEntry reports whether entry kind k is one the outside world invokes through a registration (a route, a
// served handler, an RPC, a message, a consumer, a scheduled job, a command…): not a main, an initialiser, a test or an
// exported callable.
func handlerEntry(k model.EntryKind) bool { return handlerEntries[k] }

var handlerEntries = map[model.EntryKind]bool{model.EntryHTTPRoute: true, model.EntryRPC: true, model.EntryMessage: true,
	model.EntryQuery: true, model.EntryBlockHook: true, model.EntryGenesis: true, model.EntryConsumer: true, model.EntryScheduled: true,
	model.EntryCommand: true, model.EntryModule: true, model.EntryUpgrade: true, model.EntryGovProposal: true, model.EntryProposer: true}

// The held attribute fileRole on file nodes: evaluated when tested, a join of rows the load already holds (the
// wiring items and their handler rows, the call labels, the call layer's main flag, the reach record), with no
// decision made at load. A role that holds is exact. Its absence is exact only where the facts it rests on are
// closed; otherwise the file's role set is open for that role (fileRoleOpen): the predicate on that role, and its
// negation, are undecided with a break, and a group puts the file in the groups of the roles it holds only.
func init() {
	registerAttrs(&heldAttr{Name: "fileRole", Carriers: kinds(KindFile), Joined: true,
		Vocab: func() map[string]uint32 {
			m := map[string]uint32{}
			for r := roleRouter; r < roleCount; r++ {
				m[r.String()] = uint32(r)
			}
			return m
		},
		Valid: func(v uint32) bool { return v > uint32(roleInvalid) && v < uint32(roleCount) },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] != KindFile {
				return
			}
			held, _ := gr.fileRoles(n)
			for r := roleRouter; r < roleCount; r++ {
				if held[r] {
					visit(uint32(r))
				}
			}
		},
		Open: func(gr *Graph, n uint32, vals []uint32) *undecided {
			if gr.Kinds[n] != KindFile {
				return nil
			}
			_, open := gr.fileRoles(n)
			for r := roleRouter; r < roleCount; r++ {
				if o := open[r]; o != nil && (vals == nil || slices.Contains(vals, uint32(r))) {
					return &undecided{kind: o.kind, reason: o.reason, detail: "fileRole " + r.String() + " is not decided: " + o.detail}
				}
			}
			return nil
		}})
}

// roleOpen is why a file's role is not decided where it does not hold.
type roleOpen struct {
	kind, detail string
	reason       model.Reason
}

// fileRolesOf are a file's roles as fileRoles computes them.
type fileRolesOf struct {
	held [roleCount]bool
	open [roleCount]*roleOpen
}

// fileRolesMemo holds each file's roles once computed: a file node is placed in every answer that holds it (its
// fileRole attribute shown), and its roles read every callable the file declares (ClickHouse: self-equality's 177k
// neighbour answers spent 204 of its 252 s computing again the roles of the same files). What they read is held at
// load, but for the wiring record (setWiring) and a publication load's reach join (joinReach), which forget them.
type fileRolesMemo struct {
	mu sync.Mutex
	of map[uint32]*fileRolesOf
}

// fileRoles are file node n's roles: those that hold, and per role that does not, why its absence is not decided
// (nil: decided), computed once (fileRolesMemo).
func (gr *Graph) fileRoles(n uint32) (held [roleCount]bool, open [roleCount]*roleOpen) {
	m := &gr.roles
	m.mu.Lock()
	if r, ok := m.of[n]; ok {
		m.mu.Unlock()
		return r.held, r.open
	}
	m.mu.Unlock()
	held, open = gr.computeFileRoles(n)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.of == nil {
		m.of = map[uint32]*fileRolesOf{}
	}
	m.of[n] = &fileRolesOf{held: held, open: open}
	gr.prof.Count("files' roles computed", 1) // the running unit's record: each file's once
	return held, open
}

// forgetFileRoles drops every file's roles computed so far: what they read has changed.
func (gr *Graph) forgetFileRoles() {
	gr.roles.mu.Lock()
	defer gr.roles.mu.Unlock()
	gr.roles.of = nil
}

// computeFileRoles are file node n's roles (fileRoles). The callables are the repository callables declared in the
// file (FamInFile).
func (gr *Graph) computeFileRoles(n uint32) (held [roleCount]bool, open [roleCount]*roleOpen) {
	var fns []uint32
	gr.Rev.Edges(n, FamInFile, func(e uint32) { fns = append(fns, gr.Rev.To[e]) })
	slices.Sort(fns)
	note := func(r fileRole, o *roleOpen) {
		if open[r] == nil {
			open[r] = o
		}
	}
	// callOpen: the calls of the file's callables may call code whose items and labels are not known
	callOpen := func(o *roleOpen) {
		for _, r := range []fileRole{roleRouter, roleData, roleClient, roleConfig} {
			note(r, o)
		}
	}
	// the file's own facts absent (its unit or the file failed): its callables are not held, so no role's absence is
	// decided there
	if bs := gr.absentBreaks(gr.absentFor([]uint32{n - gr.fileBase})); len(bs) > 0 {
		o := &roleOpen{kind: "absent", reason: bs[0].Reason, detail: "the file's facts are absent: " + bs[0].Detail}
		for r := roleRouter; r < roleCount; r++ {
			note(r, o)
		}
	}
	gr.storedFileRoles(n, &held, note)
	entryRows := gr.entryCallables()
	source := gr.g.Manifest.Files.Class[n-gr.fileBase] == model.CodeClassSource // test-support is a source file's role
	testOnly, anyFn := source, false
	for _, c := range fns {
		f := gr.fns[c]
		if f == nil {
			continue
		}
		anyFn = true
		if gr.cl.Nodes.Flags[c]&model.CallableMain != 0 {
			held[roleMain] = true
		}
		if f.absent {
			why := f.d.Head.Reason
			if f.d.Head.Status == model.DeriveComplete {
				why = f.x.Head.Reason
			}
			o := &roleOpen{kind: "absent", reason: absentOr(why), detail: "a callable's facts are absent"}
			callOpen(o)
			note(roleHandler, o)
			note(roleMiddleware, o)
		}
		u := gr.cl.Nodes.Unit[c]
		if int(u) >= len(gr.aggs) || gr.aggs[u] == nil {
			o := &roleOpen{kind: "absent", reason: absentOr(gr.aggWhy[u]), detail: "the unit's call labels are absent"}
			note(roleData, o)
			note(roleClient, o)
		}
		w := &f.x.Wiring
		serveAt := map[model.OpIx]bool{}
		wired := map[model.OpIx]bool{} // the calls with a wiring item: their catalogue rule is known
		for i := uint32(0); i < f.n[5]; i++ {
			k := w.Kind[i]
			wired[w.Op[i]] = true
			if routerItems[k] {
				held[roleRouter] = true
			}
			if k == model.ItemConfigBind {
				held[roleConfig] = true
			}
			if k == model.ItemServe {
				serveAt[w.Op[i]] = true
			}
		}
		for i, k := range f.b.Ops.Kind {
			if k != model.OpCall && k != model.OpOpaqueCall {
				continue
			}
			v := f.value(uint32(i))
			for _, l := range gr.labels[v] {
				switch {
				case l == model.LabelStore || l == model.LabelTransaction:
					held[roleData] = true
				case l == model.LabelNetwork && !serveAt[model.OpIx(i)]:
					held[roleClient] = true
				}
			}
			// a call whose callee code has no stored facts (an across gap: no rule, a missing dependency), whose
			// candidates are open, or whose callee is a function value from outside the function (an indirect call:
			// which code runs is the question's, it may be a library function), and that no label or wiring item
			// classifies: what it registers or touches is not known
			if gr.Flags[v]&(FlagGap|FlagOpenDispatch|FlagIndirect) != 0 && len(gr.labels[v]) == 0 && !wired[model.OpIx(i)] {
				callOpen(&roleOpen{kind: "no_rule", reason: gr.callOpenReason(v), detail: "a call of the file's callables runs code whose wiring and labels are not known"})
			}
		}
		// handler and middleware: the wiring items whose handler rows name the callable (a direct key, or the wiring
		// record's resolved function value), and the entry rows naming it
		gr.Rev.Edges(c, FamHandler, func(e uint32) {
			item := gr.Rev.To[e]
			iw, i, ok := gr.wiringOf(item)
			if !ok {
				return
			}
			switch k := iw.Kind[i]; {
			case handlerEntry(iw.Entry[i]):
				held[roleHandler] = true
			case k == model.ItemUse || k == model.ItemWith:
				mounts := false
				gr.Rev.Edges(item, FamMountedBy, func(uint32) { mounts = true })
				switch o := gr.mountsOpen(item); {
				case mounts:
				case o != nil:
					note(roleMiddleware, o)
				default:
					held[roleMiddleware] = true
				}
			}
		})
		for _, k := range entryRows[gr.cl.Nodes.Key[c]] {
			if handlerEntry(k) {
				held[roleHandler] = true
			}
		}
		switch {
		case gr.wiring.rec == nil:
			o := &roleOpen{kind: "absent", reason: recordAbsent(gr.wiring.absent), detail: "the generation holds no wiring record: handlers given as function values are not known"}
			note(roleHandler, o)
			note(roleMiddleware, o)
		case gr.registrable(c):
			o := &roleOpen{kind: "open_caller_set", reason: gr.callerReason(c), detail: "a callable's caller set is not complete: wiring outside the stored rows may register it"}
			note(roleHandler, o)
			note(roleMiddleware, o)
		}
		// test-support: reached by tests only, with a complete caller set
		switch {
		case !source:
		case gr.reach == nil:
			testOnly = false
			note(roleTestSupport, &roleOpen{kind: "absent", reason: recordAbsent(gr.reachAbsent), detail: "the generation holds no reach record"})
		case gr.reach.Reached[c]&^model.CallableTest != 0 || gr.reach.Reached[c] == 0 && gr.reach.Complete[c] != 0:
			// reached by a main, an initialiser or outside code; or by no test, its caller set complete (code outside
			// may still reach it through its callers, openReach: that is no test either)
			testOnly = false
		case gr.reach.Complete[c] == 0:
			testOnly = false
			note(roleTestSupport, &roleOpen{kind: "open_caller_set", reason: gr.callerReason(c), detail: "a callable reached by tests only has a caller set that is not complete"})
		case !gr.testOnlyClosed(c):
			// reached by tests only, its own caller set complete, but a caller of it, transitively, has one that is not
			// (openReach): code the index does not see may reach it, so tests only is not decided
			testOnly = false
			note(roleTestSupport, &roleOpen{kind: "open_caller_set", reason: model.ReasonOutsideCode,
				detail: "a callable reached by tests only may be reached by code the index does not see: a caller of it, transitively, has a caller set that is not complete"})
		}
	}
	if anyFn && testOnly && open[roleTestSupport] == nil {
		held[roleTestSupport] = true
	}
	for r := range open {
		if held[r] {
			open[r] = nil
		}
	}
	return held, open
}

// mountsOpen is why "wiring item n mounts no router" is not decided where no mounted-by row reaches it (nil: decided):
// the item's handler set is open (its handler may be a router value), or a maker's mounts are not all known (Nowhere
// Open: its router may be handed to this item).
func (gr *Graph) mountsOpen(n uint32) *roleOpen {
	x, ok := gr.wiringItem(n)
	if !ok {
		return nil // no record: fileRoles notes the record's absence
	}
	w := gr.wiring.rec
	if u := gr.wiringOpen("the item's handler set", w.HandlerCompl[x], w.HandlerReason[x], w.HandlerKind[x]); u != nil {
		return &roleOpen{kind: u.kind, reason: u.reason, detail: u.detail + ": its handler may be a router it mounts"}
	}
	for m, c := range w.Nowhere {
		if u := gr.wiringOpen("a router's mounts", c, w.NowhereReason[m], w.NowhereKind[m]); u != nil {
			return &roleOpen{kind: u.kind, reason: u.reason, detail: u.detail + ": it may be mounted by this item"}
		}
	}
	return nil
}

// registrable reports whether wiring the stored rows do not hold could register callable c: code outside the
// repository can name it, or a value of it reaches code without facts; for any other callable that is not an
// entry, its caller set is not complete. A main, an initialiser or a test the runtime calls has no caller in code:
// only a value of it could be registered, and the reach run says whether one escapes.
func (gr *Graph) registrable(c uint32) bool {
	fl := gr.cl.Nodes.Flags[c]
	switch {
	case fl&model.CallableOutside != 0:
		return true
	case fl&EntryFlags != 0:
		return gr.reach == nil || gr.reach.Escapes[c] != 0
	}
	return gr.callerSetOpen(c)
}

// callOpenReason is why a call's callee code is not known: its across gap or opaque reason, else open dispatch.
func (gr *Graph) callOpenReason(v uint32) model.Reason {
	if gr.Why[v] != model.ReasonInvalid {
		return gr.Why[v]
	}
	if gr.Flags[v]&(FlagOpenDispatch|FlagIndirect) != 0 {
		return model.ReasonOpenDispatch
	}
	return model.ReasonOutsideCode
}

// entryCallables are the entry kinds the manifest's entry rows name per callable key (built once).
func (gr *Graph) entryCallables() map[model.KeyHash][]model.EntryKind {
	h := &gr.wiring
	h.entriesOnce.Do(func() {
		e := &gr.g.Manifest.Entries
		h.entries = map[model.KeyHash][]model.EntryKind{}
		for i, k := range e.Entry {
			if c := e.Callable[i]; c != (model.KeyHash{}) && !slices.Contains(h.entries[c], k) {
				h.entries[c] = append(h.entries[c], k)
			}
		}
	})
	return h.entries
}
