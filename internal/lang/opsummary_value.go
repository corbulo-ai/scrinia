package lang

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// sumValue is what a summary knows of one value of a followed body: the inputs of the summarised callable it is
// (HowCopy) or is computed from (HowDerived), the functions it may be, the callback results it holds, and the
// members of inputs it is (a method read from an input). A value with none of them is one the library makes.
type sumValue struct {
	in map[int32]model.FlowHow
	// may are the inputs among them that a call of the value may run: not one a closure only captured
	may map[int32]bool
	fns []sumFn
	cbs map[sumCallbackResult]bool
	of  map[sumMember]bool
	// below are the inputs whose memory the value is: the input itself, or a part read from it. A write through
	// the value writes below them; a value only computed from an input (an object the library made that holds it)
	// is no memory of it.
	below map[int32]bool
}

// sumCallbackResult is result number result of an invocation of callback cb.
type sumCallbackResult struct {
	cb     sumCallback
	result int32
}

// sumMember is the member name read from input in.
type sumMember struct {
	in   int32
	name CalleeName
}

// sumFn is a function a value may be: a callee named statically, or a closure of the followed body with the cells of
// the locals it captures, made by code (whose Closures hold the closures its body makes in turn).
type sumFn struct {
	static   bool
	outside  bool // static: the code that runs is outside, whatever declares it (RunsOutside)
	name     CalleeName
	body     *model.Body
	closure  SummaryClosure
	captures []*sumValue
	code     *SummaryCode
}

// grow adds src to v, each input at least as changed as how; it reports whether v grew.
func (v *sumValue) grow(src sumValue, how model.FlowHow) bool {
	grew := false
	for in, h := range src.in {
		if h < how {
			h = how
		}
		if old, ok := v.in[in]; !ok || h > old {
			if v.in == nil {
				v.in = map[int32]model.FlowHow{}
			}
			v.in[in], grew = h, true
		}
	}
	for in := range src.may {
		if !v.may[in] {
			if v.may == nil {
				v.may = map[int32]bool{}
			}
			v.may[in], grew = true, true
		}
	}
	for c := range src.cbs {
		if !v.cbs[c] {
			if v.cbs == nil {
				v.cbs = map[sumCallbackResult]bool{}
			}
			v.cbs[c], grew = true, true
		}
	}
	if how != model.HowCopy {
		return grew // a value computed from a function, a method or an input's memory is none of them
	}
	if v.part(src) {
		grew = true
	}
	for m := range src.of {
		if !v.of[m] {
			if v.of == nil {
				v.of = map[sumMember]bool{}
			}
			v.of[m], grew = true, true
		}
	}
	for _, f := range src.fns {
		if !v.has(f) {
			v.fns, grew = append(v.fns, f), true
		}
	}
	return grew
}

// part makes v memory of the inputs src is memory of; it reports whether v grew.
func (v *sumValue) part(src sumValue) bool {
	grew := false
	for k := range src.below {
		if !v.below[k] {
			if v.below == nil {
				v.below = map[int32]bool{}
			}
			v.below[k], grew = true, true
		}
	}
	return grew
}

// has reports whether v may be function f.
func (v *sumValue) has(f sumFn) bool {
	for _, g := range v.fns {
		if g.static == f.static && g.outside == f.outside && g.name == f.name && g.closure == f.closure && g.body == f.body {
			return true
		}
	}
	return false
}

// handed reports whether v carries anything of the summarised callable's inputs or of a callback's result.
func (v *sumValue) handed() bool { return len(v.in) > 0 || len(v.cbs) > 0 }
