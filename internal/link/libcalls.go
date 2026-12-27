package link

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// libraryCallVersion versions the library summaries' record (LibraryCallCode); raise it when what it states changes.
const libraryCallVersion = "library summaries 1"

// LibraryCallCode is the version of the code storing the library summaries at the calls (link's own version and the
// record's): it names the stored record.
func LibraryCallCode() ([32]byte, error) {
	v, err := Version()
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(append([]byte(libraryCallVersion), v[:]...)), nil
}

// The summary at the call: the run's library summaries (one per library callable the
// repository uses, at its held version) are stored once each, and every repository call op whose link row names one —
// a library call (the summary or a ruled callee's rule applied there), or a call of the library declaration itself —
// is a site referencing it, with the call's argument specialisation: which operand of the call op is which input of
// the callee.

// LibraryCallWork is the work LibraryCalls did (counted, never timed): the portions it settled, by whether they ran
// or were reused; the callable rows the portions that ran read to find their sites' callers; and the requirement rows
// it read to find the version a call by name means.
type LibraryCallWork struct {
	PortionsRun         int64
	PortionsReused      int64
	CallablesRead       int64
	RequirementRowsRead int64
}

// LibraryCalls builds generation g's library-call record from the run's summaries sums (merged: one per callee and
// version), and the work it did. base is the catalogue without the run's summaries: a callee it rules keeps its rule
// (the summary is only compared, §3 precedence). Each repository unit's sites are its portion (LibraryCallPortion),
// settled through settle; the record is their merge.
func LibraryCalls(ctx context.Context, g *store.Generation, sums []*lang.LibrarySummary, gaps []lang.LibraryEntry, base *catalog.Catalog, settle SettlePortion) (*model.LibraryCallRecord, LibraryCallWork, error) {
	var work LibraryCallWork
	rec, err := libraryCalls(ctx, g, sums, gaps, base, settle, &work)
	return rec, work, err
}

func libraryCalls(ctx context.Context, g *store.Generation, sums []*lang.LibrarySummary, gaps []lang.LibraryEntry, base *catalog.Catalog, settle SettlePortion,
	work *LibraryCallWork) (*model.LibraryCallRecord, error) {
	rec := &model.LibraryCallRecord{}
	in := model.NewInterner(&rec.Strings)
	str := func(s string) model.StrIx { return in.Intern(s) }
	opt := func(s string) model.StrIx {
		if s == "" {
			return model.NoStr
		}
		return in.Intern(s)
	}
	identities := map[catalog.Callee]bool{}
	for _, s := range sums {
		identities[catalogCallee(s.Callable.Identity())] = true
	}
	raw, err := portionSites(ctx, g, identities, settle, work)
	if err != nil {
		return nil, err
	}
	req := requirementVersions(&g.Manifest, work)
	opens := openVersions(&g.Manifest, req, sums, raw)
	sorted := append(append([]*lang.LibrarySummary(nil), sums...), opens...)
	sort.Slice(sorted, func(i, j int) bool { return summaryText(sorted[i]) < summaryText(sorted[j]) })
	byCallee := map[catalog.Callee][]int{}
	units := libraryUnits(g)
	decls := map[uint32]map[string]model.KeyHash{}
	for i, s := range sorted {
		c := s.Callable
		if i > 0 && summaryText(sorted[i-1]) == summaryText(s) {
			return nil, fmt.Errorf("library-call record: two summaries of %s", summaryText(s))
		}
		byCallee[catalogCallee(c.Identity())] = append(byCallee[catalogCallee(c.Identity())], i)
		rec.Module, rec.Version, rec.Pkg = append(rec.Module, str(c.Library.Module)), append(rec.Version, str(c.Library.Version)), append(rec.Pkg, str(c.Pkg))
		rec.Recv, rec.Name = append(rec.Recv, opt(c.Recv)), append(rec.Name, str(c.Name))
		lu, key := model.NoIndex, model.KeyHash{}
		if us := units[[3]string{c.Library.Module, c.Library.Version, c.Pkg}]; len(us) > 0 && g.LinkAbsent(us[0]) == model.ReasonInvalid {
			// a library unit whose link failed is unresolved (run.Spec.Library): its declarations are not read, and the
			// summary names no declaration, as for a version the generation does not declare
			lu = us[0]
			if decls[lu] == nil {
				ds, err := callableDecls(ctx, g, lu)
				if err != nil {
					return nil, err
				}
				decls[lu] = ds
			}
			name := c.Name
			if c.Recv != "" {
				name = c.Recv + "." + c.Name
			}
			if k, ok := decls[lu][name]; ok {
				key = k
			} else {
				lu = model.NoIndex
			}
		}
		rec.LibUnit, rec.Callee = append(rec.LibUnit, lu), append(rec.Callee, key)
		p, err := model.U32(s.Params, "parameters")
		if err != nil {
			return nil, err
		}
		r, err := model.U32(s.Results, "results")
		if err != nil {
			return nil, err
		}
		rec.Params, rec.Results = append(rec.Params, p), append(rec.Results, r)
		rec.Flags = append(rec.Flags, summaryFlags(s, base))
		if err := addSummaryRows(rec, uint32(i), s, str, opt); err != nil {
			return nil, err
		}
	}
	n, err := model.U32(len(sorted), "library summaries")
	if err != nil {
		return nil, err
	}
	rec.Head.Summaries = n
	if err := addEntries(ctx, g, rec, sorted, gaps); err != nil {
		return nil, err
	}
	demanded := make([]bool, len(sorted)) // a summary the run made, not an open one of a version it did not summarise
	isOpen := map[*lang.LibrarySummary]bool{}
	for _, s := range opens {
		isOpen[s] = true
	}
	for i, s := range sorted {
		demanded[i] = !isOpen[s]
	}
	if err := addSites(&g.Manifest, rec, sorted, byCallee, demanded, req, raw); err != nil {
		return nil, err
	}
	return rec, nil
}

