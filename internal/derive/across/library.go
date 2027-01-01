package across

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Library is the catalogue's rules of library callees as derive across reads them, validated once: a
// library callee's facts are its rule's, never a summary computed from the library's code; a callee with no rule
// stating its behaviour is a typed gap at the call.
type Library struct {
	cat   *catalog.Catalog
	rules map[catalog.Callee]*Rule
	// routers are the catalogue's router types, by package and type name: the receiver types of its rules that
	// register on, or derive a router from, their receiver. routerKey is their digest (a part and a group key on it:
	// which calls hand a router to other code depends on the whole set, not on one lookup).
	routers   map[[2]string]bool
	routerKey [32]byte
	// cells are the catalogue's declared cells by the key a rule's row carries (the field key of the cell's name):
	// whether the cell is element-like. Their names and kinds are part of routerKey.
	cells map[model.KeyHash]bool
	// cellFields are, for a declared cell that is a real field of a library type, the field's declaration key: the
	// cell variable the repository's own accesses of the field use.
	cellFields map[model.KeyHash]model.StableKey
	// rejection is the cell a rejection reason is held in (catalog.Cell.Rejection), by its row key, and the package and
	// name of its owner type; rejectionKey zero when the catalogue declares none
	rejectionKey             model.KeyHash
	rejectionPkg, rejectType string
	// notApplied are the rules stating a form no stored row holds yet, in catalogue order (applied without the
	// relations it leaves out, or not at all); unapplied their callees: a call of one is a NotBuilt gap (such a rule fails alone, never the library).
	notApplied []NotApplied
	unapplied  map[catalog.Callee]bool
	// bases are the rules whose key rests on other evidence than an exact identity (catalog.Entry.Basis: a test
	// runner's injected globals, a convention): an entry their wiring makes carries it.
	bases map[model.RuleRef]model.Basis
	// tablePkgs are the packages whose members a table rule types (catalog.TableRule.Row): a member write of any other
	// package matches no table rule, which a body decides per field symbol, never per write (tableSyms).
	tablePkgs map[string]bool
}

// NotApplied is a rule derive across does not apply in full because a form it states has no stored row yet: every
// call it would match is a gap with reason NotBuilt, and the run reports the rule with each form. A rule whose only
// such forms are relations a call can be applied without (catalog.Entry.AtCall) is applied without them.
type NotApplied struct {
	Rule   model.RuleRef
	Callee catalog.Callee // the rule's callee; zero for a member rule (no call matches one)
	What   string         // the rule, as reports name it: its package, key and source
	Forms  []string       // each form no stored row holds
}

// routerKinds are the wiring kinds whose receiver is a router (or a route carrying one).
var routerKinds = map[catalog.WiringKind]bool{catalog.WireRoute: true, catalog.WireGroup: true, catalog.WireWith: true,
	catalog.WireMount: true, catalog.WireUse: true, catalog.WireSub: true, catalog.WireMatch: true}

// Rule is one library callee's rules as derive across reads them: its value relations (the kept summary) and its
// concurrency events.
type Rule struct {
	Summary *catalog.Summary
	Ref     model.RuleRef // the rule stating the summary
	Events  []EventRule
	Wiring  []WiringRule // its wiring rules: what a call of it registers
	// Contract: the summary is an interface method's contract, stated at a call through the interface.
	Contract bool
	// Labels are the labels its rules give a call of it; Roles what its operands are to the effect, each with the
	// rule naming it; RolesComplete: a rule says every operand with a role is listed; ContractRolesComplete: a
	// Contract rule says so (what a call through the interface reads).
	Labels                []LabelRule
	Roles                 []RoleRule
	RolesComplete         bool
	ContractRolesComplete bool
	// Access is how the direction of each directional label is decided, with the rule stating it.
	Access []AccessRule
	// Where, when set, is the rule whose labels depend on an operand of the call (catalog.LabelsWhere)
	Where *catalog.Entry
	// TextLabels are the labels a call carries where an operand is written with a literal text, with the rule
	// stating each (catalog.TextLabel).
	TextLabels []TextLabelRule
}

