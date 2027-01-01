package pipeline

import (
	"fmt"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// summaryPackageID is the framework id of the run's summary package: no catalogue package declares it.
const summaryPackageID model.FrameworkID = 65000

// summaryPackage is the run's library summaries as one catalogue package (kind Summary, basis Derived): an entry per
// summarised callee and version no rule of cat states (§3 precedence: a rule wins) that states something — a complete
// summary, or one with a flow, a write, a callback, an effect or a panic (an open summary stating nothing leaves the
// call to its declaration, open). Of a callee whose rules state its effects alone (labelsAlone), with what its arguments are to them where a
// rule says it leaves the rest (catalog.Entry Beside), the summary states all but the effects. Each entry holds for the summarised version alone.
func summaryPackage(sums []*lang.LibrarySummary, cat *catalog.Catalog) *catalog.Package {
	p := &catalog.Package{ID: summaryPackageID, Name: "library summaries", Kind: catalog.PackageSummary}
	for _, s := range sums {
		c := s.Callable
		// a rule holding at the summarised version wins: the lookup names the version, so a callee with rule sets for
		// several ranges (reqwest's 0.12.28 hand rules and 0.13.5 hunted ones) is ruled at a version one of them holds
		callee := catalog.Callee{Pkg: c.Pkg, Recv: c.Recv, Name: c.Name}
		rules := cat.LookupAt(callee, c.Library.Version).Entries
		if slices.ContainsFunc(rules, func(e *catalog.Entry) bool { return !labelsAlone(e) }) {
			continue
		}
		if !s.Complete() && len(s.Flows)+len(s.Writes)+len(s.Callbacks)+len(s.Effects) == 0 && !s.Panics {
			continue
		}
		e, err := summaryEntry(s)
		if len(rules) > 0 {
			e.Labels, e.Roles = nil, nil // the rules' to state
			if cat.Named(callee) != callee {
				// the rules name the callee as it is published, and a lookup of the declaration ends at an entry of its own
				// (Catalog.Named): this one, which states what they do
				for _, r := range rules {
					e.Labels = append(e.Labels, r.Labels...)
					if r.Beside {
						e.Roles, e.RolesVariadic, e.Where = append(e.Roles, r.Roles...), e.RolesVariadic || r.RolesVariadic, r.Where
					}
				}
			}
		}
		if err == nil {
			// the rule is checked alone (the catalogue's own validation): one the catalogue refuses fails this
			// callable alone — its summary is open, its call stays its declaration's, the run carries on
			_, err = catalog.New(&catalog.Package{ID: summaryPackageID, Name: p.Name, Kind: catalog.PackageSummary, Entries: []catalog.Entry{e}})
		}
		if err != nil {
			s.Open = append(s.Open, lang.SummaryOpen{Reason: model.ReasonNotBuilt, About: "no catalogue rule states this summary: " + err.Error()})
			sort.Slice(s.Open, func(i, j int) bool {
				return s.Open[i].Reason < s.Open[j].Reason || s.Open[i].Reason == s.Open[j].Reason && s.Open[i].About < s.Open[j].About
			})
			continue
		}
		p.Entries = append(p.Entries, e)
	}
	return p
}

// labelsAlone reports whether entry e states its callee's effects and nothing else: what the callee does with values, what it
// invokes and whether it returns are then its summary's to say (a logging function's rule says that it logs). A rule that says so itself
// (Beside) may state the roles of the arguments too.
func labelsAlone(e *catalog.Entry) bool {
	return (len(e.Labels) > 0 && len(e.Roles) == 0 || e.Beside) && e.Summary == nil && len(e.Access) == 0 && len(e.TextLabels) == 0 && len(e.Events) == 0 && len(e.Wiring) == 0 &&
		len(e.ResultTypes) == 0 && len(e.ModulePaths) == 0 && !e.Catches && e.Exit == model.LeaveInvalid
}

// endpoint is input in as a catalogue endpoint.
func endpoint(in int32) (catalog.Endpoint, error) {
	if in == model.InputReceiver {
		return catalog.Recv(), nil
	}
	i, err := model.U8(in, "a library summary's input")
	if err != nil {
		return catalog.Endpoint{}, err
	}
	return catalog.Arg(i), nil
}

// summaryEntry is summary s as the callee's catalogue entry: its flows to results, its writes (from an input: a flow
// to the input; from none: a write), its callbacks (invoked before it returns, any number of times, unless later),
// its panics and whether it never returns, its effects as labels with the operand roles of the inputs they are about.
func summaryEntry(s *lang.LibrarySummary) (catalog.Entry, error) {
	c := s.Callable
	u8 := func(n int, what string) (uint8, error) {
		v, err := model.U8(n, what)
		if err != nil {
			return 0, fmt.Errorf("library summary of %s.%s: %w", c.Pkg, c.Name, err)
		}
		return v, nil
	}
	params, err := u8(s.Params, "parameters")
	if err != nil {
		return catalog.Entry{}, err
	}
	results, err := u8(s.Results, "results")
	if err != nil {
		return catalog.Entry{}, err
	}
	// result is a result slot the summary names: one of the callee's declared results
	result := func(slot int32) (uint8, error) {
		if slot < 0 || int(slot) >= s.Results {
			return 0, fmt.Errorf("library summary of %s.%s names result %d of %d declared", c.Pkg, c.Name, slot, s.Results)
		}
		return u8(int(slot), "results")
	}
	sm := &catalog.Summary{Params: params, Variadic: s.Variadic, NResults: results, Complete: s.Complete(), Panics: s.Panics, NoReturn: s.NoReturn}
	for _, f := range s.Flows {
		from, err := endpoint(f.From)
		if err != nil {
			return catalog.Entry{}, err
		}
		to, err := result(f.To)
		if err != nil {
			return catalog.Entry{}, err
		}
		how := catalog.HowDerived
		if f.How == model.HowCopy {
			how = catalog.HowCopy
		}
		sm.Flows = append(sm.Flows, catalog.Flow{From: from, To: catalog.Res(to), How: how})
	}
	for _, w := range s.Writes {
		below, err := endpoint(w.Below)
		if err != nil {
			return catalog.Entry{}, err
		}
		if w.From == model.InputNone {
			sm.Writes = append(sm.Writes, below)
			continue
		}
		from, err := endpoint(w.From)
		if err != nil {
			return catalog.Entry{}, err
		}
		sm.Flows = append(sm.Flows, catalog.Flow{From: from, To: below, How: catalog.HowDerived})
	}
	// One catalogue callback per invoked input (a rule lists a function once), of a method of the callee's own package
	// or a function value: a summary's invocations of one input
	// merge — before it returns unless one is later; a parameter keeps the first input it is handed; the results reach
	// what any invocation's reach. What the merged callback cannot state (a second method of the input, a parameter
	// handed a second input) makes the rule incomplete; the stored summary keeps every invocation.
	byInput := map[int32]int{}
	for _, cb := range s.Callbacks {
		if m := cb.Method; m != nil && (m.Pkg != c.Pkg || m.Recv == "") {
			// link resolves a rule's callback method in the packages the calling unit names (its touches): the
			// callee's own package is one, another package need not be; a method of an unnamed interface (a type
			// assertion to an interface literal) has no type a rule can name — the rule states this invocation
			// nowhere, and is not complete
			sm.Complete = false
			continue
		}
		fn, err := endpoint(cb.Input)
		if err != nil {
			return catalog.Entry{}, err
		}
		i, seen := byInput[cb.Input]
		if !seen {
			i = len(sm.Callbacks)
			byInput[cb.Input] = i
			x := catalog.Callback{Function: fn, When: catalog.WhenEach}
			if m := cb.Method; m != nil {
				x.Method = &catalog.Callee{Pkg: m.Pkg, Recv: m.Recv, Name: m.Name}
			}
			sm.Callbacks = append(sm.Callbacks, x)
		}
		x := &sm.Callbacks[i]
		if seen && (x.Method == nil) != (cb.Method == nil) || seen && x.Method != nil &&
			*x.Method != (catalog.Callee{Pkg: cb.Method.Pkg, Recv: cb.Method.Recv, Name: cb.Method.Name}) {
			sm.Complete = false
		}
		if cb.Later {
			x.When = catalog.WhenRepeated
		}
		for _, a := range cb.Args {
			for int(a.Param) >= len(x.Params) {
				x.Params = append(x.Params, catalog.Made())
			}
			from, err := endpoint(a.From)
			if err != nil {
				return catalog.Entry{}, err
			}
			switch p := x.Params[a.Param]; {
			case p.Kind == catalog.PassMade:
				x.Params[a.Param] = catalog.PassDerived(from)
			case *p.From != from:
				sm.Complete = false
			}
		}
		for _, r := range cb.Results {
			for int(r.Result) >= len(x.Results) {
				x.Results = append(x.Results, catalog.Returned{How: catalog.HowDerived})
			}
			to, err := result(r.To)
			if err != nil {
				return catalog.Entry{}, err
			}
			res := catalog.Res(to)
			if x.Results[r.Result].To != nil && *x.Results[r.Result].To != res {
				sm.Complete = false
				continue
			}
			x.Results[r.Result] = catalog.Returned{To: &res, How: catalog.HowDerived}
		}
	}
	for i := range sm.Callbacks { // after the call returns, a result reaches no result of the call itself
		if x := &sm.Callbacks[i]; x.When.Later() {
			for j := range x.Results {
				x.Results[j] = catalog.Returned{How: catalog.HowDerived}
			}
		}
	}
	// A complete rule states every result by a flow, a contract or an external source (catalogue validation; a
	// callback's result does not count): a result no input reaches is a value the library makes or a callback's
	// result, of which the summary states nothing more (not that it is fresh): the rule is then not complete — its
	// stated flows and callbacks hold, other origins of that result are open. The stored summary keeps its own
	// completeness (every followed path ended at a rule, an effect or a closed end).
	stated := make([]bool, s.Results)
	for _, f := range s.Flows {
		stated[f.To] = true
	}

	for _, ok := range stated {
		sm.Complete = sm.Complete && ok
	}
	e := catalog.Entry{Callee: catalog.Callee{Pkg: c.Pkg, Recv: c.Recv, Name: c.Name}, Summary: sm, Source: "summary of " + c.Library.Module + "@" + c.Library.Version + "",
		Basis: model.BasisDerived, Module: c.Library.Module, Versions: catalog.Versions{Min: c.Library.Version, Max: c.Library.Version}}
	labels := map[model.LabelKind]bool{}
	for _, ef := range s.Effects {
		if !labels[ef.Label] {
			labels[ef.Label] = true
			e.Labels = append(e.Labels, ef.Label)
		}
		if ef.Input == model.InputNone || ef.Role == model.EffectRoleInvalid {
			continue
		}
		at, err := endpoint(ef.Input)
		if err != nil {
			return catalog.Entry{}, err
		}
		r := catalog.OperandRole{Role: ef.Role, At: at}
		if !slices.ContainsFunc(e.Roles, func(o catalog.OperandRole) bool { return o.Role == r.Role && o.At == r.At }) {
			e.Roles = append(e.Roles, r)
		}
	}
	return e, nil
}

// catalogRules are the catalogue's rules as the summary pass reads them (lang.LibraryRules): a callee's entries (at the
// version given; every one for none), each with its value relations, writes, callbacks, exits, labels and roles.
type catalogRules struct{ cat *catalog.Catalog }

// SummaryRules is what the summary pass hands a language (lang.LibraryRules): the rules of cat, and derive.
func SummaryRules(cat *catalog.Catalog) lang.LibraryRules { return catalogRules{cat: cat} }

// DeriveBodies are derive's facts of the library body b with its closures, one function group, under derive's own bound.
func (r catalogRules) DeriveBodies(b *model.Body, closures map[lang.SummaryClosure]*model.Body, never func(lang.CalleeName) bool) (*model.Derived, map[lang.SummaryClosure]*model.Derived, error) {
	stops := derive.NoReturn{}
	neverReturns(b, never, stops)
	in := []derive.Input{{Body: b, NoReturn: stops}}
	keys := make([]lang.SummaryClosure, 0, len(closures))
	for k := range closures {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		x, y := keys[i], keys[j]
		if x.Ord != y.Ord {
			return x.Ord < y.Ord
		}
		return lang.CalleeName{Pkg: x.Pkg, Recv: x.Recv, Name: x.Name}.Less(lang.CalleeName{Pkg: y.Pkg, Recv: y.Recv, Name: y.Name})
	})
	for _, k := range keys {
		neverReturns(closures[k], never, stops)
		in = append(in, derive.Input{Body: closures[k], Ord: k.Ord, Name: k.Name, NoReturn: stops})
	}
	ds, err := derive.Group(in, uint64(capacity.Constant(capacity.MaxDeriveWork)), uint8(capacity.MaxDeriveWork))
	if err != nil {
		return nil, nil, err
	}
	of := make(map[lang.SummaryClosure]*model.Derived, len(keys))
	for i, k := range keys {
		of[k] = ds[i+1]
	}
	return ds[0], of, nil
}

