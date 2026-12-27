package golang

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// sumBuild collects the summary's facts in the emitting pass.
type sumBuild struct {
	flows   map[[2]int32]model.FlowHow
	writes  map[[2]int32]bool
	effects map[lang.SummaryEffect]bool
	cbRes   map[[3]int32]bool // (callback, result slot of the invocation, the callee's result slot)
	panics  bool
	read    map[lang.CalleeName]bool
	stop    map[lang.CalleeName]bool
	named   map[lang.CalleeName]bool
	open    map[lang.SummaryOpen]bool
	noRet   bool
}

func newSumBuild() sumBuild {
	return sumBuild{flows: map[[2]int32]model.FlowHow{}, writes: map[[2]int32]bool{}, effects: map[lang.SummaryEffect]bool{},
		cbRes: map[[3]int32]bool{}, read: map[lang.CalleeName]bool{}, stop: map[lang.CalleeName]bool{}, named: map[lang.CalleeName]bool{}, open: map[lang.SummaryOpen]bool{}}
}

// build assembles the summary from the emitting pass.
func (w *walk) build() *lang.LibrarySummary {
	b := &w.sum
	s := &lang.LibrarySummary{NoReturn: b.noRet}
	s.Params, s.Variadic, s.Results = declaredSignature(w.info, w.fd)
	for k, how := range b.flows {
		s.Flows = append(s.Flows, lang.SummaryFlow{From: k[0], To: k[1], How: how})
	}
	sort.Slice(s.Flows, func(i, j int) bool {
		a, c := s.Flows[i], s.Flows[j]
		return a.From < c.From || a.From == c.From && a.To < c.To
	})
	for i, cb := range w.cbs {
		sc := lang.SummaryCallback{Input: cb.input, Method: cb.method, Later: cb.later}
		for a := range cb.args {
			sc.Args = append(sc.Args, lang.SummaryArg{Param: a[0], From: a[1]})
		}
		sort.Slice(sc.Args, func(x, y int) bool {
			return sc.Args[x].Param < sc.Args[y].Param || sc.Args[x].Param == sc.Args[y].Param && sc.Args[x].From < sc.Args[y].From
		})
		for k := range b.cbRes {
			if k[0] == int32(i) {
				sc.Results = append(sc.Results, lang.SummaryCallbackResult{Result: k[1], To: k[2]})
			}
		}
		sort.Slice(sc.Results, func(x, y int) bool {
			return sc.Results[x].Result < sc.Results[y].Result || sc.Results[x].Result == sc.Results[y].Result && sc.Results[x].To < sc.Results[y].To
		})
		s.Callbacks = append(s.Callbacks, sc)
	}
	// in an order of the rows' own: the order they were found in is the callees', and round a recursive group it turns
	// with every round
	slices.SortFunc(s.Callbacks, compareCallbacks)
	b.state(s)
	return s
}

// state writes to s, sorted, what the summary states beside its flows and callbacks.
func (b *sumBuild) state(s *lang.LibrarySummary) {
	s.Panics, s.Writes, s.Effects, s.Open = b.panics, nil, nil, nil
	for k := range b.writes {
		s.Writes = append(s.Writes, lang.SummaryWrite{Below: k[0], From: k[1]})
	}
	sort.Slice(s.Writes, func(i, j int) bool {
		a, c := s.Writes[i], s.Writes[j]
		return a.Below < c.Below || a.Below == c.Below && a.From < c.From
	})
	for e := range b.effects {
		s.Effects = append(s.Effects, e)
	}
	sort.Slice(s.Effects, func(i, j int) bool {
		a, c := s.Effects[i], s.Effects[j]
		return a.Label < c.Label || a.Label == c.Label && (a.Role < c.Role || a.Role == c.Role && a.Input < c.Input)
	})
	list := func(m map[lang.CalleeName]bool, skip ...map[lang.CalleeName]bool) []lang.CalleeName {
		var out []lang.CalleeName
		for n := range m {
			kept := true
			for _, sk := range skip {
				kept = kept && !sk[n]
			}
			if kept {
				out = append(out, n)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Less(out[j]) })
		return out
	}
	s.Read, s.Stops, s.Named = list(b.read), list(b.stop, b.read), list(b.named, b.read, b.stop)
	for o := range b.open {
		s.Open = append(s.Open, o)
	}
	sort.Slice(s.Open, func(i, j int) bool {
		return s.Open[i].Reason < s.Open[j].Reason || s.Open[i].Reason == s.Open[j].Reason && s.Open[i].About < s.Open[j].About
	})
}

