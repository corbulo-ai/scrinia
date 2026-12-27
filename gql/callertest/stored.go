package callertest

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// What a call writes to storage of its caller, or as its caller decides, it can test there later in the same call: a lock that keeps who
// holds it, an owner set where there is none, a flag set under a test of the caller, an entry under its key. A condition that reads such
// a variable, whatever entry of it, is not read. That is coarse: only a read that stands before the write in the same function is known
// to come first (the first time that code runs, which is what the condition is told for). A variable is told by its name, which two
// declarations may share; a place without one (an assembly slot, a storage pointer a function computes) is any.
// Not seen: a library's function that tests, itself, the variable it wrote before under the caller's key, or where it is called only under
// a test of the caller. One that branches on the caller itself is not told as a whole (libraryCall.decides).

// anyPlace is a place in storage whose variable is not told.
const anyPlace = "?"

// callerWrite is a write to storage that the caller has a part in.
type callerWrite struct {
	place string // the variable
	at    string // the operation, or the call of the library's function that writes
	// value: the caller is in what is written; else it has a part in whether, or under which key
	library, value bool
}

// stored are the call's writes the caller has a part in.
func (a *answer) stored() []callerWrite {
	if a.keepsMade {
		return a.keeps
	}
	a.keepsMade = true
	type write struct {
		callerWrite
		of func() bool
	}
	var writes []write
	under := a.underCaller()
	for fn, es := range a.out["stores at"] {
		for _, e := range es {
			w, x := e.To, a.operands("operand", e.To)
			place := a.place(w)
			if place == "" {
				continue
			}
			writes = append(writes, write{callerWrite{place, w, false, true}, func() bool { return a.holdsCaller(x[2]) }},
				write{callerWrite{place, w, false, false}, func() bool { return under(fn, w) || a.keyHoldsCaller(w) }})
		}
	}
	for fn, es := range a.out["calls at"] {
		for _, e := range es {
			c := e.To
			if storesWord[builtin(a.attr(c, "callee"))] {
				x := a.operands("operand", c)
				writes = append(writes, write{callerWrite{anyPlace, c, false, true}, func() bool { return a.holdsCaller(x[4]) }},
					write{callerWrite{anyPlace, c, false, false}, func() bool { return under(fn, c) || a.holdsCaller(x[3]) }})
			}
			l := &libraryCall{answer: a, at: c, x: a.operands("operand", c)}
			for _, s := range a.library[c] {
				for _, w := range s.Stores {
					value := w.Kind == query.LibraryStores
					writes = append(writes, write{callerWrite{l.place(w.Right), c, true, value}, func() bool { return l.holdsCaller(w.Left) || !value && l.ofCaller(w.Left) }})
					if value {
						writes = append(writes, write{callerWrite{l.place(w.Right), c, true, false}, func() bool { return under(fn, c) }})
					}
				}
			}
		}
	}
	for grown := true; grown; { // what is read from one of them and written to another is of the caller there too
		grown = false
		for i, w := range writes {
			if w.of != nil && w.of() {
				a.keeps, writes[i].of, grown = append(a.keeps, w.callerWrite), nil, true
			}
		}
	}
	return a.keeps
}

// underCaller tells of operation x of function fn whether it runs only on one side of a test of the caller that stops nobody: past a
// branch in fn, or in a function, or a modifier's body, that is run from such a place.
func (a *answer) underCaller() func(fn, x string) bool {
	branch := map[string]bool{}
	past := func(x string) bool {
		for _, at := range a.to("stands in", x) {
			for b, side := range a.sides(at) {
				of, ok := branch[b]
				if !ok {
					p := first(a.to("tests", b))
					of = p != "" && slices.ContainsFunc(a.parts(p, true), a.isPrincipal)
					branch[b] = of
				}
				if of && !a.reverts(b, !side) {
					return true
				}
			}
		}
		return false
	}
	whole := map[string]bool{} // the functions run under one
	runs := func(c string) []string {
		var out []string
		for _, p := range a.to("runs", c) {
			out = append(out, a.to("of the function", p)...)
		}
		return out
	}
	given := map[string][]string{} // by modifier, the bodies handed to it
	for c := range a.out["given the body"] {
		for _, m := range runs(c) {
			for _, v := range a.to("given the body", c) {
				given[m] = append(given[m], a.to("the body", v)...)
			}
		}
	}
	for grown := true; grown; {
		grown = false
		for fn, es := range a.out["calls at"] {
			for _, e := range es {
				if !whole[fn] && !past(e.To) {
					continue
				}
				next := runs(e.To)
				if a.attr(e.To, "dispatch") == "function_value" {
					next = append(next, given[fn]...)
				}
				for _, v := range a.to("given the body", e.To) {
					next = append(next, a.to("the body", v)...)
				}
				for _, f := range next {
					if !whole[f] {
						whole[f], grown = true, true
					}
				}
			}
		}
	}
	return func(fn, x string) bool { return whole[fn] || past(x) }
}