// TextLabelRule is one text label of a callee with the rule stating it; Contract as LabelRule's.
type TextLabelRule struct {
	TextLabel catalog.TextLabel
	Ref       model.RuleRef
	Contract  bool
}

// AccessRule is one access form of a callee with the rule stating it; Contract as LabelRule's.
type AccessRule struct {
	Access   catalog.Access
	Ref      model.RuleRef
	Contract bool
}

// EventRule is one concurrency event of a callee with the rule stating it.
type EventRule struct {
	catalog.Event
	Ref model.RuleRef
}

// LabelRule is one label of a callee with the rule giving it; Contract: that rule is an interface method's contract,
// so the label holds at a call through the interface too.
type LabelRule struct {
	Label    model.LabelKind
	Ref      model.RuleRef
	Contract bool
}

// RoleRule is one operand role of a callee with the rule naming it; Variadic: the role holds for every argument
// from At.
type RoleRule struct {
	Role     catalog.OperandRole
	Variadic bool
	Ref      model.RuleRef
	Contract bool // the rule naming it is an interface method's contract
}

// NewLibrary reads the catalogue's rules by callee and validates them: every malformed rule is reported as an error;
// a rule stating a form no stored row holds is not applied and is listed (NotApplied), never failing the library.
func NewLibrary(cat *catalog.Catalog) (*Library, error) {
	l := &Library{cat: cat, rules: map[catalog.Callee]*Rule{}, routers: map[[2]string]bool{}, cells: map[model.KeyHash]bool{},
		cellFields: map[model.KeyHash]model.StableKey{}, unapplied: map[catalog.Callee]bool{}, bases: map[model.RuleRef]model.Basis{},
		tablePkgs: map[string]bool{}}
	w := &work{max: uint64(capacity.Constant(capacity.AcrossReadWork))}
	var errs []error
	var cellNames []string
	for _, p := range cat.Packages() {
		w.Add(1)
		for _, t := range p.Tables {
			w.Add(1)
			l.tablePkgs[t.Row.Pkg] = true
		}
		for _, cl := range p.Cells {
			w.Add(1)
			l.cells[catalog.Key("field:"+cl.Name)] = cl.Element
			field := ""
			if f := cl.Field; f != nil {
				l.cellFields[catalog.Key("field:"+cl.Name)] = model.StableKey{Package: f.Pkg, Receiver: f.Type, Name: f.Name}
				field = f.Pkg + "." + f.Type + "." + f.Name
			}
			if cl.Rejection {
				l.rejectionKey = catalog.Key("field:" + cl.Name)
				l.rejectionPkg, l.rejectType = cl.Owner()
				field += " rejection"
			}
			cellNames = append(cellNames, fmt.Sprintf("cell %s %v %s", cl.Name, cl.Element, field))
		}
		for i := range p.Members {
			w.Add(1)
			m := &p.Members[i]
			if memberHeld(m, w) {
				continue
			}
			l.notApplied = append(l.notApplied, NotApplied{Rule: m.RuleRef(), What: fmt.Sprintf("%s %s (%s)", p.Name, m.Member, m.Source),
				Forms: []string{"a member read, which no across row reads yet"}})
		}
		for i := range p.Entries {
			w.Add(1)
			e := &p.Entries[i]
			kept, dropped, refused, err := validRule(e, w)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s rule %s (%s): %w", p.Name, e.Callee, e.Source, err))
				continue
			}
			if len(refused) > 0 || len(dropped) > 0 {
				l.notApplied = append(l.notApplied, NotApplied{Rule: e.RuleRef(), Callee: e.Callee,
					What: fmt.Sprintf("%s rule %s (%s)", p.Name, e.Callee, e.Source), Forms: append(refused, dropped...)})
				l.unapplied[e.Callee] = true
			}
			if len(refused) > 0 {
				continue
			}
			if e.Summary == nil && len(e.Events) == 0 && len(e.Wiring) == 0 && len(e.Labels) == 0 && len(e.Roles) == 0 && len(e.Access) == 0 {
				continue
			}
			r, ok := l.rules[e.Callee]
			if !ok {
				r = &Rule{}
				l.rules[e.Callee] = r
			}
			if e.Summary != nil {
				// the catalogue keeps one summary per callee (catalog.New); a rule applied without the relations no row
				// holds yet keeps the rest (catalog.Entry.AtCall), and its calls are NotBuilt gaps
				r.Summary, r.Ref, r.Contract = kept, e.RuleRef(), e.Contract
			}
			if e.Basis != model.BasisInvalid && e.Basis != model.BasisCatalogue {
				l.bases[e.RuleRef()] = e.Basis
			}
			for _, ev := range e.Events {
				w.Add(1)
				r.Events = append(r.Events, EventRule{Event: ev, Ref: e.RuleRef()})
			}
			for _, lb := range e.Labels {
				w.Add(1)
				r.Labels = append(r.Labels, LabelRule{Label: lb, Ref: e.RuleRef(), Contract: e.Contract})
			}
			if e.Where != nil {
				r.Where = e
			}
			for n, role := range e.Roles {
				w.Add(1)
				r.Roles = append(r.Roles, RoleRule{Role: role, Variadic: e.RolesVariadic && n == len(e.Roles)-1, Ref: e.RuleRef(),
					Contract: e.Contract})
			}
			for _, ac := range e.Access {
				w.Add(1)
				r.Access = append(r.Access, AccessRule{Access: ac, Ref: e.RuleRef(), Contract: e.Contract})
			}
			for _, tl := range e.TextLabels {
				w.Add(1)
				r.TextLabels = append(r.TextLabels, TextLabelRule{TextLabel: tl, Ref: e.RuleRef(), Contract: e.Contract})
			}
			r.RolesComplete = r.RolesComplete || e.RolesComplete
			r.ContractRolesComplete = r.ContractRolesComplete || e.Contract && e.RolesComplete
			for _, wr := range e.Wiring {
				w.Add(1)
				r.Wiring = append(r.Wiring, WiringRule{Wiring: wr, Ref: e.RuleRef()})
				if routerKinds[wr.Kind] && e.Callee.Recv != "" && !wr.DefaultRouter {
					l.routers[[2]string{e.Callee.Pkg, e.Callee.Recv}] = true
				}
			}
		}
	}
	errs = append(errs, l.undeclaredCells(w)...)
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	if w.Over() {
		return nil, fmt.Errorf("library rules: reading them passed the AcrossReadWork fuse (%d units)", w.n)
	}
	names := make([]string, 0, len(l.routers))
	for k := range l.routers {
		w.Add(1)
		names = append(names, k[0]+"\x00"+k[1])
	}
	sort.Strings(names)
	sort.Strings(cellNames)
	var roots []string // the root router types decide AcrossWiring.RootRouter: part of the key
	for _, p := range l.cat.Packages() {
		w.Add(1)
		for _, t := range p.RootRouters {
			w.Add(1)
			roots = append(roots, "root\x00"+t.Pkg+"\x00"+t.Name)
		}
	}
	sort.Strings(roots)
	l.routerKey = sha256.Sum256([]byte(strings.Join(append(append(names, cellNames...), roots...), "\x01")))
	return l, nil
}

