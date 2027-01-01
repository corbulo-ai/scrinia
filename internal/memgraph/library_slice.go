package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Library summaries on answers: a repository call into a library callable carries, as libSlice
// attributes of its value node, the summary the generation stores at the call (model.LibraryCallRecord), one row per
// attribute written as text; nothing is computed here.
//   - "callee <package>.<name> of library <module>@<version>": the callee and its origin;
//   - "complete", or "incomplete: <reason>" (with what it is about) per reason;
//   - "result k ← argument i (Copy)", "result k ← the receiver (Derived)";
//   - "writes below argument i from argument j", "writes below argument i";
//   - "invokes argument i", "invokes method M of argument i", each "(later)" when after the call returns;
//   - "effect <Label> about argument i", "effect <Label>";
//   - "may panic"; "never returns"; "ruled: the catalogue rule applies"; "conflict: the rule and the summary disagree";
//   - "reads <callee>", "stops at <callee>", "names <callee>": the summary's scope;
//   - "operand <slot> is <input>": the call's argument specialisation;
//   - query.LibrarySummariesAbsent, at each call into a library, where the generation's summaries are absent.

// sliceFacts are the generation's library summaries, each part read once, by the first question that needs it (readOnce).
type sliceFacts struct {
	lines      readOnce[siteLines]
	bodies     readOnce[siteBodies]
	told       readOnce[siteBodies] // the calls of which the library's source says all (toldBySummary)
	conditions readOnce[conditionFacts]
	entries    readOnce[entryFacts]
}

// siteLines are the summaries' lines by (callable node, op).
type siteLines struct {
	at     map[[2]uint32][]string
	absent *absentSummaries // the generation's summaries are absent: at is empty
}

// siteBodies are the sites whose library rows a summary of the callee's body states, no rule, by (callable node, op).
type siteBodies struct {
	at     map[[2]uint32]bool
	absent *absentSummaries
}

// bodySummarised reports whether the library rows of op of callable node c are a summary's of the callee's body: what
// the body may do, over all its paths and in no order. Rows a catalogue rule states say what the call does. The error is
// an *absentSummaries where the generation's summaries are absent.
func (gr *Graph) bodySummarised(ctx context.Context, c, op uint32) (bool, error) {
	b, err := gr.slice.bodies.get(ctx, gr.loadSiteBodies)
	if err != nil {
		return false, err
	}
	if b.absent != nil {
		return false, b.absent
	}
	return b.at[[2]uint32{c, op}], nil
}

func (gr *Graph) loadSiteBodies(ctx context.Context) (*siteBodies, error) {
	r, absent, err := gr.libraryCallRecord(ctx)
	if err != nil || r == nil {
		return &siteBodies{absent: absent}, err
	}
	sites, err := gr.librarySites(r)
	if err != nil {
		return nil, err
	}
	at := map[[2]uint32]bool{}
	for i, s := range sites {
		if r.Flags[r.SiteSummary[i]]&model.LibSumRuled == 0 {
			at[s] = true
		}
	}
	gr.lifeGrew(capacity.MapBytes(len(at), capacity.SlotOf[[2]uint32, bool]())) // held for the graph's life
	return &siteBodies{at: at}, nil
}

// opAttrs appends op i's attributes of callable node c (body f) to attrs: its kind, its catalogue rule's library facts
// (libraryAttrs) and its library summary (sliceAttrs).
func (gr *Graph) opAttrs(ctx context.Context, attrs []query.Attr, f *fnInfo, c, i uint32) ([]query.Attr, error) {
	attrs = append(append(attrs, query.Attr{Name: "op", Value: f.b.Ops.Kind[i].String()}), libraryAttrs(f, i)...)
	attrs = append(attrs, identityAttrs(f, i)...)
	sl, err := gr.sliceAttrs(ctx, c, i)
	return append(attrs, sl...), err
}