func summaryText(s *lang.LibrarySummary) string {
	c := s.Callable
	return strings.Join([]string{c.Library.Module, c.Library.Version, c.Pkg, c.Recv, c.Name, c.Config}, "\x00")
}

// libraryUnits are the generation's production library units by (module, version, import path), in unit order.
func libraryUnits(g *store.Generation) map[[3]string][]uint32 {
	man := &g.Manifest
	u := &man.Units
	out := map[[3]string][]uint32{}
	for i := range u.ImportPath {
		// a language with build variants names its production units "prod"; one without names none
		if v := man.Strings.At(u.Variant[i]); u.Origin[i] != model.CodeOriginLibrary || (v != "prod" && v != "") {
			continue
		}
		l := u.Library[i]
		k := [3]string{man.Strings.At(l.Module), man.Strings.At(l.Version), model.PackageImportPath(man.Strings.At(u.ImportPath[i]))}
		out[k] = append(out[k], uint32(i))
	}
	return out
}

// summaryFlags are a summary's flags: complete, panics, never returns, variadic; ruled and conflict against base.
func summaryFlags(s *lang.LibrarySummary, base *catalog.Catalog) model.LibrarySummaryFlags {
	var f model.LibrarySummaryFlags
	if s.Complete() {
		f |= model.LibSumComplete
	}
	if s.Panics {
		f |= model.LibSumPanics
	}
	if s.NoReturn {
		f |= model.LibSumNoReturn
	}
	if s.Variadic {
		f |= model.LibSumVariadic
	}
	if es := base.LookupAt(catalogCallee(s.Callable.Identity()), s.Callable.Library.Version).Entries; len(es) > 0 {
		f |= model.LibSumRuled
		if s.Complete() && conflicts(es, s) {
			f |= model.LibSumConflict
		}
	}
	if s.StoresRead {
		f |= model.LibSumStores
	}
	return f
}

