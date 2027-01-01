package bindings

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
)

// What only a module that imports the application could add to a list of the graph: a type of its own for an interface, or a call of an
// exported function. The graph lists all that the application has, says that the list is not complete, and names these (onlyOtherModules, at
// each gap). What is checked here is the application, so such a list is taken for whole, and each result that came to one says on what that
// rests.

// The names under which a gap, or an operation, has these, and what an operation runs.
const (
	onlyOthers       = "onlyOtherModules"
	calleeOnlyOthers = "calleeOnlyOtherModules"
	itsCallee        = "callee"
	itsCalleeGaps    = "calleeGaps"
	openCallers      = "open_caller_set"
)

// NoOtherCalls is what a result rests on that took the callers of these functions which the graph lists for all.
func NoOtherCalls(functions []string) string {
	return "no other module calls " + some(functions, "exported function that leads here", "exported functions that lead here")
}

// some names the first of many, and how many more there are: what leads to a place may be hundreds.
func some(names []string, one, many string) string {
	const most = 3
	more := len(names) - most
	if more <= 0 {
		return strings.Join(names, ", ")
	}
	what := many
	if more == 1 {
		what = one
	}
	return fmt.Sprintf("%s and %d more %s", strings.Join(names[:most], ", "), more, what)
}

func noOtherType(interfaces []string) string {
	return "no other module brings a type of its own for " + some(interfaces, "interface that is called through here", "interfaces that are called through here")
}

// taking is what was taken so: a function that another module may call, or an interface that it may have a type for.
type taking struct {
	name  string
	calls bool
}

// noOther is what a result rests on that took such lists for whole.
func noOther(all []taking) (out []string) {
	var calls, types []string
	for _, t := range all {
		if t.calls {
			calls = append(calls, t.name)
		} else {
			types = append(types, t.name)
		}
	}
	if len(types) > 0 {
		out = append(out, noOtherType(types))
	}
	if len(calls) > 0 {
		out = append(out, NoOtherCalls(calls))
	}
	return out
}

// others is what was taken so on the way to an answer.
type others struct {
	mu sync.Mutex
	of map[taking]bool
}

type othersKey struct{}

// in is a context in which what is asked is written down in o.
func (o *others) in(ctx context.Context) context.Context {
	return context.WithValue(ctx, othersKey{}, o)
}

func (o *others) add(all ...taking) {
	if len(all) == 0 {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.of == nil {
		o.of = map[taking]bool{}
	}
	for _, t := range all {
		o.of[t] = true
	}
}

func (o *others) all() []taking {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.SortedFunc(maps.Keys(o.of), func(a, b taking) int { return cmp.Compare(a.name, b.name) })
}

// restsOnOthers writes these down for whoever asks in the context.
func restsOnOthers(ctx context.Context, all []taking) {
	if o, _ := ctx.Value(othersKey{}).(*others); o != nil {
		o.add(all...)
	}
}

// aheadOfNeed is a context for what is asked before it is known to be needed: nothing is written down of it for whoever asks. An answer
// keeps what it rests on, and that is written down when the answer is used (made).
func aheadOfNeed(ctx context.Context) context.Context {
	return context.WithValue(ctx, othersKey{}, (*others)(nil))
}

// takesForWhole has the answer's operation say that all that it runs is known, where only another module could add to it. Where the
// application has no implementation, nothing is known of what runs, and it stays as it is.
func takesForWhole(in map[string]any) (all []taking) {
	names, _ := in[calleeOnlyOthers].([]any)
	runs, _ := in[itsCallee].([]any)
	if len(names) == 0 || len(runs) == 0 {
		return nil
	}
	in[gapLists[itsCalleeGaps]] = true
	return takenOf(names, false)
}

// takenAt is what the gap of a list names so, where the list may be taken for whole.
func takenAt(in map[string]any, list string, gap any) []taking {
	g, _ := gap.(map[string]any)
	names, _ := g[onlyOthers].([]any)
	if runs, _ := in[itsCallee].([]any); list == itsCalleeGaps && len(runs) == 0 {
		return nil
	}
	return takenOf(names, g["kind"] == openCallers)
}

func takenOf(names []any, calls bool) (all []taking) {
	for _, n := range names {
		if name, is := n.(string); is {
			all = append(all, taking{name, calls})
		}
	}
	return all
}