// RootRouterType reports whether every value of named type (pkg, name) is a root router (catalog.Catalog.RootRouterType).
func (l *Library) RootRouterType(pkg, name string) bool { return l.cat.RootRouterType(pkg, name) }

// undeclaredCells are the errors of rules whose result contract names a cell (catalog.Result.Cell), aliases or points
// at a cell below an input (an Alias or Points field below it), or shares one (Result.Shared), that no package
// declares: the contract would name no variable.
func (l *Library) undeclaredCells(w *work) []error {
	var bad []string
	for callee, r := range l.rules {
		w.Add(1)
		if r.Summary == nil {
			continue
		}
		for _, res := range r.Summary.Results {
			w.Add(1)
			if _, ok := l.cells[catalog.Key("field:"+res.Cell)]; res.Cell != "" && !ok {
				bad = append(bad, fmt.Sprintf("%s: result %d names cell %s, which no package declares", callee, res.Slot, res.Cell))
			}
			for _, a := range []*catalog.Endpoint{res.Alias, res.Points} {
				w.Add(1)
				if a != nil && a.Field != "" && a.Below {
					if _, ok := l.cells[catalog.Key("field:"+a.Field)]; !ok && catalog.ValidCellName(a.Field) {
						bad = append(bad, fmt.Sprintf("%s: result %d names cell %s below an input, which no package declares", callee, res.Slot, a.Field))
					}
				}
			}
			if sh := res.Shared; sh != nil {
				if _, ok := l.cells[catalog.Key("field:"+sh.Cell)]; !ok {
					bad = append(bad, fmt.Sprintf("%s: result %d shares cell %s, which no package declares", callee, res.Slot, sh.Cell))
				}
			}
		}
	}
	sort.Strings(bad)
	out := make([]error, len(bad))
	for i, b := range bad {
		w.Add(1)
		out[i] = errors.New("library rules: " + b)
	}
	return out
}

