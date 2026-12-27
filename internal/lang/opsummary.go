package lang

import (
	"fmt"
	"math"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The op summariser summarises a library callable from its translated ops: what a call into it
// does with the values it is handed, read from the callable's body and from the bodies of the callees the line of
// §2 follows. It is the summariser of every language whose front end translates a body into ops: the front end
// gives the code of one callable at a time (SummarySource), it reads no syntax and names no language.
//
// The line (§2). A call in a followed body whose callee the catalogue rules stops there (the rule's statement is
// applied). A call handed a value of the summarised callable's inputs, or whose value is returned, written or
// handed on, is followed: its callee's own summary is computed once and applied. Any other call is only named. A
// callee that cannot be read opens the summary with the reason the front end gives; nothing is guessed.

// SummaryCode is one callable's translated code.
type SummaryCode struct {
	Name     CalleeName
	Body     *model.Body
	Params   int  // declared parameters
	Variadic bool // the last parameter takes the remaining arguments
	Results  int  // declared results
	// Closures are the bodies of the closures the callable's code makes, by the symbol the op making one names.
	Closures map[SummaryClosure]*model.Body
	// Bound are the captured variables of the callable that are bound once, by capture position (the position its
	// CaptureIn ops read): the front end establishes that the variable is written exactly once, by code that runs
	// before the callable is made, and by nothing else anywhere. Any other capture is not bound: its value is not
	// established.
	Bound map[uint32]SummaryCapture
}

// SummaryCapture is the value of a captured variable bound once: local Local of the code that declares it (Owner),
// once Owner's code has run. Owner's own captures are bound by its own Bound.
type SummaryCapture struct {
	Owner *SummaryCode
	Local model.LocalIx
}

// SummaryClosure names a closure as the op making it does: its symbol's package, receiver, name and ordinal.
type SummaryClosure struct {
	Pkg, Recv, Name string
	Ord             uint32
}

// SummaryRun is whose code a reference in a followed body runs.
type SummaryRun uint8

// Whose code a reference runs.
const (
	RunsNamed   SummaryRun = iota // the callable given: a library's, read by SummaryCode
	RunsOwn                       // a method the repository gives the object the code runs on: a callback of the receiver, not followed
	RunsOutside                   // code outside, whatever declares it: not followed
)

// SummaryDispatch is a SummarySource whose methods run as the object they are called on chooses them.
type SummaryDispatch interface {
	// Runs is what reference r of body b, in the code of callable in, runs; name is the callable its symbol names.
	Runs(in CalleeName, b *model.Body, r model.FuncRefView, name CalleeName) (CalleeName, SummaryRun)
}

// SummarySource reads the code of library callables for the summaries of one run.
type SummarySource interface {
	// SummaryCode is callee's code. reason is why it cannot be read (model.ReasonInvalid: it can): a declaration without a
	// body, a dependency not held, a callee whose declaration is not established. The summary following the call
	// is open with it.
	SummaryCode(callee CalleeName) (code *SummaryCode, reason model.Reason, err error)
	// Version is the version the catalogue's rules of package pkg are looked up at ("" for none).
	Version(pkg string) string
}

// OpSummarizer computes the summaries of one run: the summaries of followed callees are computed once.
type OpSummarizer struct {
	src   SummarySource
	rules LibraryRules
	memo  map[CalleeName]*LibrarySummary
	// The callables being read (opsummary_recursion.go): their names from the outermost in, each one's index, its
	// summary so far, whether a call applied it during the present reading, the summaries that rest on one, and the
	// lowest index a summary so far was applied at since the reading in progress began.
	stack     []CalleeName
	index     map[CalleeName]int
	sofar     map[CalleeName]*LibrarySummary
	applied   []bool
	tentative map[CalleeName]sumTentative
	// made counts the tentative summaries recorded: each one's stamp (sumTentative.made)
	made int
	low  int
	// closureReads counts the closure bodies read (sumFrame.closure): what the readings of one run cost.
	closureReads int
	// reads counts the callable bodies read (read): each summary's first reading and its recursion rounds
	reads int64
	// bound are the values of the captured variables bound once read so far (opsummary_bound.go), and the ones
	// being read.
	bound   map[SummaryCapture]*sumValue
	binding map[SummaryCapture]bool
	// AsDeployed: the source gives the code a call runs in the program as it is deployed, so a method named statically is the
	// one that runs; and what a callee asks is read whatever the call hands it (§2, what decides whether the callable returns).
	AsDeployed bool
	// StoresArgument is which argument of a call of the language's own function is written to what outlasts the program's run (assembly's
	// sstore); -1 for none. nil: the language has no such function.
	StoresArgument func(CalleeName) int
	// OwnFunction reports a function of the language itself: it writes nothing that outlasts the call but what StoresArgument says.
	// EntersOther reports one that enters the code at an address, which runs on its own state. nil: the language has none.
	OwnFunction, EntersOther func(CalleeName) bool
	// OnlyReads reports a function that by its declaration writes no state, nor does what overrides it. nil: the language declares none so.
	OnlyReads func(CalleeName) bool
	conds     map[CalleeName]*condSummary // what each callable read so far asks (opsummary_condition.go)
	comps     condComponents
	sites     map[CalleeName]map[sumCallback]map[model.OpIx]bool // per callable, the ops of its body that invoke each input
}

// NewOpSummarizer returns a summarizer reading code from src and stopping at rules.
func NewOpSummarizer(src SummarySource, rules LibraryRules) *OpSummarizer {
	return &OpSummarizer{src: src, rules: rules, memo: map[CalleeName]*LibrarySummary{}, index: map[CalleeName]int{},
		sofar: map[CalleeName]*LibrarySummary{}, tentative: map[CalleeName]sumTentative{}, low: math.MaxInt,
		bound: map[SummaryCapture]*sumValue{}, binding: map[SummaryCapture]bool{},
		conds: map[CalleeName]*condSummary{}, sites: map[CalleeName]map[sumCallback]map[model.OpIx]bool{}}
}

// Summarize is the summary of callable c, whose code is code. It is not safe for concurrent use.
func (z *OpSummarizer) Summarize(c LibraryCallable, code *SummaryCode) (*LibrarySummary, error) {
	s, err := z.summary(code)
	if err != nil {
		return nil, err
	}
	out := *s
	out.Callable = c
	conds, err := z.conditions(code)
	if err != nil {
		return nil, err
	}
	if conds != nil {
		out.Returns, out.Values, out.Besides = conds.returns, conds.results, conds.besides
		out.Stores, out.StoresRead = conds.stores, z.AsDeployed
		out.Callbacks = append([]SummaryCallback(nil), s.Callbacks...)
		for i := range out.Callbacks {
			cb := &out.Callbacks[i]
			k := sumCallback{input: cb.Input, later: cb.Later}
			if cb.Method != nil {
				k.method, k.bound = *cb.Method, true
			}
			cb.When = conds.callbacks[k]
		}
	}
	return &out, nil
}

// Reads is how many callable bodies the summarizer has read (a body read again in a recursion round counts again).
func (z *OpSummarizer) Reads() int64 { return z.reads }

// inputs are the values of a summarised callable's n parameters: parameter i is input i.
func summaryInputs(n int) []sumValue {
	out := make([]sumValue, n)
	for i := range out {
		out[i] = summaryInput(int32(i))
	}
	return out
}

// input is the value of input k: the input unchanged, and its memory.
func summaryInput(k int32) sumValue {
	return sumValue{in: map[int32]model.FlowHow{k: model.HowCopy}, may: map[int32]bool{k: true}, below: map[int32]bool{k: true}}
}

// calleeText prints a callee's identity.
func calleeText(c CalleeName) string {
	if c.Recv != "" {
		return c.Pkg + "." + c.Recv + "." + c.Name
	}
	return c.Pkg + "." + c.Name
}

// callback identifies one callback row of a summary: the input invoked, the method of it and whether later.
type sumCallback struct {
	input  int32
	method CalleeName
	bound  bool // method names a method of the input (else the input itself is the function)
	later  bool
}

// sumAcc gathers one summary's rows.
type sumAcc struct {
	sum       LibrarySummary
	flows     map[[2]int32]model.FlowHow
	writes    map[SummaryWrite]bool
	callbacks map[sumCallback]map[SummaryArg]bool
	cbResults map[sumCallback]map[SummaryCallbackResult]bool
	sites     map[sumCallback]map[model.OpIx]bool // the ops invoking each input; nestedSite: an op of a closure
	effects   map[SummaryEffect]bool
	calls     [3]map[CalleeName]bool // read, stops, named
	open      map[SummaryOpen]bool
	readings  map[string]*sumReading // the closure bodies read, by invocation (sumFrame.readingKey)
	cellVer   map[*sumValue]uint64   // how many times each local cell grew
}

const (
	sumCallRead = iota
	sumCallStop
	sumCallNamed
)

func newSumAcc(code *SummaryCode) *sumAcc {
	a := &sumAcc{flows: map[[2]int32]model.FlowHow{}, writes: map[SummaryWrite]bool{}, callbacks: map[sumCallback]map[SummaryArg]bool{},
		cbResults: map[sumCallback]map[SummaryCallbackResult]bool{}, effects: map[SummaryEffect]bool{}, open: map[SummaryOpen]bool{},
		sites:    map[sumCallback]map[model.OpIx]bool{},
		readings: map[string]*sumReading{}, cellVer: map[*sumValue]uint64{}}
	for i := range a.calls {
		a.calls[i] = map[CalleeName]bool{}
	}
	a.sum.Params, a.sum.Variadic, a.sum.Results = code.Params, code.Variadic, code.Results
	a.calls[sumCallRead][code.Name] = true
	return a
}

// result records value v reaching result slot.
func (a *sumAcc) result(slot int, v sumValue) {
	for in, how := range v.in {
		k := [2]int32{in, int32(slot)}
		if old, ok := a.flows[k]; !ok || how > old {
			a.flows[k] = how
		}
	}
	for cr := range v.cbs {
		if a.cbResults[cr.cb] == nil {
			a.cbResults[cr.cb] = map[SummaryCallbackResult]bool{}
		}
		a.cbResults[cr.cb][SummaryCallbackResult{Result: cr.result, To: int32(slot)}] = true
	}
}

// opened records that the summary is open for reason, about what.
func (a *sumAcc) opened(reason model.Reason, about string) {
	a.open[SummaryOpen{Reason: reason, About: about}] = true
}

// invoked records that op at invokes cb, handing parameter p values of the inputs in from.
func (a *sumAcc) invoked(at model.OpIx, cb sumCallback, params map[int32]map[int32]bool) {
	if a.sites[cb] == nil {
		a.sites[cb] = map[model.OpIx]bool{}
	}
	a.sites[cb][at] = true
	if a.callbacks[cb] == nil {
		a.callbacks[cb] = map[SummaryArg]bool{}
	}
	for p, from := range params {
		for in := range from {
			a.callbacks[cb][SummaryArg{Param: p, From: in}] = true
		}
	}
}

// finish is the summary with every list sorted and distinct.
func (a *sumAcc) finish() *LibrarySummary {
	s := &a.sum
	for k, how := range a.flows {
		s.Flows = append(s.Flows, SummaryFlow{From: k[0], To: k[1], How: how})
	}
	sort.Slice(s.Flows, func(i, j int) bool {
		x, y := s.Flows[i], s.Flows[j]
		return x.From < y.From || x.From == y.From && x.To < y.To
	})
	for w := range a.writes {
		s.Writes = append(s.Writes, w)
	}
	sort.Slice(s.Writes, func(i, j int) bool {
		x, y := s.Writes[i], s.Writes[j]
		return x.Below < y.Below || x.Below == y.Below && x.From < y.From
	})
	for cb, args := range a.callbacks {
		row := SummaryCallback{Input: cb.input, Later: cb.later}
		if cb.bound {
			m := cb.method
			row.Method = &m
		}
		for x := range args {
			row.Args = append(row.Args, x)
		}
		sort.Slice(row.Args, func(i, j int) bool {
			x, y := row.Args[i], row.Args[j]
			return x.Param < y.Param || x.Param == y.Param && x.From < y.From
		})
		for r := range a.cbResults[cb] {
			row.Results = append(row.Results, r)
		}
		sort.Slice(row.Results, func(i, j int) bool {
			x, y := row.Results[i], row.Results[j]
			return x.Result < y.Result || x.Result == y.Result && x.To < y.To
		})
		s.Callbacks = append(s.Callbacks, row)
	}
	sort.Slice(s.Callbacks, func(i, j int) bool {
		return summaryCallbackText(&s.Callbacks[i]) < summaryCallbackText(&s.Callbacks[j])
	})
	for e := range a.effects {
		s.Effects = append(s.Effects, e)
	}
	sort.Slice(s.Effects, func(i, j int) bool {
		x, y := s.Effects[i], s.Effects[j]
		if x.Label != y.Label {
			return x.Label < y.Label
		}
		return x.Role < y.Role || x.Role == y.Role && x.Input < y.Input
	})
	for i, dst := range []*[]CalleeName{&s.Read, &s.Stops, &s.Named} {
		for c := range a.calls[i] {
			if i == sumCallNamed && (a.calls[sumCallRead][c] || a.calls[sumCallStop][c]) {
				continue // a callee followed or stopped at once is not also only named
			}
			*dst = append(*dst, c)
		}
		sort.Slice(*dst, func(x, y int) bool { return (*dst)[x].Less((*dst)[y]) })
	}
	for o := range a.open {
		s.Open = append(s.Open, o)
	}
	sort.Slice(s.Open, func(i, j int) bool {
		x, y := s.Open[i], s.Open[j]
		return x.Reason < y.Reason || x.Reason == y.Reason && x.About < y.About
	})
	return s
}

// summaryCallbackText orders callback rows: by input, method, then later.
func summaryCallbackText(c *SummaryCallback) string {
	m := ""
	if c.Method != nil {
		m = calleeText(*c.Method)
	}
	return fmt.Sprintf("%012d\x00%s\x00%t", int64(c.Input)+1<<32, m, c.Later)
}
