package gql

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/gql/callertest"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// inheritedList are the functions a list of functions names beside its rows: those of held libraries that the repository's types
// give code outside, whose code is no node of the graph.
type inheritedList struct {
	of      map[inheritedKey]query.InheritedFunction
	effects []string // the state effects asked; none: any
	asked   bool     // the question selects the list: with it not selected, its functions are a gap that names them
	rows    []*obj
	told    map[inheritedKey]*query.CallSummary // what each one's summary states; read when the first is asked
}

// inheritedKey is a function of a type, by what a type's unseen member states of it.
type inheritedKey struct{ typ, name, base, pkg string }

// inheritedDecided are the arguments of functions that are decided for a function whose code is not in the graph. Under another
// one (what it calls, reads, is named by; its kind, which the row does not state) it is not known whether the function passes, and
// it stays a gap.
var inheritedDecided = []string{"named", "in", "unit", "language", "entry", "stateEffect", "tests"}

// inheritedFor are the functions a list asked with arguments a may name; none where an argument is not decided for them.
func (e *Engine) inheritedFor(ctx context.Context, a map[string]any) (*inheritedList, error) {
	l := &inheritedList{of: map[inheritedKey]query.InheritedFunction{}, effects: listArg(a, "stateEffect")}
	for arg, v := range a {
		if v != nil && !slices.Contains(inheritedDecided, arg) {
			return l, nil
		}
	}
	if en := strArg(a, "entry"); en != "" && en != "Exported" {
		return l, nil
	}
	fs, err := e.rn.rd.InheritedFunctions(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("gql: the library functions types give code outside: %w", err)
	}
	for _, f := range fs {
		l.of[inheritedKey{f.Type, f.Name, f.Base, f.Package}] = f
	}
	return l, nil
}

// take adds member m of type t to the list if it is a function of it. known: it is, or its state effect keeps it out of what
// is asked, which is no gap.
func (l *inheritedList) take(e *Engine, t *query.UnseenMembers, m *query.UnseenMember) (listed, known bool) {
	if l == nil {
		return false, false
	}
	f, ok := l.of[inheritedKey{t.Type, m.Name, m.Base, m.Package}]
	if !ok || len(l.effects) > 0 && f.Effect == "" {
		return false, false
	}
	if len(l.effects) == 0 || slices.Contains(l.effects, f.Effect) {
		l.rows = append(l.rows, e.inheritedRow(l, t, &f))
		return true, true
	}
	return false, true
}

func (e *Engine) inheritedRow(l *inheritedList, t *query.UnseenMembers, f *query.InheritedFunction) *obj {
	o := newObj("InheritedFunction")
	o.vals["name"], o.vals["contract"], o.vals["place"] = f.Name, t.Name, fmt.Sprintf("%s:%d", t.Path, t.Line)
	o.vals["base"], o.vals["file"], o.vals["library"] = f.Base, f.Package, f.Library+"@"+f.Version
	o.vals["stateEffect"] = nilIfEmpty(f.Effect)
	summary := func(ctx context.Context) (*query.CallSummary, error) {
		if l.told == nil {
			fs, err := e.rn.rd.InheritedFunctions(ctx, true)
			if err != nil {
				return nil, fmt.Errorf("gql: what the library functions types give code outside ask and write: %w", err)
			}
			l.told = map[inheritedKey]*query.CallSummary{}
			for _, x := range fs {
				l.told[inheritedKey{x.Type, x.Name, x.Base, x.Package}] = x.Summary
			}
		}
		return l.told[inheritedKey{f.Type, f.Name, f.Base, f.Package}], nil
	}
	o.lazy["callerTests"] = func(ctx context.Context, _ call) (any, error) {
		s, err := summary(ctx)
		if err != nil {
			return nil, err
		}
		return e.callerTestsOf(callertest.Entry(s), wrap(&query.Section{Complete: true}), true), nil
	}
	o.lazy["writes"] = func(ctx context.Context, _ call) (any, error) {
		s, err := summary(ctx)
		if err != nil {
			return nil, err
		}
		return e.writesOf(fmt.Sprintf("%s:%d", t.Path, t.Line), s), nil
	}
	return o
}

// summariesAbsentGap is the gap of a list whose gaps name functions of held libraries, where the generation holds no summary of any: they
// would be in inherited, and what is missing is the index's, not the library's.
func (e *Engine) summariesAbsentGap(ctx context.Context, gaps []*obj) ([]*obj, error) {
	if !slices.ContainsFunc(gaps, func(g *obj) bool { return g.vals["reason"] == "LibraryBodyNotImported" }) {
		return nil, nil
	}
	why, err := e.rn.rd.SummariesAbsent(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: whether the library summaries are absent: %w", err)
	}
	if why == "" {
		return nil, nil
	}
	g := newObj("Gap")
	g.vals["kind"], g.vals["reason"] = "absent", "InternalFailure" // a record is stored absent only where its run failed (pipeline libraryCallsRun)
	g.vals["read"] = why + ": inherited lists no function of a library, and the tests found in each are not known"
	return []*obj{g}, nil
}

// inheritedNotAsked says that n functions are in the list the question does not select.
func inheritedNotAsked(n int) string {
	if n == 1 {
		return "1 inherited function is in `inherited`, not in these rows"
	}
	return fmt.Sprintf("%d inherited functions are in `inherited`, not in these rows", n)
}