// sliceAttrs are the libSlice attributes of op of callable node c.
func (gr *Graph) sliceAttrs(ctx context.Context, c, op uint32) ([]query.Attr, error) {
	sl, err := gr.slice.lines.get(ctx, gr.loadSiteLines)
	if err != nil {
		return nil, err
	}
	if sl.absent != nil {
		if gr.callsLibrary(gr.fns[c], op) {
			return []query.Attr{{Name: "libSlice", Value: query.LibrarySummariesAbsent}}, nil
		}
		return nil, nil
	}
	var out []query.Attr
	for _, t := range sl.at[[2]uint32{c, op}] {
		out = append(out, query.Attr{Name: "libSlice", Value: t})
	}
	return out, nil
}

// callsLibrary reports whether op of f is a call of a library's function (libraryCallees).
func (gr *Graph) callsLibrary(f *fnInfo, op uint32) (calls bool) {
	gr.libraryCallees(f, op, func(uint32) { calls = true })
	return calls
}

// libraryCallees visits the library functions the call op of f names, those a library summary can be stored of there: no
// dispatch node, whose candidates are the repository's own, no method the library calls back, and no builtin of the language
// (a read of msg.sender is a call of one), which no library holds the source of.
func (gr *Graph) libraryCallees(f *fnInfo, op uint32, visit func(x uint32)) {
	if f.b.Ops.Kind[op] != model.OpCall {
		return
	}
	gr.Fwd.Edges(f.value(op), graphaccess.FamLink, func(k uint32) {
		x := gr.Fwd.To[k]
		if gr.Fwd.Kind[k] == model.EdgeKStatic &&
			(gr.Kinds[x] == KindCallable && gr.cl.Nodes.Kind[x] == model.LinkUnitLibrary && !gr.languageBuiltin(x) || gr.libraryCallableDecl(x)) {
			visit(x)
		}
	})
}

// languageBuiltin reports whether external node x of the call layer is a builtin of its language: its package is the one
// the language names its builtins in (solidity:builtin, py:builtins), a ':' path no source unit, import path or library
// package has.
func (gr *Graph) languageBuiltin(x uint32) bool {
	p := gr.cl.Nodes.Pkg[x]
	if p == model.NoStr {
		return false
	}
	pkg := gr.cl.Strings.At(p)
	return strings.HasSuffix(pkg, ":builtin") || strings.HasSuffix(pkg, ":builtins")
}

// inputText names an input of a call.
func inputText(i int32) string {
	switch i {
	case model.InputReceiver:
		return "the receiver"
	case model.InputNone:
		return ""
	}
	return fmt.Sprintf("argument %d", i)
}

// summaryTexts are each summary row's lines (without the site's own).
func summaryTexts(r *model.LibraryCallRecord) [][]string {
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return r.Strings.At(x)
	}
	out := make([][]string, r.Head.Summaries)
	for s := range out {
		name := str(r.Pkg[s]) + "." + str(r.Name[s])
		if rv := str(r.Recv[s]); rv != "" {
			name = str(r.Pkg[s]) + "." + rv + "." + str(r.Name[s])
		}
		t := []string{"callee " + name + " of library " + str(r.Module[s]) + "@" + str(r.Version[s])}
		f := r.Flags[s]
		for _, x := range []struct {
			flag model.LibrarySummaryFlags
			text string
		}{{model.LibSumComplete, "complete"}, {model.LibSumPanics, "may panic"}, {model.LibSumNoReturn, "never returns"},
			{model.LibSumRuled, "ruled: the catalogue rule applies"}, {model.LibSumConflict, "conflict: the rule and the summary disagree"}} {
			if f&x.flag != 0 {
				t = append(t, x.text)
			}
		}
		out[s] = t
	}
	for i, s := range r.Flows.Summary {
		out[s] = append(out[s], fmt.Sprintf("result %d ← %s (%s)", r.Flows.To[i], inputText(r.Flows.From[i]), r.Flows.How[i]))
	}
	for i, s := range r.Writes.Summary {
		t := "writes below " + inputText(r.Writes.Below[i])
		if from := inputText(r.Writes.From[i]); from != "" {
			t += " from " + from
		}
		out[s] = append(out[s], t)
	}
	for i, s := range r.Callbacks.Summary {
		t := "invokes " + inputText(r.Callbacks.Input[i])
		if m := str(r.Callbacks.MethodName[i]); m != "" {
			if rv := str(r.Callbacks.MethodRecv[i]); rv != "" {
				m = str(r.Callbacks.MethodPkg[i]) + "." + rv + "." + m
			}
			t = "invokes method " + m + " of " + inputText(r.Callbacks.Input[i])
		}
		if r.Callbacks.Later[i] == 1 {
			t += " (later)"
		}
		out[s] = append(out[s], t)
	}
	for i, s := range r.Effects.Summary {
		t := "effect " + r.Effects.Label[i].String()
		if in := inputText(r.Effects.Input[i]); in != "" {
			t += " about " + in
		}
		out[s] = append(out[s], t)
	}
	for i, s := range r.Calls.Summary {
		verb := map[model.LibrarySummaryCallKind]string{model.LibSumCallRead: "reads ", model.LibSumCallStop: "stops at ", model.LibSumCallNamed: "names "}[r.Calls.Kind[i]]
		name := str(r.Calls.Pkg[i]) + "." + str(r.Calls.Name[i])
		if rv := str(r.Calls.Recv[i]); rv != "" {
			name = str(r.Calls.Pkg[i]) + "." + rv + "." + str(r.Calls.Name[i])
		}
		out[s] = append(out[s], verb+name)
	}
	for i, s := range r.Open.Summary {
		t := "incomplete: " + r.Open.Reason[i].String()
		if a := str(r.Open.About[i]); a != "" {
			t += " (" + a + ")"
		}
		out[s] = append(out[s], t)
	}
	return out
}