// validRule checks what derive across reads of a rule beyond catalog.Entry's own validation (its endpoints lie
// inside the signature). Malformed, an error: a wiring of a kind that neither makes a wiring item nor is stated to
// make none (unmadeKinds), a value relation that does not state how the value passes. How it applies at a call is
// catalog.Entry.AtCall (the one decision link's signature reading, Unstored, shares): the summary kept, the
// relations left out (dropped) and the forms that keep the rule out (refused).
func validRule(e *catalog.Entry, w *work) (kept *catalog.Summary, dropped, refused []string, err error) {
	var errs []error
	for i, wr := range e.Wiring {
		w.Add(1)
		_, item := itemKinds[wr.Kind]
		_, unmade := unmadeKinds[wr.Kind]
		if !wr.Deferred(e.Callee.Recv != "") && !item && !unmade {
			errs = append(errs, fmt.Errorf("wiring %d: kind %d is neither a wiring item nor a kind stated to make none", i, wr.Kind))
		}
	}
	if e.Summary != nil {
		for _, f := range e.Summary.Flows {
			w.Add(1)
			if f.How == 0 {
				errs = append(errs, fmt.Errorf("a hop from %v to %v lacks its operation kind", f.From, f.To))
			}
		}
	}
	kept, dropped, refused = e.AtCall()
	return kept, dropped, refused, errors.Join(errs...)
}

// NotApplied lists the rules derive across does not apply, in catalogue order, with the forms that keep each out.
func (l *Library) NotApplied() []NotApplied { return l.notApplied }

// Basis is the evidence the key of the rule ref names rests on (catalog.Entry.Basis): Catalogue for an exact
// identity.
func (l *Library) Basis(ref model.RuleRef) model.Basis {
	if b, ok := l.bases[ref]; ok {
		return b
	}
	return model.BasisCatalogue
}

// Unapplied reports whether a rule of callee c is not applied in full: a call of c is a NotBuilt gap.
func (l *Library) Unapplied(c catalog.Callee) bool { return l.unapplied[c] }

// Rule is callee c's rule (nil when no rule states its behaviour) and the digest of the catalogue lookup, a miss
// included: a group keys on it, so a changed rule or a new rule matching a recorded miss redoes the groups that
// looked it up.
//
// A member no rule names is ruled by its type's rule for every member (catalog.EveryMember); a group records that
// lookup too (Lookups).
func (l *Library) Rule(c catalog.Callee) (*Rule, model.KeyHash) {
	d := l.cat.Digest(catalog.Key(c.String()))
	if r, ok := l.rules[c]; ok {
		return r, d
	}
	if e, ok := l.cat.EveryMember(c); ok {
		return l.rules[e], d
	}
	return nil, d
}

// Lookups records in into the catalogue lookups callee c's rule (Rule) reads, hits and misses: its own key and, for a
// member of a type, the key of the type's rule for every member, each with its digest.
func (l *Library) Lookups(c catalog.Callee, into map[model.KeyHash]model.KeyHash) {
	k := catalog.Key(c.String())
	into[k] = l.cat.Digest(k)
	if c.Recv != "" && c.Name != "" {
		every := catalog.EveryMemberKey(c)
		into[every] = l.cat.Digest(every)
	}
}