// conflicts reports whether the rules es state what reaches the callee's results differently from the complete summary
// s: an input reaching a result the rules do not state, or a stated flow the summary does not have. Rules stating no
// summary state nothing to compare.
func conflicts(es []*catalog.Entry, s *lang.LibrarySummary) bool {
	stated := map[[2]int32]bool{}
	has := false
	for _, e := range es {
		if e.Summary == nil {
			continue
		}
		has = true
		for _, f := range e.Summary.Flows {
			if f.To.Kind != model.PositionResult {
				continue
			}
			from := int32(f.From.Index)
			if f.From.Kind == model.PositionReceiver {
				from = model.InputReceiver
			}
			stated[[2]int32{from, int32(f.To.Index)}] = true
		}
	}
	if !has {
		return false
	}
	have := map[[2]int32]bool{}
	for _, f := range s.Flows {
		have[[2]int32{f.From, f.To}] = true
		if !stated[[2]int32{f.From, f.To}] {
			return true
		}
	}
	for k := range stated {
		if !have[k] {
			return true
		}
	}
	return false
}

// addSummaryRows adds summary row i's child rows.
func addSummaryRows(rec *model.LibraryCallRecord, i uint32, s *lang.LibrarySummary, str, opt func(string) model.StrIx) error {
	for _, f := range s.Flows {
		if f.To < 0 {
			return fmt.Errorf("library summary of %s: a flow to result %d", s.Callable.Name, f.To)
		}
		x := &rec.Flows
		x.Summary, x.From, x.To, x.How = append(x.Summary, i), append(x.From, f.From), append(x.To, uint32(f.To)), append(x.How, f.How)
	}
	for _, w := range s.Writes {
		x := &rec.Writes
		x.Summary, x.Below, x.From = append(x.Summary, i), append(x.Below, w.Below), append(x.From, w.From)
	}
	for _, cb := range s.Callbacks {
		c := &rec.Callbacks
		row := uint32(len(c.Summary))
		addCondition(rec, i, treeOf{callback: row, store: model.NoIndex}, model.NoIndex, cb.When, str, opt)
		mp, mr, mn := model.NoStr, model.NoStr, model.NoStr
		if m := cb.Method; m != nil {
			mp, mr, mn = opt(m.Pkg), opt(m.Recv), str(m.Name)
		}
		later := uint8(0)
		if cb.Later {
			later = 1
		}
		c.Summary, c.Input, c.Later = append(c.Summary, i), append(c.Input, cb.Input), append(c.Later, later)
		c.MethodPkg, c.MethodRecv, c.MethodName = append(c.MethodPkg, mp), append(c.MethodRecv, mr), append(c.MethodName, mn)
		for _, a := range cb.Args {
			x := &rec.CallbackArgs
			x.Callback, x.Param, x.From = append(x.Callback, row), append(x.Param, uint32(a.Param)), append(x.From, a.From)
		}
		for _, r := range cb.Results {
			x := &rec.CallbackResults
			x.Callback, x.To = append(x.Callback, row), append(x.To, uint32(r.To))
		}
	}
	for _, e := range s.Effects {
		x := &rec.Effects
		x.Summary, x.Label, x.Role, x.Input = append(x.Summary, i), append(x.Label, e.Label), append(x.Role, e.Role), append(x.Input, e.Input)
	}
	for _, l := range []struct {
		names []lang.CalleeName
		kind  model.LibrarySummaryCallKind
	}{{s.Read, model.LibSumCallRead}, {s.Stops, model.LibSumCallStop}, {s.Named, model.LibSumCallNamed}} {
		for _, n := range l.names {
			x := &rec.Calls
			x.Summary, x.Pkg, x.Recv, x.Name = append(x.Summary, i), append(x.Pkg, str(n.Pkg)), append(x.Recv, opt(n.Recv)), append(x.Name, str(n.Name))
			x.Kind = append(x.Kind, l.kind)
		}
	}
	for _, o := range s.Open {
		x := &rec.Open
		x.Summary, x.Reason, x.About = append(x.Summary, i), append(x.Reason, o.Reason), append(x.About, opt(o.About))
	}
	addCondition(rec, i, ofReturn, model.NoIndex, s.Returns, str, opt)
	for _, w := range s.Stores {
		x := &rec.Stores
		row, place, value := uint32(len(x.Summary)), model.NoIndex, model.NoIndex
		if w.Place != nil {
			place = addValue(rec, i, model.NoIndex, model.NoIndex, 0, w.Place, str, opt)
		}
		if w.Value != nil && w.Value.Kind != model.LibValueUnknown {
			value = addValue(rec, i, model.NoIndex, model.NoIndex, 0, w.Value, str, opt)
		}
		x.Summary, x.Kind, x.Place, x.Value = append(x.Summary, i), append(x.Kind, w.Kind), append(x.Place, place), append(x.Value, value)
		addCondition(rec, i, treeOf{callback: model.NoIndex, store: row}, model.NoIndex, w.When, str, opt)
	}
	for _, b := range s.Besides {
		addCondition(rec, i, ofReturn, model.NoIndex, b, str, opt)
	}
	for slot, v := range s.Values {
		if v.Kind != model.LibValueUnknown {
			addValue(rec, i, uint32(slot), model.NoIndex, 0, v, str, opt)
		}
	}
	return nil
}