// neverReturns adds to stops the callees body b names that never reports, by derive's call key.
func neverReturns(b *model.Body, never func(lang.CalleeName) bool, stops derive.NoReturn) {
	at := func(s model.StrIx) string {
		if s == model.NoStr {
			return ""
		}
		return b.Strings.At(s)
	}
	for i := range b.Ops.Kind {
		f, ok := b.AsFuncRef(model.OpIx(i))
		if !ok || int(f.Target()) >= len(b.Syms.Kind) {
			continue
		}
		s := f.Target()
		n := lang.CalleeName{Pkg: at(b.Syms.Pkg[s]), Recv: at(b.Syms.Recv[s]), Name: at(b.Syms.Name[s])}
		key := derive.CallKey(n.Pkg, n.Recv, n.Name, b.Syms.Ord[s])
		if o := b.Syms.Overload[s]; o != model.NoStr {
			n.Name = at(o)
		}
		if never(n) {
			stops[key] = model.LeavePanic
		}
	}
}

func (r catalogRules) RulesOf(c lang.CalleeName, version string) []lang.LibraryRule {
	callee := catalog.Callee{Pkg: c.Pkg, Recv: c.Recv, Name: c.Name}
	es := r.cat.Lookup(callee)
	if version != "" {
		es = r.cat.LookupAt(callee, version).Entries
	}
	out := make([]lang.LibraryRule, 0, len(es))
	for _, e := range es {
		if !waitsAlone(e) {
			out = append(out, libraryRule(e))
		}
	}
	return out
}

