package link

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// libraryCallKinds are the link rows of a call.
var libraryCallKinds = map[model.EdgeKind]bool{model.EdgeKStatic: true}

// siteKey is one site row before it is numbered.
type siteKey struct {
	unit    uint32
	caller  model.KeyHash
	op      model.OpIx
	summary int
}

// rawSite is one repository call op whose static call row names a summarised callee identity, before its summary is
// chosen: the callee, the library version declaring it when the call names its declaration (nil: a call by name), and
// the call's operand shape (recvOperand: it has a receiver operand, slot 1; argSlots: its argument operands, slots 3 on).
type rawSite struct {
	unit        uint32
	caller      model.KeyHash
	in          lang.LibrarySite // the same call op, as the language that read it names it
	op          model.OpIx
	callee      catalog.Callee
	declared    *libraryVersion
	recvOperand bool
	argSlots    uint32
}

// libraryVersion is a library version by its strings (store.LibraryRef's, read out of the generation's manifest).
type libraryVersion struct {
	Module, Version, Hash string
}

// collectSites are the repository call ops of unit u whose static call row names a callee of identities: a library
// call (Names give its identity) or the library unit's declaration (its unit and name), each with its call's operand
// shape (read from its caller's body: callers). In table and row order. A library unit, or a unit whose link failed,
// has none.
func collectSites(ctx context.Context, g *store.Generation, u uint32, identities map[catalog.Callee]bool, callers *siteCallers) ([]rawSite, error) {
	man := &g.Manifest
	units := &man.Units
	if units.Origin[u] == model.CodeOriginLibrary || g.LinkAbsent(u) != model.ReasonInvalid {
		return nil, nil // a library unit has no calls; a failed unit's calls are not known
	}
	lts, err := g.Links(ctx, u)
	if err != nil {
		return nil, err
	}
	var out []rawSite
	for _, tb := range lts {
		names := map[[2]uint32]int{}
		for i := range tb.Names.Unit {
			names[[2]uint32{tb.Names.Unit[i], tb.Names.Key[i]}] = i
		}
		e := &tb.Edges
		for n, k := range e.Kind {
			if e.Src[n].Unit != 0 || !libraryCallKinds[k] || e.Aux[n]&(model.AuxCreation|model.AuxIterate) != 0 {
				continue
			}
			du := e.Dst[n].Unit
			var callee catalog.Callee
			var declared *libraryVersion // the library version declaring the callee, when the call names its declaration
			switch tb.Units.Kind[du] {
			case model.LinkUnitLibrary:
				x, ok := names[[2]uint32{du, e.Dst[n].Key}]
				if !ok {
					continue
				}
				callee = catalog.Callee{Pkg: tb.Strings.At(tb.Units.Path[du]), Name: tb.Strings.At(tb.Names.Name[x])}
				if r := tb.Names.Recv[x]; r != model.NoStr {
					callee.Recv = tb.Strings.At(r)
				}
				if o := tb.Names.Overload[x]; o != model.NoStr {
					// one of several functions of a name is summarised by its overload key
					if by := (catalog.Callee{Pkg: callee.Pkg, Recv: callee.Recv, Name: tb.Strings.At(o)}); identities[by] {
						callee = by
					}
				}
			case model.LinkUnitRepo:
				lu, ok := rowUnit(g, tb, du)
				if !ok || units.Origin[lu] != model.CodeOriginLibrary || g.LinkAbsent(lu) != model.ReasonInvalid {
					continue // a library unit whose link failed is unresolved: no declaration of it is read
				}
				f, x, ok, err := g.Declaration(ctx, lu, tb.Keys[e.Dst[n].Key])
				if err != nil {
					return nil, err
				}
				if !ok || f.Decls.Kind[x] != model.DeclCallable || f.Decls.Name[x] == model.NoStr {
					continue
				}
				callee = catalog.Callee{Pkg: model.PackageImportPath(man.Strings.At(units.ImportPath[lu])), Name: f.Strings.At(f.Decls.Name[x])}
				if r := f.Decls.Recv[x]; r != model.NoStr {
					callee.Recv = f.Strings.At(r)
				}
				l := &units.Library[lu]
				declared = &libraryVersion{Module: man.Strings.At(l.Module), Version: man.Strings.At(l.Version)}
				if l.Hash != model.NoStr {
					declared.Hash = man.Strings.At(l.Hash)
				}
			case model.LinkUnitInvalid, model.LinkUnitMissing, model.LinkUnitOpaque, model.LinkUnitFallback, model.LinkUnitDispatch,
				model.LinkUnitFailed:
				continue
			}
			if !identities[callee] {
				continue
			}
			r := rawSite{unit: u, caller: tb.Keys[e.Src[n].Key], op: model.OpIx(e.Src[n].Sub), callee: callee, declared: declared}
			b, at, err := callers.body(ctx, g, u, r.caller)
			if err != nil {
				return nil, err
			}
			r.in = lang.LibrarySite{File: at.File, Callable: at.Callable, Op: r.op}
			if r.recvOperand, r.argSlots, err = operandShape(b, r.op); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
	}
	return out, nil
}

// operandShape is call op's operand shape in body b: whether it has a receiver operand (slot 1), and how many argument
// operands it has (slots 3 on, up to the first missing).
func operandShape(b *model.Body, op model.OpIx) (recv bool, args uint32, err error) {
	if int(op) >= len(b.Ops.Kind) {
		return false, 0, fmt.Errorf("library-call record: call op %d past its body's %d ops", op, len(b.Ops.Kind))
	}
	_, recv = b.CallOperand(op, 1)
	for slot := uint32(3); ; slot++ {
		if _, ok := b.CallOperand(op, slot); !ok {
			return recv, slot - 3, nil
		}
	}
}

// meantVersion is the library version call r means: the version declaring the callee the call names, or, for a call by
// name (a ruled callee, linked by its name: ruledStubs), the version of the callee's library module the calling unit's
// module builds with (req; mods: the modules of the callee's summaries, sorted: calleeModules). ok is false for a call
// by name whose module requires the callee's module at no one version.
func meantVersion(man *store.ManifestRecord, req requirements, mods []string, r rawSite) (mod, ver string, ok bool) {
	if r.declared != nil {
		return r.declared.Module, r.declared.Version, true
	}
	for _, m := range mods {
		if v, found := req.version(man, r.unit, m); found {
			return m, v, true
		}
	}
	return "", "", false
}

// calleeModules are the library modules of a callee's summaries have, sorted (meantVersion tries them in this order).
func calleeModules(have []*lang.LibrarySummary) []string {
	var mods []string
	for _, s := range have {
		if m := s.Callable.Library.Module; !slices.Contains(mods, m) {
			mods = append(mods, m)
		}
	}
	sort.Strings(mods)
	return mods
}

// openVersions are the open summaries of the library versions calls mean (meantVersion) that the run summarised the
// callee at no version of (sums: the run's summaries): such a call is a site of its own version's summary, open with
// why (InternalFailure: the run's demand list named the callee at other versions only, a defect of the language's
// demand), never a failed record and never another version's summary, and every other call keeps its own summary.
// One per (version, callee), in raw's order.
func openVersions(man *store.ManifestRecord, req requirements, sums []*lang.LibrarySummary, raw []rawSite) []*lang.LibrarySummary {
	at := map[catalog.Callee][]*lang.LibrarySummary{}
	for _, s := range sums {
		at[catalogCallee(s.Callable.Identity())] = append(at[catalogCallee(s.Callable.Identity())], s)
	}
	mods := map[catalog.Callee][]string{}
	for c, have := range at {
		mods[c] = calleeModules(have)
	}
	made := map[[3]string]bool{}
	var out []*lang.LibrarySummary
	for _, r := range raw {
		have := at[r.callee]
		if sited(have) {
			continue // its summaries name their calls themselves
		}
		mod, ver, ok := meantVersion(man, req, mods[r.callee], r)
		if !ok {
			continue
		}
		var vers []string
		found := false
		for _, s := range have {
			l := s.Callable.Library
			found = found || l.Module == mod && l.Version == ver
			vers = append(vers, l.Module+"@"+l.Version)
		}
		k := [3]string{mod, ver, r.callee.String()}
		if found || made[k] {
			continue
		}
		made[k] = true
		sort.Strings(vers)
		c := have[0].Callable
		c.Library = lang.Library{Ecosystem: c.Library.Ecosystem, Module: mod, Version: ver}
		about := fmt.Sprintf("%s is summarised at %s only; the call's module builds with %s@%s", r.callee, strings.Join(vers, ", "), mod, ver)
		if r.declared != nil {
			if r.declared.Hash != "" {
				c.Library.Hash = r.declared.Hash
			}
			about = fmt.Sprintf("%s is summarised at %s only; the call names its declaration at %s@%s", r.callee, strings.Join(vers, ", "), mod, ver)
		}
		out = append(out, &lang.LibrarySummary{Callable: c, Open: []lang.SummaryOpen{{Reason: model.ReasonInternalFailure, About: about}}})
	}
	return out
}

// addSites adds a site row for every raw site: the summary of the version declaring the callee the call names, or of
// the only version a call by name may mean (demanded: the summaries the run made; an open one of a version it did not
// summarise is never a call by name's).
func addSites(man *store.ManifestRecord, rec *model.LibraryCallRecord, sums []*lang.LibrarySummary, byCallee map[catalog.Callee][]int,
	demanded []bool, req requirements, raw []rawSite) error {
	var sites []siteKey
	shapes := map[siteKey]rawSite{} // a site's call op's operand shape (one call op has one)
	seen := map[siteKey]bool{}
	mods := make(map[catalog.Callee][]string, len(byCallee))
	for c, is := range byCallee {
		cands := make([]*lang.LibrarySummary, len(is))
		for i, x := range is {
			cands[i] = sums[x]
		}
		mods[c] = calleeModules(cands)
	}
	holds := map[catalog.Callee]map[lang.LibrarySite][]int{} // of the callees whose summaries name their calls: the summaries at each
	for c, is := range byCallee {
		for _, x := range is {
			if sums[x].Sites != nil && holds[c] == nil {
				holds[c] = map[lang.LibrarySite][]int{}
			}
			for _, s := range sums[x].Sites {
				holds[c][s] = append(holds[c][s], x)
			}
		}
	}
	add := func(r rawSite, sum int) {
		sk := siteKey{unit: r.unit, caller: r.caller, op: r.op, summary: sum}
		if !seen[sk] {
			seen[sk] = true
			sites = append(sites, sk)
			shapes[sk] = r
		}
	}
	for _, r := range raw {
		if at, ok := holds[r.callee]; ok {
			for _, x := range at[r.in] {
				add(r, x)
			}
			continue
		}
		mod, ver, meant := meantVersion(man, req, mods[r.callee], r)
		sum, ok := siteSummary(sums, byCallee[r.callee], demanded, mod, ver, meant)
		if !ok {
			return fmt.Errorf("library-call record: %s is summarised at %d versions; the call in %s names none of them",
				r.callee, len(byCallee[r.callee]), man.Strings.At(man.Units.ImportPath[r.unit]))
		}
		add(r, sum)
	}
	sort.Slice(sites, func(i, j int) bool {
		a, b := sites[i], sites[j]
		if a.unit != b.unit {
			return a.unit < b.unit
		}
		if c := strings.Compare(string(a.caller[:]), string(b.caller[:])); c != 0 {
			return c < 0
		}
		return a.op < b.op || a.op == b.op && a.summary < b.summary
	})
	for si, s := range sites {
		rec.SiteUnit, rec.SiteCallable, rec.SiteOp = append(rec.SiteUnit, s.unit), append(rec.SiteCallable, s.caller), append(rec.SiteOp, s.op)
		rec.SiteSummary = append(rec.SiteSummary, uint32(s.summary))
		sh := shapes[s]
		addArgs(rec, uint32(si), sh.recvOperand, sh.argSlots, sums[s.summary])
	}
	n, err := model.U32(len(sites), "library-call sites")
	if err != nil {
		return err
	}
	rec.Head.Sites = n
	return nil
}

// sited reports whether the summaries of one callee name the calls they hold at (lang.LibrarySites).
func sited(sums []*lang.LibrarySummary) bool {
	return slices.ContainsFunc(sums, func(s *lang.LibrarySummary) bool { return s.Sites != nil })
}

// siteSummary is the summary among cands (the summaries of one callee identity, one per library version the run
// summarised it at, and the open one of each version a call means that the run did not: openVersions) a call is a
// site of: the one of the version the call means (meant: meantVersion's mod and ver; two modules of a checkout may
// build with two versions of one library, each call meaning its own module's). A call by name whose module requires
// the callee's module at no one version (not meant) is a site of the only demanded summary. ok is false when the
// meant version is none of them, or such a call has several to choose from.
func siteSummary(sums []*lang.LibrarySummary, cands []int, demanded []bool, mod, ver string, meant bool) (int, bool) {
	if meant {
		for _, c := range cands {
			if l := sums[c].Callable.Library; l.Module == mod && l.Version == ver {
				return c, true
			}
		}
		return 0, false
	}
	var only []int
	for _, c := range cands {
		if demanded[c] {
			only = append(only, c)
		}
	}
	if len(only) != 1 {
		return 0, false
	}
	return only[0], true
}

// siteCallers finds the bodies of the sites' callers: each unit's callables are indexed by key once, when the first
// of its sites is read (not scanned per caller), and each caller's body is read once. read counts the callable rows read.
type siteCallers struct {
	read   int64
	byKey  map[uint32]map[model.KeyHash]uint32 // unit → callable key → its index in the unit (the first of a key)
	bodies map[siteCaller]*model.Body
	names  map[siteCaller]lang.LibrarySite // each caller's file and name
	paths  map[[3]uint32]string            // file paths by unit, part and file
}

type siteCaller struct {
	unit uint32
	key  model.KeyHash
}

// path is the path of callable c's file, from the file table's rows by unit, part and file (read once).
func (sc *siteCallers) path(g *store.Generation, c store.CallableRow) string {
	if sc.paths == nil {
		t := &g.Manifest.Files
		sc.paths = make(map[[3]uint32]string, len(t.Path))
		for i, p := range t.Path {
			sc.paths[[3]uint32{t.Unit[i], t.Part[i], t.File[i]}] = t.Strings.At(p)
		}
	}
	return sc.paths[[3]uint32{c.Unit, c.Part, c.File}]
}

// body is the body of callable key of unit u, with its file and its name there.
func (sc *siteCallers) body(ctx context.Context, g *store.Generation, u uint32, key model.KeyHash) (*model.Body, lang.LibrarySite, error) {
	if b, ok := sc.bodies[siteCaller{u, key}]; ok {
		return b, sc.names[siteCaller{u, key}], nil
	}
	if sc.byKey == nil {
		sc.byKey, sc.bodies = map[uint32]map[model.KeyHash]uint32{}, map[siteCaller]*model.Body{}
		sc.names = map[siteCaller]lang.LibrarySite{}
	}
	idx, ok := sc.byKey[u]
	if !ok {
		n := g.CallableCount(u)
		idx = make(map[model.KeyHash]uint32, n)
		for i := 0; i < n; i++ {
			c, err := g.Callable(ctx, u, uint32(i))
			if err != nil {
				return nil, lang.LibrarySite{}, err
			}
			sc.read++
			if _, dup := idx[c.Key]; !dup {
				idx[c.Key] = uint32(i)
			}
		}
		sc.byKey[u] = idx
	}
	i, ok := idx[key]
	if !ok {
		return nil, lang.LibrarySite{}, fmt.Errorf("library-call record: a call row names a caller unit %d does not hold", u)
	}
	c, err := g.Callable(ctx, u, i)
	if err != nil {
		return nil, lang.LibrarySite{}, err
	}
	sc.read++
	b, err := g.Body(ctx, c)
	if err != nil {
		return nil, lang.LibrarySite{}, err
	}
	at := lang.LibrarySite{File: sc.path(g, c), Callable: c.Name}
	sc.bodies[siteCaller{u, key}], sc.names[siteCaller{u, key}] = b, at
	return b, at, nil
}

// addArgs adds site si's argument specialisation from its call's operand shape (recvOperand: a receiver operand;
// argSlots: its argument operands): the receiver operand (slot 1) is the callee's receiver; argument k (slot 3+k) is
// parameter k — the receiver first for a method called as a function (a method expression), every argument from the
// variadic parameter on that parameter.
func addArgs(rec *model.LibraryCallRecord, si uint32, recvOperand bool, argSlots uint32, s *lang.LibrarySummary) {
	add := func(slot uint32, in int32) {
		rec.Args.Site, rec.Args.Slot, rec.Args.Input = append(rec.Args.Site, si), append(rec.Args.Slot, slot), append(rec.Args.Input, in)
	}
	method := s.Callable.Recv != ""
	shift := int32(0)
	if method && recvOperand {
		add(1, model.InputReceiver)
	} else if method {
		shift = 1 // the receiver is the first argument
	}
	for slot := uint32(3); slot < 3+argSlots; slot++ {
		in := int32(slot-3) - shift
		if in == -1 {
			add(slot, model.InputReceiver)
			continue
		}
		if s.Variadic && s.Params > 0 && in >= int32(s.Params-1) {
			in = int32(s.Params - 1)
		}
		add(slot, in)
	}
}

// requirements are the versions the generation's repository modules build their library modules with: per (module
// row, library module name), the version of its requirement rows to that module, or none when rows of two versions
// name it (no build has both). Read once per generation from the requirement rows, never per site.
type requirements map[requirement]requiredVer

type requirement struct {
	from uint32
	mod  string
}

type requiredVer struct {
	ver string
	one bool // false: rows of two versions
}

// requirementVersions reads the manifest's requirement rows with a version into requirements.
func requirementVersions(man *store.ManifestRecord, work *LibraryCallWork) requirements {
	mods, req := &man.Modules, &man.Requirements
	out := requirements{}
	for i, from := range req.From {
		work.RequirementRowsRead++
		to := req.To[i]
		if mods.Version[to] == model.NoStr {
			continue
		}
		k, v := requirement{from: from, mod: man.Strings.At(mods.Name[to])}, man.Strings.At(mods.Version[to])
		if had, ok := out[k]; ok {
			out[k] = requiredVer{ver: had.ver, one: had.one && had.ver == v}
			continue
		}
		out[k] = requiredVer{ver: v, one: true}
	}
	return out
}

// version is the version of library module mod unit u's repository module builds with. found is false when the unit's
// module has no requirement row to mod with a version, or rows of two versions.
func (r requirements) version(man *store.ManifestRecord, u uint32, mod string) (ver string, found bool) {
	m := man.Units.Module[u]
	if m == model.NoIndex {
		return "", false
	}
	v, ok := r[requirement{from: m, mod: mod}]
	if !ok || !v.one {
		return "", false
	}
	return v.ver, true
}

// rowUnit is the generation's unit a links table's unit row du names: its path, configuration, variant and directory
// (a library package is a unit per configuration, and per version when two modules require two).
func rowUnit(g *store.Generation, tb *model.LinkTable, du uint32) (uint32, bool) {
	s := &tb.Strings
	return g.UnitOfDir(s.At(tb.Units.Path[du]), s.At(tb.Units.Config[du]), s.At(tb.Units.Variant[du]), s.At(tb.Units.Dir[du]))
}