// treeOf is what a condition tree is of: a callback row, a store row, or the callee's return (ofReturn).
type treeOf struct{ callback, store uint32 }

var ofReturn = treeOf{callback: model.NoIndex, store: model.NoIndex}

// addCondition adds condition c of summary row i, a part of row parent, with its values and its parts; none for a condition
// not told.
func addCondition(rec *model.LibraryCallRecord, i uint32, of treeOf, parent uint32, c *lang.SummaryCondition, str, opt func(string) model.StrIx) {
	if c == nil {
		return
	}
	left, right := model.NoIndex, model.NoIndex
	if c.Left != nil {
		left = addValue(rec, i, model.NoIndex, model.NoIndex, 0, c.Left, str, opt)
	}
	if c.Right != nil {
		right = addValue(rec, i, model.NoIndex, model.NoIndex, 0, c.Right, str, opt)
	}
	side := uint8(0)
	if c.Side {
		side = 1
	}
	x := &rec.Conditions
	row := uint32(len(x.Summary))
	x.Summary, x.Callback, x.Parent = append(x.Summary, i), append(x.Callback, of.callback), append(x.Parent, parent)
	x.Store = append(x.Store, of.store)
	x.Kind, x.Op, x.Side = append(x.Kind, c.Kind), append(x.Op, c.Op), append(x.Side, side)
	x.Left, x.Right = append(x.Left, left), append(x.Right, right)
	for _, p := range c.Parts {
		addCondition(rec, i, of, row, p, str, opt)
	}
}

// addValue adds value v of summary row i, operand slot of row parent, with its operands; it returns its row.
func addValue(rec *model.LibraryCallRecord, i, returns, parent, slot uint32, v *lang.SummaryValue, str, opt func(string) model.StrIx) uint32 {
	x := &rec.Values
	row := uint32(len(x.Summary))
	input, text := model.InputNone, model.NoStr
	if v.Kind == model.LibValueInput {
		input = v.Input
	}
	if v.Kind == model.LibValueLiteral {
		text = str(v.Text)
	}
	x.Summary, x.Returns, x.Parent = append(x.Summary, i), append(x.Returns, returns), append(x.Parent, parent)
	x.Slot, x.Kind, x.Input = append(x.Slot, slot), append(x.Kind, v.Kind), append(x.Input, input)
	x.Pkg, x.Recv, x.Name = append(x.Pkg, opt(v.Name.Pkg)), append(x.Recv, opt(v.Name.Recv)), append(x.Name, opt(v.Name.Name))
	x.Result, x.Text = append(x.Result, v.Slot), append(x.Text, text)
	for k, o := range v.Of {
		addValue(rec, i, model.NoIndex, row, uint32(k), o, str, opt)
	}
	return row
}

// catalogCallee is a callable's identity as the catalogue keys it.
func catalogCallee(c lang.CalleeName) catalog.Callee {
	return catalog.Callee{Pkg: c.Pkg, Recv: c.Recv, Name: c.Name}
}