// sliceBuild is the held library summaries as loadSiteLines makes them: the lines by site, and the bytes of the lines
// they hold. A summary's lines are listed at every site it summarises (the same strings): their bytes are counted
// once, as the summary is first listed. Counted at each site, Polygon's persist run was charged 333 MB for them, its
// whole run 120 MB live.
type sliceBuild struct {
	at        map[[2]uint32][]string
	lineBytes int64
	listed    map[uint32]bool // the summaries whose lines are counted
}

func newSliceBuild() *sliceBuild {
	return &sliceBuild{at: map[[2]uint32][]string{}, listed: map[uint32]bool{}}
}

// summary lists summary i's lines at site.
func (b *sliceBuild) summary(site [2]uint32, i uint32, lines []string) {
	b.at[site] = append(b.at[site], lines...)
	if !b.listed[i] {
		b.listed[i] = true
		for _, l := range lines {
			b.lineBytes += capacity.AllocBytes(int64(len(l)))
		}
	}
}

// line lists a line of site's own at site.
func (b *sliceBuild) line(site [2]uint32, l string) {
	b.at[site] = append(b.at[site], l)
	b.lineBytes += capacity.AllocBytes(int64(len(l)))
}

// bytes is what the built summaries hold: the map by site, each site's list of lines, and the lines.
func (b *sliceBuild) bytes() int64 {
	n := capacity.MapBytes(len(b.at), capacity.SlotOf[[2]uint32, []string]()) + b.lineBytes
	for _, ls := range b.at {
		n += capacity.AllocBytes(int64(cap(ls)) * capacity.SizeOf[string]())
	}
	return n
}

// absentSummaries is what a generation whose library-call run failed at publication stores: why, and what failed. It is a
// stored fact, kept as any other; a question that cannot go on without the summaries has it as its error.
type absentSummaries struct {
	why    model.Reason
	detail string
}

func (a *absentSummaries) Error() string {
	return fmt.Sprintf("the generation's library summaries are absent (%s: %s)", a.why, a.detail)
}

// libraryCallRecord reads the record. nil with nothing absent: none stored, which is no summary (a generation whose run
// summarised nothing stores an empty one). absent: the record is stored as absent, and what it would say is not known.
func (gr *Graph) libraryCallRecord(ctx context.Context) (r *model.LibraryCallRecord, absent *absentSummaries, err error) {
	code, err := link.LibraryCallCode()
	if err != nil {
		return nil, nil, err
	}
	r, ok, err := gr.g.LibraryCalls(ctx, code)
	if err != nil || !ok {
		return nil, nil, err
	}
	if r.Head.Absent != model.ReasonInvalid {
		return nil, &absentSummaries{r.Head.Absent, r.Strings.At(0)}, nil
	}
	return r, nil, nil
}

