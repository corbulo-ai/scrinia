package across

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// What derive across reads of link's rows of a body part's calls: per callable and call op the Open rows (a
// callee or dispatch node whose code the index has no facts of, with the row's reason), whether a row names a
// dispatch node, and the library callees closed rows name, with each library callee's identity (its package, receiver and name, as the catalogue keys it)
// and whether it is of the language's runtime. Nothing else of link is read: another function's facts never are.

// Links are one body part's outgoing link rows as derive across reads them.
type Links struct {
	LibCall  map[model.KeyHash]map[model.OpIx][]model.KeyHash // per callable and call op the library callees its closed rows name
	Open     map[model.KeyHash]map[model.OpIx][]OpenRow       // per callable and call op its Open rows
	Dispatch map[model.KeyHash]map[model.OpIx]bool            // per callable the call ops a row of names a dispatch node
	Callees  map[model.KeyHash]Callee                         // the library callees LibCall names, and the ruled repository callees Ruled names
	// Ruled are per callable and call op the repository callees whose identity the catalogue has rules of (a vendored
	// copy of a library: link names the callee): their wiring and effect roles apply at the call; their value hops
	// do not (the callee's body states them)
	Ruled map[model.KeyHash]map[model.OpIx][]model.KeyHash
	// Registered are per callable and call op the repository methods a library call calls on an operand (link's
	// EdgeKCallback rows into the repository): by reflection because a registration's filter selects them (Open,
	// ReasonReflection: testify's suite methods, net/rpc's served methods), or exactly, a method the library calls
	// through an interface (a registration's named methods, a summary's callback)
	Registered map[model.KeyHash]map[model.OpIx][]Registered
	// Library are per callable the call ops a call row of names a declaration outside the repository (of a library or
	// of a package the index could not resolve), Open or not: the result of such a call is made by a library.
	Library map[model.KeyHash]map[model.OpIx]bool
	// Narrowed are per callable the call ops a call row of is narrowed (model.AuxNarrowed): a member call on a value
	// of no established class whose callee rows link found from the classes its callers pass, so it is no call
	// through a value even where its callee operand is a member's value (an indirect call's form); and the member
	// read ops a field read row of is narrowed: a read of a member on such a value, whose base is an instance of the
	// classes a library rule passes it (no value of unknown type: unknownBase)
	Narrowed map[model.KeyHash]map[model.OpIx]bool
	// LibraryGlobals are per callable the package variable reads a row of names a declaration of a library (link's
	// EdgeVGlobalRead from a library unit): what such a read gives is a value the library made (its exported object)
	LibraryGlobals map[model.KeyHash]map[model.OpIx]bool
}

// Registered is one repository method a library call calls on its operand at Slot (link's EdgeKCallback row).
type Registered struct {
	Key       model.KeyHash
	Slot      uint32
	Reflected bool // found by reflection (an Open row): a registration's filter by prefix or shape selected it
	// Name is, for a method a names filter selected (catalog.MethodsNames), 1 + the ordinal of the name it was
	// selected by, with model.CallbackChainOpen when its class's chain of bases was not read to its end; 0 otherwise
	Name uint32
}

// Callee is a library callee as a closed row names it: its identity in the catalogue and whether its package is the
// runtime of the unit's language.
type Callee struct {
	Name    catalog.Callee
	Runtime bool
	// Assumed: link typed the callee at another version of its module's major line than the one required and
	// closed the row for its rule (model.AuxVersionAssumed): the rule's rows are marked LibVersionAssumed.
	Assumed bool
}

// OpenRow is one Open row of a call op: link's reason and the callee or dispatch node it names.
type OpenRow struct {
	Reason model.Reason
	Gap    Gap
}

// Gap is what an Open row names: a callee (its declaration key) or a dispatch node (its node key).
type Gap struct {
	Kind GapKind
	Ref  model.KeyHash
}

// GapKind is what an Open row names.
type GapKind uint8

// Gap kinds.
const (
	GapInvalid GapKind = iota // zero value; never used
	GapCallee                 // a callee whose code the index has no facts of
	GapNode                   // a dispatch node whose candidates are unknown
)

