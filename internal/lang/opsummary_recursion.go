package lang

import (
	"fmt"
	"math"
	"reflect"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Recursion. A callee met again while its own summary is being read is not read a second time: the call applies the
// callee's summary so far (empty at first), and the callee is read again with what that reading found until a
// reading finds nothing more. A summary only grows from one reading to the next — the reading is the same code over
// a summary that grew, and every row comes from a finite set fixed by the code (inputs × result slots, inputs ×
// inputs, the callees and members the bodies name) — so the readings end.
//
// A callee read while another, deeper on the stack, is still being read may have applied that one's summary so far:
// its own summary is then tentative. It stands until a summary so far it may rest on changes, and is the callee's
// summary once the deepest callable it rests on is finished. A tentative summary recorded while a callable was being
// read may rest on that callable's summary so far (directly, or through a callee that applied it); one recorded before
// the callable was put on the stack cannot, since the callable's summary so far did not exist then. So a change of a
// callable's summary so far makes stale exactly the tentative summaries recorded during its readings: a sibling read
// before it stands (re-reading every tentative summary at each change made n recursive siblings cost about 3^n
// readings, TestSummarize_recursionSiblingsLinear).

// sumTentative is a summary that applied the summary so far of a callable still being read: low is the stack index
// of the deepest such callable, and made its stamp (OpSummarizer.made: the order it was recorded in).
type sumTentative struct {
	sum  *LibrarySummary
	low  int
	made int
}

// recursionRounds bounds the readings of one recursive callable: beyond the first, one per row a reading can add,
// which the ops of its body bound many times over. A callable whose summary has not settled by then is open
// (NotBuilt, "recursion through"), as every recursion was before the fixed point was built.
func recursionRounds(code *SummaryCode) int { return 2*len(code.Body.Ops.Kind) + 64 }

// summary is the summary of code, computed once: read from its body, again while it is recursive and its summary
// still grows.
func (z *OpSummarizer) summary(code *SummaryCode) (*LibrarySummary, error) {
	me := code.Name
	if s, ok := z.memo[me]; ok {
		return s, nil
	}
	if t, ok := z.tentative[me]; ok {
		z.low = min(z.low, t.low)
		return t.sum, nil
	}
	d := len(z.stack)
	z.stack, z.applied = append(z.stack, me), append(z.applied, false)
	z.index[me], z.sofar[me] = d, newSumAcc(code).finish()
	outer, low, since := z.low, math.MaxInt, z.made
	defer func() {
		z.stack, z.applied = z.stack[:d], z.applied[:d]
		delete(z.index, me)
		delete(z.sofar, me)
		if low >= d {
			low = math.MaxInt // rests on nothing below this callable
		}
		z.low = min(outer, low)
	}()
	var s *LibrarySummary
	for round := 0; ; round++ {
		z.low, z.applied[d] = math.MaxInt, false
		var err error
		if s, err = z.read(code); err != nil {
			return nil, err
		}
		low = min(low, z.low)
		if !z.applied[d] || reflect.DeepEqual(s, z.sofar[me]) {
			break
		}
		if round >= recursionRounds(code) {
			s.Open = append(s.Open, SummaryOpen{Reason: model.ReasonNotBuilt, About: "recursion through " + calleeText(me)})
			break
		}
		z.sofar[me] = s
		for n, t := range z.tentative {
			if t.made > since {
				delete(z.tentative, n) // recorded during a reading of me: it may rest on the summary so far that changed
			}
		}
	}
	if low < d {
		z.made++
		z.tentative[me] = sumTentative{sum: s, low: low, made: z.made}
		return s, nil
	}
	z.memo[me] = s
	for n, t := range z.tentative {
		if t.low >= d {
			z.memo[n] = t.sum // what it rested on is finished and did not change after it was read
			delete(z.tentative, n)
		}
	}
	return s, nil
}

// read reads code's body once into a summary.
func (z *OpSummarizer) read(code *SummaryCode) (*LibrarySummary, error) {
	z.reads++
	a := newSumAcc(code)
	f := &sumFrame{z: z, sumAcc: a, code: code, body: code.Body, params: summaryInputs(code.Params)}
	f.recv = summaryInput(model.InputReceiver)
	if err := f.run(); err != nil {
		return nil, fmt.Errorf("summary of %s: %w", calleeText(code.Name), err)
	}
	for slot, v := range f.ret {
		a.result(slot, v)
	}
	a.sum.NoReturn = !f.returns
	z.sites[code.Name] = a.sites
	return a.finish(), nil
}

// recursive applies, at a call of a callee whose summary is being read (stack index d), its summary so far.
func (f *sumFrame) recursive(name CalleeName, d int, in sumInvocation) []sumValue {
	z := f.z
	z.low, z.applied[d] = min(z.low, d), true
	return f.applySummary(z.sofar[name], in)
}