// keyHoldsCaller reports whether the caller has a part in the key of an entry on the way to what x writes.
func (a *answer) keyHoldsCaller(x string) bool {
	for seen := map[string]bool{}; x != "" && !seen[x]; {
		seen[x] = true
		of := a.operands("operand", x)
		switch a.attr(x, "op") {
		case "ElemRead", "ElemWrite":
			if a.holdsCaller(of[1]) {
				return true
			}
		case "FieldRead", "FieldWrite":
		default:
			return false
		}
		es := a.endsOf(of[0])
		if len(es) != 1 {
			return slices.ContainsFunc(es, a.keyHoldsCaller)
		}
		x = es[0]
	}
	return false
}

var (
	storesWord = map[string]bool{"yul.sstore": true, "yul.tstore": true}
	readsWord  = map[string]bool{"yul.sload": true, "yul.tload": true}
)

// before reports whether read r stands in w's function where w comes only after it, each time the function runs.
func (a *answer) before(r, w string) bool {
	at := func(x string) (string, uint32) {
		for _, via := range []string{"stands in", "chosen in"} {
			if es := a.out[via][x]; len(es) == 1 {
				return es[0].To, es[0].Slot
			}
		}
		return "", 0
	}
	rb, rs := at(r)
	wb, ws := at(w)
	if rb == "" || wb == "" || a.looped(wb) {
		return false
	}
	_, above := a.above(wb)[rb]
	return above && (rb != wb || rs < ws)
}

// mayRead reports whether operation at, which reads place ("" for none), may read what one of the call's writes left there. valueOnly
// asks for the writes the caller is the value of.
func (a *answer) mayRead(at, place string, valueOnly bool) bool {
	return place != "" && slices.ContainsFunc(a.stored(), func(w callerWrite) bool {
		return (w.value || !valueOnly) && (place == anyPlace || w.place == anyPlace || w.place == place) && !a.before(at, w.at)
	})
}

// libraryReads reports whether what library call x returns may be read from what a library's function wrote.
func (a *answer) libraryReads(x string) bool {
	return len(a.library[x]) > 0 && slices.ContainsFunc(a.library[x], func(s *query.CallSummary) bool {
		l := &libraryCall{answer: a, at: x, x: a.operands("operand", x)}
		for _, v := range s.Results {
			if l.readsStored(v) {
				return true
			}
		}
		return false
	})
}

// place is the variable that read or write x lies in: the contract's, or, below a pointer that is not followed to one, the member named
// last. "" for an object made in the call.
func (a *answer) place(x string) string {
	name := ""
	for seen := map[string]bool{}; !seen[x]; {
		seen[x] = true
		switch a.attr(x, "op") {
		case "FieldRead", "FieldWrite":
			name = a.attr(x, "field")
		case "ElemRead", "ElemWrite":
		case "ConstructObject", "ConstructCollection", "Zero":
			return ""
		case "Param":
			if a.attr(x, "local") == "this" && name == "" {
				return anyPlace // a slot
			}
			return orAny(name)
		default:
			return orAny(name)
		}
		base := a.operands("operand", x)[0]
		if base == "" {
			return orAny(name)
		}
		es := a.endsOf(base)
		if len(es) != 1 {
			return orAny(name)
		}
		if a.attr(es[0], "op") == "Param" && a.attr(es[0], "local") != "this" && a.attr(x, "op") != "FieldRead" && name == "" {
			return "" // an element of a list the call is given
		}
		x = es[0]
	}
	return orAny(name)
}

func orAny(name string) string {
	if name == "" {
		return anyPlace
	}
	return name
}

// readsPlace is the place value x reads, itself; "" where it reads none.
func (a *answer) readsPlace(x string) string {
	switch a.attr(x, "op") {
	case "FieldRead", "ElemRead":
		return a.place(x)
	case "Call":
		if readsWord[builtin(a.attr(x, "callee"))] {
			return anyPlace
		}
	}
	return ""
}