// gapKinds are what an Open row into each unit kind names.
var gapKinds = map[model.LinkUnitKind]GapKind{model.LinkUnitDispatch: GapNode, model.LinkUnitFallback: GapNode,
	model.LinkUnitRepo: GapCallee, model.LinkUnitLibrary: GapCallee, model.LinkUnitMissing: GapCallee, model.LinkUnitFailed: GapCallee}

// ReadLinks reads a body part's outgoing link tables; runtime reports whether a library package is the runtime of
// the unit's language. Rows are kept in table order: none is dropped. A library callee with no name row is corrupt
// (its catalogue identity would be a guess).
func ReadLinks(tabs []*model.LinkTable, runtime func(pkg string) bool, w derive.Charge) (*Links, error) {
	l := &Links{LibCall: map[model.KeyHash]map[model.OpIx][]model.KeyHash{}, Open: map[model.KeyHash]map[model.OpIx][]OpenRow{},
		Dispatch: map[model.KeyHash]map[model.OpIx]bool{}, Callees: map[model.KeyHash]Callee{},
		Registered: map[model.KeyHash]map[model.OpIx][]Registered{}, Ruled: map[model.KeyHash]map[model.OpIx][]model.KeyHash{},
		Library: map[model.KeyHash]map[model.OpIx]bool{}, Narrowed: map[model.KeyHash]map[model.OpIx]bool{},
		LibraryGlobals: map[model.KeyHash]map[model.OpIx]bool{}}
	for _, tb := range tabs {
		w.Add(1)
		str := func(x model.StrIx) string {
			if x == model.NoStr {
				return ""
			}
			return tb.Strings.At(x)
		}
		names := map[[2]uint32][2]string{} // (unit row, key row) → receiver and catalogue name (the overload key, else the name)
		for n := range tb.Names.Key {
			w.Add(1)
			names[[2]uint32{tb.Names.Unit[n], tb.Names.Key[n]}] = [2]string{str(tb.Names.Recv[n]), catalogueName(str(tb.Names.Name[n]), str(tb.Names.Overload[n]))}
		}
		e := &tb.Edges
		for n, k := range e.Kind {
			w.Add(1)
			if k == model.EdgeVFieldRead && e.Dst[n].Unit == 0 && e.Aux[n]&model.AuxNarrowed != 0 {
				// a member read on a parameter whose classes link fixed: its base is an instance of them
				fn := tb.Keys[e.Dst[n].Key]
				if l.Narrowed[fn] == nil {
					l.Narrowed[fn] = map[model.OpIx]bool{}
				}
				l.Narrowed[fn][model.OpIx(e.Dst[n].Sub)] = true
				continue
			}
			if k == model.EdgeVGlobalRead && e.Dst[n].Unit == 0 && tb.Units.Kind[e.Src[n].Unit] == model.LinkUnitLibrary {
				fn := tb.Keys[e.Dst[n].Key]
				if l.LibraryGlobals[fn] == nil {
					l.LibraryGlobals[fn] = map[model.OpIx]bool{}
				}
				l.LibraryGlobals[fn][model.OpIx(e.Dst[n].Sub)] = true
				continue
			}
			if e.Src[n].Unit == 0 && k == model.EdgeKCallback && tb.Units.Kind[e.Dst[n].Unit] == model.LinkUnitRepo &&
				(e.Reason[n] == model.ReasonReflection || e.Prov[n].Compl == model.CompletenessExact) {
				put(l.Registered, tb.Keys[e.Src[n].Key], model.OpIx(e.Src[n].Sub),
					Registered{Key: tb.Keys[e.Dst[n].Key], Slot: e.Aux[n], Reflected: e.Reason[n] == model.ReasonReflection, Name: e.Dst[n].Sub})
				continue
			}
			if e.Src[n].Unit != 0 || k != model.EdgeKStatic && k != model.EdgeKInterface && k != model.EdgeKFuncValue ||
				e.Aux[n]&(model.AuxCreation|model.AuxIterate) != 0 {
				// a value edge, a row of another unit's call, the creation of a function value (no call), or a range
				// over a function (its iteration op is already an other-code node)
				continue
			}
			du := e.Dst[n].Unit
			dk := tb.Units.Kind[du]
			gk, ok := gapKinds[dk]
			if !ok {
				continue // an opaque call's row: the opaque op is the gap
			}
			fn, op, dst := tb.Keys[e.Src[n].Key], model.OpIx(e.Src[n].Sub), tb.Keys[e.Dst[n].Key]
			if e.Aux[n]&model.AuxNarrowed != 0 {
				if l.Narrowed[fn] == nil {
					l.Narrowed[fn] = map[model.OpIx]bool{}
				}
				l.Narrowed[fn][op] = true
			}
			if dk == model.LinkUnitLibrary || dk == model.LinkUnitMissing {
				if l.Library[fn] == nil {
					l.Library[fn] = map[model.OpIx]bool{}
				}
				l.Library[fn][op] = true
			}
			if dk == model.LinkUnitDispatch {
				if l.Dispatch[fn] == nil {
					l.Dispatch[fn] = map[model.OpIx]bool{}
				}
				l.Dispatch[fn][op] = true
			}
			open := e.Prov[n].Compl == model.CompletenessOpen
			if open {
				put(l.Open, fn, op, OpenRow{Reason: e.Reason[n], Gap: Gap{Kind: gk, Ref: dst}})
			}
			if dk == model.LinkUnitRepo {
				if nm, ruled := names[[2]uint32{du, e.Dst[n].Key}]; ruled { // a repository callee the catalogue rules
					l.Callees[dst] = Callee{Name: catalog.Callee{Pkg: str(tb.Units.Path[du]), Recv: nm[0], Name: nm[1]}}
					put(l.Ruled, fn, op, dst)
				}
				continue
			}
			// a library callee is named for its closed rows, for an Open row resting on a declared type the run time
			// does not check (value numbering states such a call by its callee when its operands are proven primitive:
			// values_calls.go), and for an Open row whose method the lookup names but whose bounds rest on a type no
			// shape states the impls of (MissingDependency: diesel's `.filter(…)` on a Filter<…> projection): the
			// rules' operand roles are read at such a call as its labels are (effects.go)
			if dk == model.LinkUnitMissing && open && e.Reason[n] == model.ReasonMissingDependency {
				// a function of a package whose code is not here, named as the program imports it: its rule's roles are read as the
				// call's labels are (effects.go); no name row, no rule
				if nm, named := names[[2]uint32{du, e.Dst[n].Key}]; named {
					l.Callees[dst] = Callee{Name: catalog.Callee{Pkg: str(tb.Units.Path[du]), Recv: nm[0], Name: nm[1]}}
				}
				continue
			}
			if dk != model.LinkUnitLibrary || open && e.Reason[n] != model.ReasonUncheckedType && e.Reason[n] != model.ReasonMissingDependency {
				continue
			}
			nm, ok := names[[2]uint32{du, e.Dst[n].Key}]
			if !ok {
				return nil, fmt.Errorf("%w: library callee %x has no name row", store.ErrCorrupt, dst[:4])
			}
			pkg := str(tb.Units.Path[du])
			l.Callees[dst] = Callee{Name: catalog.Callee{Pkg: pkg, Recv: nm[0], Name: nm[1]}, Runtime: runtime(pkg),
				Assumed: e.Aux[n]&model.AuxVersionAssumed != 0}
			if !open {
				put(l.LibCall, fn, op, dst)
			}
		}
	}
	return l, nil
}

// Of is the rows of callable fn's calls.
func (l *Links) Of(fn model.KeyHash) Calls {
	return Calls{LibCall: l.LibCall[fn], Open: l.Open[fn], Dispatch: l.Dispatch[fn], Callees: l.Callees, Registered: l.Registered[fn],
		Ruled: l.Ruled[fn], Library: l.Library[fn], Narrowed: l.Narrowed[fn], LibraryGlobals: l.LibraryGlobals[fn]}
}

func put[V any](m map[model.KeyHash]map[model.OpIx][]V, fn model.KeyHash, op model.OpIx, v V) {
	if m[fn] == nil {
		m[fn] = map[model.OpIx][]V{}
	}
	m[fn][op] = append(m[fn][op], v)
}

// catalogueName is the name a declaration's catalogue rules are keyed by: its overload key when the language states
// one (model.LinkNames.Overload), else its declared name.
func catalogueName(name, overload string) string {
	if overload != "" {
		return overload
	}
	return name
}