// take adds what a callee's summary s states beside its flows, writes and callbacks, in being the inputs of this
// summary each of s's inputs is given (whole: unchanged).
func (b *sumBuild) take(s *lang.LibrarySummary, in func(int32) map[int32]bool) {
	b.takeEffects(s.Effects, in)
	b.panics = b.panics || s.Panics
	for _, n := range s.Read {
		b.read[n] = true
	}
	for _, n := range s.Named {
		b.named[n] = true
	}
	for _, n := range s.Stops {
		b.stop[n] = true
	}
	for _, o := range s.Open {
		b.open[o] = true
	}
}

// takeEffects adds a callee's effects about the inputs they are given here.
func (b *sumBuild) takeEffects(effects []lang.SummaryEffect, in func(int32) map[int32]bool) {
	for _, e := range effects {
		if e.Input == model.InputNone {
			b.effects[e] = true
			continue
		}
		ins := in(e.Input)
		if len(ins) == 0 {
			b.effects[lang.SummaryEffect{Label: e.Label, Role: e.Role, Input: model.InputNone}] = true
		}
		for i, whole := range ins {
			b.effects[lang.SummaryEffect{Label: e.Label, Role: wholeRole(e.Role, whole), Input: i}] = true
		}
	}
}

// size is the number of rows state writes, at the least: it grows exactly when take adds something.
func (b *sumBuild) size() int {
	n := len(b.writes) + len(b.effects) + len(b.read) + len(b.stop) + len(b.named) + len(b.open)
	if b.panics {
		n++
	}
	return n
}

// compareCallbacks orders callback rows by all they state: two that compare equal are the same.
func compareCallbacks(a, b lang.SummaryCallback) int {
	function := func(c lang.SummaryCallback) (int, lang.CalleeName) {
		if c.Method == nil {
			return 0, lang.CalleeName{}
		}
		return 1, *c.Method
	}
	af, am := function(a)
	bf, bm := function(b)
	later := func(c lang.SummaryCallback) int {
		if c.Later {
			return 1
		}
		return 0
	}
	return cmp.Or(cmp.Compare(a.Input, b.Input), cmp.Compare(af, bf), cmp.Compare(am.Pkg, bm.Pkg), cmp.Compare(am.Recv, bm.Recv),
		cmp.Compare(am.Name, bm.Name), cmp.Compare(later(a), later(b)),
		slices.CompareFunc(a.Args, b.Args, func(x, y lang.SummaryArg) int {
			return cmp.Or(cmp.Compare(x.Param, y.Param), cmp.Compare(x.From, y.From))
		}),
		slices.CompareFunc(a.Results, b.Results, func(x, y lang.SummaryCallbackResult) int {
			return cmp.Or(cmp.Compare(x.Result, y.Result), cmp.Compare(x.To, y.To))
		}))
}

// declaredSignature is fd's parameters, whether the last is variadic, and its results, as the type checker declares
// them (none when it declares no function for fd).
func declaredSignature(info *types.Info, fd *ast.FuncDecl) (params int, variadic bool, results int) {
	f, ok := info.Defs[fd.Name].(*types.Func)
	if !ok {
		return 0, false, 0
	}
	sig := f.Type().(*types.Signature)
	return sig.Params().Len(), sig.Variadic(), sig.Results().Len()
}

func (w *walk) opened(why model.Reason, about string) {
	if w.emit {
		w.sum.open[lang.SummaryOpen{Reason: why, About: about}] = true
	}
}

// openedAt is opened with the place of n after about, made only where the row is kept.
func (w *walk) openedAt(why model.Reason, about string, n ast.Node) {
	if w.emit {
		w.opened(why, about+" at "+w.where(n))
	}
}

func (w *walk) where(n ast.Node) string {
	p := w.lp.fset.Position(n.Pos())
	return fmt.Sprintf("%s:%d", p.Filename, p.Line)
}

// errorIn reports the first syntax or type error of the package inside fd's source (its reason and where), or one with
// no position (it may be anywhere).
func (lp *loadedPkg) errorIn(fd *ast.FuncDecl) (model.Reason, string, bool) {
	start, end := lp.fset.Position(fd.Pos()), lp.fset.Position(fd.End())
	for _, e := range lp.errs {
		if e.offset < 0 || e.file == start.Filename && start.Offset <= e.offset && e.offset < end.Offset {
			why := model.ReasonTypeCheckError
			if e.syntax {
				why = model.ReasonParseRecovery
			}
			return why, fmt.Sprintf("%s: %s", start.Filename, e.msg), true
		}
	}
	return model.ReasonInvalid, "", false
}