// librarySites are the record's sites as (callable node, op).
func (gr *Graph) librarySites(r *model.LibraryCallRecord) ([][2]uint32, error) {
	sites := make([][2]uint32, len(r.SiteUnit))
	for s := range r.SiteUnit {
		found := false
		for _, c := range gr.byKey[r.SiteCallable[s]] {
			if gr.cl.Nodes.Unit[c] == r.SiteUnit[s] {
				sites[s], found = [2]uint32{c, uint32(r.SiteOp[s])}, true
			}
		}
		if !found {
			return nil, fmt.Errorf("memgraph: a library summary's site names callable %x of unit %d, which the generation does not hold", r.SiteCallable[s][:4], r.SiteUnit[s])
		}
	}
	return sites, nil
}

// loadSiteLines are the lines of the record's summaries by site.
func (gr *Graph) loadSiteLines(ctx context.Context) (*siteLines, error) {
	r, absent, err := gr.libraryCallRecord(ctx)
	if err != nil || r == nil {
		return &siteLines{absent: absent}, err
	}
	sites, err := gr.librarySites(r)
	if err != nil {
		return nil, err
	}
	texts := summaryTexts(r)
	out := newSliceBuild()
	for s := range sites {
		out.summary(sites[s], r.SiteSummary[s], texts[r.SiteSummary[s]])
	}
	for i, s := range r.Args.Site {
		out.line(sites[s], fmt.Sprintf("operand %d is %s", r.Args.Slot[i], inputText(r.Args.Input[i])))
	}
	gr.lifeGrew(out.bytes()) // held for the graph's life: a lifetime cache (life_charge.go)
	return &siteLines{at: out.at}, nil
}

// conditionFacts are the conditions of the generation's library summaries by (callable node, op), read once, and only where a
// question asks for them (CallSummaries): no answer shows them.
type conditionFacts struct {
	at     map[[2]uint32][]*query.CallSummary
	sums   []*query.CallSummary // by the record's summary
	absent *absentSummaries
}

// CallSummaries are what the library summaries stored at each of the calls the handles name state (query.Reader CallSummaries).
func (r *reader) CallSummaries(ctx context.Context, handles []string) (map[string][]*query.CallSummary, error) {
	out := map[string][]*query.CallSummary{}
	if len(handles) == 0 {
		return out, nil
	}
	nodes, err := r.nodes(handles)
	if err != nil {
		return nil, err
	}
	gr := r.gr
	cf, err := gr.slice.conditions.get(ctx, gr.loadConditions)
	if err != nil {
		return nil, err
	}
	for i, n := range nodes {
		f, op, ok := gr.opOf(n)
		if !ok {
			continue
		}
		s := cf.at[[2]uint32{gr.Owner[n], op}]
		if cf.absent != nil {
			gr.libraryCallees(f, op, func(x uint32) {
				name := gr.keys[x]
				if !slices.ContainsFunc(s, func(o *query.CallSummary) bool { return o.Callee == name }) {
					s = append(s, &query.CallSummary{Callee: name, Absent: cf.absent.Error()})
				}
			})
		}
		if len(s) > 0 {
			out[handles[i]] = s
		}
	}
	return out, nil
}

// entryFacts are the record's entries, read once and only where a question lists the functions code outside can call; sums has
// each one's summary row, whose conditions are read apart from them (conditions).
type entryFacts struct {
	rows   []query.InheritedFunction
	sums   []uint32
	absent *absentSummaries
}

// SummariesAbsent is why the generation's library summaries are absent (query.Reader SummariesAbsent).
func (r *reader) SummariesAbsent(ctx context.Context) (string, error) {
	ef, err := r.gr.slice.entries.get(ctx, r.gr.loadEntries)
	if err != nil || ef.absent == nil {
		return "", err
	}
	return ef.absent.Error(), nil
}