// Method is the rule of the method c a call names by its declared type (methodCallee), nil when none. The type may be a copy of a
// library's in the checkout, whose identity is its file's path: the rule is found by the name the library publishes it under.
func (l *Library) Method(c catalog.Callee) *Rule {
	r, _ := l.Rule(l.cat.Canonical(c))
	return r
}

// MethodLookups records in into the lookups Method makes for c: the names published for c's package, a miss included, so that a
// copy that gets a name later has its calls derived again, and the rule's.
func (l *Library) MethodLookups(c catalog.Callee, into map[model.KeyHash]model.KeyHash) {
	names := catalog.PublishedKey(c.Pkg)
	into[names] = l.cat.Digest(names)
	l.Lookups(l.cat.Canonical(c), into)
}

// Table is the table rule of member m (nil when none) and the digest of the lookup of m's package's table rules, a
// miss included (catalog.TablesKey): a group keys on it.
func (l *Library) Table(m catalog.Member) (*catalog.TableRule, model.KeyHash) {
	return l.cat.Table(m), l.cat.Digest(catalog.TablesKey(m.Pkg))
}

// Names are the name rules of a declared name (catalog.NameRule), and the digest of every name rule
// (catalog.NamesKey), a miss included: a part records it once.
func (l *Library) Names(name string) ([]*catalog.NameRule, model.KeyHash) {
	return l.cat.Names(name), l.cat.Digest(catalog.NamesKey())
}

// Interface is the entry interface of identity pkg.name (catalog.EntryInterface), nil when none, and the digest of
// every entry interface (catalog.InterfacesKey), a miss included: a part records it once.
func (l *Library) Interface(pkg, name string) (*catalog.EntryInterface, model.KeyHash) {
	return l.cat.Interface(pkg, name), l.cat.Digest(catalog.InterfacesKey())
}

// Convention is the convention entry interface of an interface named name, nil when none.
func (l *Library) Convention(name string) *catalog.EntryInterface { return l.cat.Convention(name) }

// OtherMajor is the entry interface of pkg.name at another major version of its module (catalog.Catalog.OtherMajor).
func (l *Library) OtherMajor(pkg, name string) *catalog.EntryInterface {
	return l.cat.OtherMajor(pkg, name)
}

// PackageInterfaces are the entry interfaces and handler types of package pkg at any major version
// (catalog.Catalog.PackageInterfaces).
func (l *Library) PackageInterfaces(pkg string) []*catalog.EntryInterface {
	return l.cat.PackageInterfaces(pkg)
}

// Forks are the fork entry interfaces pkg.name may be a framework's own interface of (catalog.Catalog.Forks).
func (l *Library) Forks(pkg, name string) []catalog.ForkMatch { return l.cat.Forks(pkg, name) }

// Reason is why a library callee of a call has no facts: the reason of link's Open row naming it (a stub of
// another version, a missing dependency); else Runtime for a callee of the language's runtime with no rule; else
// OutsideCode.
func (l *Library) Reason(open *OpenRow, runtime bool) model.Reason {
	switch {
	case open != nil:
		return open.Reason
	case runtime:
		return model.ReasonRuntime
	}
	return model.ReasonOutsideCode
}

// memberHeld reports whether every form member rule m states is held by link's stored rows, which apply member rules
// without an across row: its labels (label rows), its input source (the aggregate portion's input read rows), an
// environment read keyed by the member (key-read rows) and a request value read of the member's own input source
// (the input read row: a request value read makes no wiring item, unmadeKinds, as a call's is its External). Any
// other wiring is a form no stored row holds.
func memberHeld(m *catalog.MemberRule, w *work) bool {
	for _, r := range m.Wiring {
		w.Add(1)
		switch {
		case r.Kind == catalog.WireConfigEnv && r.KeyIsMember:
		case r.Kind == catalog.WireRequestParam && m.Input != model.InputInvalid && r.Source == m.Input:
		default:
			return false
		}
	}
	return true
}