// readsStored reports whether one of the values xs may read what the call wrote of the caller.
func (a *answer) readsStored(xs []string) bool {
	return len(a.stored()) > 0 && slices.ContainsFunc(xs, func(x string) bool { return a.mayRead(x, a.readsPlace(x), false) || a.libraryReads(x) })
}

// holdsCaller reports whether value v is the caller, or made of it. What is found under the caller's key, and what another contract
// answers, is not.
func (a *answer) holdsCaller(v string) bool {
	seen := map[string]bool{v: true}
	for todo := []string{v}; len(todo) > 0; todo = todo[1:] {
		x := todo[0]
		if a.isPrincipal(x) || a.mayRead(x, a.readsPlace(x), true) {
			return true
		}
		next := a.deciders(x)
		for _, via := range append([]string{"joins", "compares", "chosen by"}, through...) {
			next = append(next, a.to(via, x)...)
		}
		op := a.attr(x, "op")
		if op == "ConstructObject" || op == "ConstructCollection" {
			for _, w := range a.writes(part{at: x}) {
				if w == unseenWrite {
					return true
				}
				next = append(next, a.operands("operand", w)[2])
			}
		}
		if op != "OpaqueCall" && (op != "Call" || a.attr(x, "internalCall") != "no") {
			for slot, o := range a.operands("operand", x) {
				if op != "ElemRead" || slot == 0 {
					next = append(next, o)
				}
			}
		}
		if readsMemory[builtin(a.attr(x, "callee"))] {
			for _, w := range a.storesBeside(x) {
				next = append(next, a.to("operand", w)...)
			}
		}
		for _, n := range next {
			if n != "" && !seen[n] {
				seen[n] = true
				todo = append(todo, n)
			}
		}
	}
	return false
}

// holdsCaller is answer.holdsCaller of a value of the summary.
func (l *libraryCall) holdsCaller(v *query.LibraryValue) bool {
	if v == nil {
		return false
	}
	if l.identity(v) != "" {
		return true
	}
	if v.Kind == query.LibraryInput {
		x := l.operand(v.Input)
		return x != "" && l.answer.holdsCaller(x)
	}
	of := v.Of
	if v.Kind == query.LibraryElement {
		of = of[:1]
	}
	return slices.ContainsFunc(of, l.holdsCaller)
}

// place is answer.place of a place the summary names; nil is one it does not.
func (l *libraryCall) place(v *query.LibraryValue) string {
	name := ""
	for v != nil {
		switch {
		case v.Kind == query.LibraryField:
			name = v.Name
		case v.Kind == query.LibraryElement:
		case v.Kind == query.LibraryInput && v.Input != query.InputReceiver && l.operand(v.Input) != "":
			for _, e := range l.endsOf(l.operand(v.Input)) {
				if at := l.readsPlace(e); at != "" {
					return at
				}
			}
			return orAny(name)
		default:
			return orAny(name)
		}
		if len(v.Of) == 0 {
			break
		}
		v = v.Of[0]
	}
	return orAny(name)
}

// readsStored is answer.readsStored of a value of the summary.
func (l *libraryCall) readsStored(v *query.LibraryValue) bool {
	if v == nil {
		return false
	}
	switch {
	case v.Kind == query.LibraryInput && l.operand(v.Input) != "":
		if l.answer.readsStored(l.parts(l.operand(v.Input), true)) {
			return true
		}
	case (v.Kind == query.LibraryField || v.Kind == query.LibraryElement) && len(v.Of) > 0 && l.reads(l.place(v)):
		return true
	case v.Kind == query.LibraryResult && strings.HasSuffix(v.Pkg, ":builtin") && readsWord[v.Recv+"."+v.Name] && l.reads(anyPlace):
		return true
	}
	return slices.ContainsFunc(v.Of, l.readsStored)
}

// reads reports whether the callee, reading place, may read what the call wrote of the caller. What it writes itself under the caller's
// key, or under a test of the caller, is not among it.
func (l *libraryCall) reads(place string) bool {
	if l.entry {
		return slices.ContainsFunc(l.own, func(at string) bool { return at == anyPlace || place == anyPlace || at == place })
	}
	return slices.ContainsFunc(l.stored(), func(w callerWrite) bool {
		return (w.at != l.at || w.value) && (place == anyPlace || w.place == anyPlace || w.place == place) && !l.before(l.at, w.at)
	})
}