// InheritedFunctions are the record's entries (query.Reader InheritedFunctions).
func (r *reader) InheritedFunctions(ctx context.Context, conditions bool) ([]query.InheritedFunction, error) {
	ef, err := r.gr.slice.entries.get(ctx, r.gr.loadEntries)
	if err != nil {
		return nil, err
	}
	if !conditions || len(ef.rows) == 0 {
		return ef.rows, nil
	}
	cf, err := r.gr.slice.conditions.get(ctx, r.gr.loadConditions)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(ef.rows)
	for i, s := range ef.sums {
		out[i].Summary = cf.sums[s]
	}
	return out, nil
}

func (gr *Graph) loadEntries(ctx context.Context) (*entryFacts, error) {
	r, absent, err := gr.libraryCallRecord(ctx)
	if err != nil || r == nil {
		return &entryFacts{absent: absent}, err
	}
	ef := &entryFacts{}
	if !gr.stores("LibraryEntries") {
		return ef, nil // each member a type has from a library stays one that is not known, which is a gap of the list (gql/unseen_members.go)
	}
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return r.Strings.At(x)
	}
	var bytes int64
	types := map[uint32]string{}
	en := &r.Entries
	for i, s := range en.Summary {
		if s == model.NoIndex {
			continue // a type with functions that are not known: its unseen members say which base
		}
		n, ok := gr.Decls[DeclKey{Unit: en.Unit[i], Key: en.Type[i], Plane: KindDecl}]
		if !ok {
			return nil, fmt.Errorf("memgraph: a library function's row names type %x of unit %d, which the generation does not hold", en.Type[i][:4], en.Unit[i])
		}
		of, ok := types[n]
		if !ok {
			of = gr.handle(n).String()
			types[n] = of
		}
		f := query.InheritedFunction{Type: of, Name: str(r.Name[s]), Base: str(r.Recv[s]), Package: str(r.Pkg[s]), Library: str(r.Module[s]),
			Version: str(r.Version[s])}
		if e := en.Effect[i]; e != model.StateEffectInvalid {
			f.Effect = e.String()
		}
		ef.rows, ef.sums = append(ef.rows, f), append(ef.sums, s)
		bytes += capacity.SizeOf[query.InheritedFunction]() + 4
	}
	for _, h := range types {
		bytes += capacity.AllocBytes(int64(len(h)))
	}
	gr.lifeGrew(bytes) // held for the graph's life, as the lines are
	return ef, nil
}