// ofReturn reports whether role r says when the call returns, or what has become of what it wrote by then, and not what an
// operand is to it.
func ofReturn(r model.EffectRole) bool { return r.Waits() || r.OfSync() }

// waitsAlone reports whether entry e says how long the call waits, or whether what it writes is kept, and nothing else: of what a summary reads it states
// nothing, so it is no rule of the callee's to it, and the callee is as open as with none.
func waitsAlone(e *catalog.Entry) bool {
	return len(e.Roles) > 0 && !slices.ContainsFunc(e.Roles, func(r catalog.OperandRole) bool { return !ofReturn(r.Role) }) &&
		e.Summary == nil && len(e.Labels) == 0 && len(e.TextLabels) == 0 && len(e.Events) == 0 &&
		len(e.Wiring) == 0 && !e.Catches && e.Exit == model.LeaveInvalid
}

// rulePos is a catalogue endpoint as the summary pass reads it.
func rulePos(e catalog.Endpoint) lang.RulePos {
	return lang.RulePos{Kind: e.Kind, Index: e.Index, LastFunc: e.Kind == model.PositionArg && e.Index == catalog.LastFuncIndex,
		Whole: !e.Below && e.Field == "" && e.Part == catalog.PartWhole}
}

// libraryRule is catalogue entry e as the summary pass reads it: a result aliasing an input is a flow of it, unchanged
// when the alias names the input's whole value; an exit is never returning (a panic one also panics).
// A role saying how long the call waits or whether what it writes is kept is left out: a summary keeps the roles its inputs have, never the limits the
// library sets inside (its client's Timeout, 30 s to connect), so the ones kept would read as all there are.
func libraryRule(e *catalog.Entry) lang.LibraryRule {
	r := lang.LibraryRule{Contract: e.Contract, Labels: e.Labels, NoReturn: e.Exit != model.LeaveInvalid, Panics: e.Exit == model.LeavePanic}
	for _, ro := range e.Roles {
		if ofReturn(ro.Role) {
			continue
		}
		r.Roles = append(r.Roles, lang.RuleRole{Role: ro.Role, At: rulePos(ro.At)})
	}
	s := e.Summary
	if s == nil {
		return r
	}
	r.HasSummary, r.Panics, r.NoReturn = true, r.Panics || s.Panics, r.NoReturn || s.NoReturn
	for _, f := range s.Flows {
		r.Flows = append(r.Flows, lang.RuleFlow{From: rulePos(f.From), To: rulePos(f.To), Copy: f.How == catalog.HowCopy})
	}
	for _, x := range s.Results {
		if x.Alias != nil && x.Cell == "" {
			r.Flows = append(r.Flows, lang.RuleFlow{From: rulePos(*x.Alias), To: rulePos(catalog.Res(x.Slot)), Copy: true})
		}
	}
	for _, w := range s.Writes {
		r.Writes = append(r.Writes, rulePos(w))
	}
	for _, fn := range s.Invokes {
		r.Callbacks = append(r.Callbacks, lang.RuleCallback{Function: rulePos(fn)})
	}
	for i := range s.Callbacks {
		cb := &s.Callbacks[i]
		x := lang.RuleCallback{Function: rulePos(cb.Function), Later: cb.When.Later()}
		if m := cb.Method; m != nil {
			x.Method = &lang.CalleeName{Pkg: m.Pkg, Recv: m.Recv, Name: m.Name}
		}
		for _, p := range cb.Params {
			if (p.Kind == catalog.PassValue || p.Kind == catalog.PassBelow) && p.From != nil {
				pos := rulePos(*p.From)
				x.Params = append(x.Params, &pos)
				continue
			}
			x.Params = append(x.Params, nil)
		}
		for _, ret := range cb.Results {
			if ret.To != nil {
				pos := rulePos(*ret.To)
				x.Results = append(x.Results, &pos)
				continue
			}
			x.Results = append(x.Results, nil)
		}
		r.Callbacks = append(r.Callbacks, x)
	}
	return r
}