// loadConditions makes the summaries' trees of the record's rows, each once and shared by its sites.
func (gr *Graph) loadConditions(ctx context.Context) (*conditionFacts, error) {
	r, absent, err := gr.libraryCallRecord(ctx)
	if err != nil || r == nil {
		return &conditionFacts{absent: absent}, err
	}
	if !gr.stores("LibrarySummaryConditions", "LibrarySummaryValues") {
		return &conditionFacts{}, nil // a call with no summary, and a summary with no condition, is a test that is not read (gql/callertest/library.go)
	}
	sites, err := gr.librarySites(r)
	if err != nil {
		return nil, err
	}
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return r.Strings.At(x)
	}
	// a row's parent stands before it, so one pass over each table makes the trees
	v, q := &r.Values, &r.Conditions
	values := make([]*query.LibraryValue, len(v.Kind))
	for i := range values {
		values[i] = &query.LibraryValue{Kind: query.LibraryValueKind(v.Kind[i].String()), Input: v.Input[i], Pkg: str(v.Pkg[i]), Recv: str(v.Recv[i]), Name: str(v.Name[i]), Text: str(v.Text[i])}
		if p := v.Parent[i]; p != model.NoIndex {
			values[p].Of = append(values[p].Of, values[i])
		}
	}
	value := func(x uint32) *query.LibraryValue {
		if x == model.NoIndex {
			return nil
		}
		return values[x]
	}
	var bytes int64 // of what is held
	writesHeld := gr.stores("LibrarySummaryStores")
	sums := make([]*query.CallSummary, r.Head.Summaries)
	for s := range sums {
		name := str(r.Pkg[s]) + "." + str(r.Name[s])
		if rv := str(r.Recv[s]); rv != "" {
			name = str(r.Pkg[s]) + "." + rv + "." + str(r.Name[s])
		}
		sums[s] = &query.CallSummary{Callee: name, WritesRead: writesHeld && r.Flags[s]&model.LibSumStores != 0}
	}
	for i, slot := range v.Returns {
		if slot == model.NoIndex {
			continue
		}
		s := sums[v.Summary[i]]
		if s.Results == nil {
			s.Results = map[uint32]*query.LibraryValue{}
			bytes += capacity.MapBytes(1, capacity.SlotOf[uint32, *query.LibraryValue]())
		}
		s.Results[slot] = values[i]
	}
	backs := make([][2]int, len(r.Callbacks.Summary)) // a callback row's summary, and its place in it
	for i, s := range r.Callbacks.Summary {
		backs[i] = [2]int{int(s), len(sums[s].Callbacks)}
		sums[s].Callbacks = append(sums[s].Callbacks, query.LibraryCallback{Input: r.Callbacks.Input[i], Method: str(r.Callbacks.MethodName[i])})
	}
	written := make([][2]int, 0, len(r.Stores.Summary)) // a store row's summary, and its place in it
	if writesHeld {
		for i, s := range r.Stores.Summary {
			written = append(written, [2]int{int(s), len(sums[s].Writes)})
			sums[s].Writes = append(sums[s].Writes, query.LibraryWrite{Kind: query.LibraryWriteKind(r.Stores.Kind[i].String()),
				Place: value(r.Stores.Place[i]), Value: value(r.Stores.Value[i])})
		}
	}
	conditions := make([]*query.LibraryCondition, len(q.Kind))
	for i := range conditions {
		c := &query.LibraryCondition{Kind: query.LibraryConditionKind(q.Kind[i].String()), Left: value(q.Left[i]), Right: value(q.Right[i]), Side: q.Side[i] == 1}
		if c.Right != nil {
			c.Op = q.Op[i].String()
		}
		conditions[i] = c
		switch p, b := q.Parent[i], q.Callback[i]; {
		case p != model.NoIndex:
			conditions[p].Parts = append(conditions[p].Parts, c)
		case b != model.NoIndex:
			sums[backs[b][0]].Callbacks[backs[b][1]].When = c
		case len(r.Stores.Summary) > 0 && q.Store[i] != model.NoIndex: // a write's: never what the function asks to return
			if writesHeld {
				at := written[q.Store[i]]
				sums[at[0]].Writes[at[1]].When = c
			}
		case c.Kind == query.LibraryDecides:
			sums[q.Summary[i]].Decides = c.Left
		case c.Kind == query.LibraryStores || c.Kind == query.LibraryStoresUnder:
			sums[q.Summary[i]].Stores = append(sums[q.Summary[i]].Stores, c)
		default:
			sums[q.Summary[i]].Returns = c
		}
	}
	at := make(map[[2]uint32][]*query.CallSummary, len(sites))
	for s, site := range sites {
		at[site] = append(at[site], sums[r.SiteSummary[s]])
	}
	// what is held: a node per row and the pointer its parent has to it, the summaries, and the lists by site
	ptr := capacity.SizeOf[*query.CallSummary]()
	bytes += capacity.MapBytes(len(at), capacity.SlotOf[[2]uint32, []*query.CallSummary]()) + int64(len(sites))*ptr +
		int64(len(values))*(capacity.AllocBytes(capacity.SizeOf[query.LibraryValue]())+ptr) +
		int64(len(conditions))*(capacity.AllocBytes(capacity.SizeOf[query.LibraryCondition]())+ptr) +
		int64(len(sums))*(capacity.AllocBytes(capacity.SizeOf[query.CallSummary]())+ptr) +
		int64(len(backs))*capacity.SizeOf[query.LibraryCallback]() + int64(len(written))*capacity.SizeOf[query.LibraryWrite]()
	for _, s := range sums {
		bytes += capacity.AllocBytes(int64(len(s.Callee)))
	}
	gr.lifeGrew(bytes) // held for the graph's life, as the lines are
	return &conditionFacts{at: at, sums: sums}, nil
}
