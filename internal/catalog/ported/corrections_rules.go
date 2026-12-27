package ported

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// without removes the writes of endpoint e, and the writes of it the summary states under a condition.
func without(e c.Endpoint) func(*c.Summary) {
	return func(s *c.Summary) {
		kept := s.Writes[:0]
		for _, w := range s.Writes {
			if w != e {
				kept = append(kept, w)
			}
		}
		s.Writes = kept
		conds := s.Conditional[:0]
		for _, k := range s.Conditional {
			if k.Write == nil || *k.Write != e {
				conds = append(conds, k)
			}
		}
		s.Conditional = conds
	}
}

// writes adds a write of endpoint e.
func writes(e c.Endpoint) func(*c.Summary) {
	return func(s *c.Summary) { s.Writes = append(s.Writes, e) }
}

// method says the library calls method m of the value at function, where its type has it, passing params and
// taking its results to returns.
func method(function c.Endpoint, m c.Callee, params []c.Passed, returns ...c.Returned) func(*c.Summary) {
	return func(s *c.Summary) {
		s.Callbacks = append(s.Callbacks, c.Callback{Function: function, Method: &m, Optional: true, When: c.WhenMaybe, Params: params, Results: returns})
	}
}

// nilMaybe says result slot may be nil (the rule said never).
func nilMaybe(slot uint8) func(*c.Summary) {
	return func(s *c.Summary) {
		for i := range s.Results {
			if s.Results[i].Slot == slot {
				s.Results[i].Nil = c.NilMaybe
			}
		}
	}
}

// fresh says the call makes the first result, which is never nil.
func fresh(s *c.Summary) { s.Results = append(s.Results, c.Result{Fresh: true, Nil: c.NilNever}) }

func to(e c.Endpoint, how c.How) c.Returned { return c.Returned{To: &e, How: how} }

func from(e c.Endpoint, derived bool) c.Passed {
	if derived {
		return c.PassDerived(e)
	}
	return c.Pass(e)
}

// ruleCorrections are rules of the old tables that state something the library source does not do (testdata/
// rule_oracles.txt has each one's line). A record read again states its writes itself: these apply to old records only.
var ruleCorrections = map[c.Callee]resultCorrection{
	// Unmarshal reads data and writes what v points at; it does not write data.
	c.Fn("encoding/json", "Unmarshal"): {all(without(c.Arg(0)), writes(c.Arg(1))),
		std + "src/encoding/json/decode.go:102-114 (checkValid reads data; d.unmarshal(v) fills v)"},
}

// operandMethods says the library calls methods of operand's dynamic value (and of values below it) that no record
// can name — the validator refuses invokes of an any-typed input — and that this is all the rule left unstated: the
// operand is invoked and the rule is the whole boundary.
func operandMethods(operand c.Endpoint) func(*c.Summary) {
	below := operand
	below.Below = true // the values below it: no rule names their methods, so a call stays a gap where they may have some
	return func(s *c.Summary) {
		s.Invokes = append(s.Invokes, operand, below)
		s.Complete = true
	}
}

// fmtMethods says fmt formats the value at operand by its Format, Error, String or GoString method, whichever its
// type has (src/fmt/print.go handleMethods): four optional callbacks of the one input. Format is passed the printer
// fmt makes and the verb (verb); the text the other three return is part of result 0.
func fmtMethods(operand c.Endpoint, verb c.Passed) func(*c.Summary) {
	text := to(c.Res(0), c.HowDerived)
	return all(
		method(operand, c.M("fmt", "Formatter", "Format"), []c.Passed{c.Made(), verb}),
		method(operand, c.M("", "error", "Error"), nil, text),
		method(operand, c.M("fmt", "Stringer", "String"), nil, text),
		method(operand, c.M("fmt", "GoStringer", "GoString"), nil, text),
	)
}

// catchCorrections are the callees that stop every panic a method they invoke raises and return (catalog's
// Entry.Catches), which the record format cannot state, each with the library lines that say so. Every callee
// fmtMethods names runs those methods through handleMethods only, under a deferred catchPanic that recovers and
// prints the value into the text ("%!v(PANIC=String method: …)", or "<nil>" for a nil pointer receiver): the panic
// never leaves the call. catchPanic panics again only while printing a recovered value (p.panicking), with what a
// method of that value raises, which no rule names. The other standard callees whose rules state an operand's methods
// re-raise them: encoding/json's Marshal recovers only its own jsonError and panics again with anything else
// (encode.go:333-345), Unmarshal and Decoder.Decode defer no recover, nor does sort.
var catchCorrections = map[c.Callee]string{
	c.Fn("fmt", "Sprint"):  std + "src/fmt/print.go:277-283 (Sprint: doPrint), 621-679 (handleMethods defers p.catchPanic before calling Format, GoString, Error or String), 587-619 (catchPanic recovers into the buffer)",
	c.Fn("fmt", "Sprintf"): std + "src/fmt/print.go:237-243 (Sprintf: doPrintf), 621-679 (handleMethods defers p.catchPanic before calling Format, GoString, Error or String), 587-619 (catchPanic recovers into the buffer)",
	c.Fn("fmt", "Errorf"):  std + "src/fmt/errors.go:22-52 (Errorf: doPrintf, then wraps the operands %w names), print.go:621-679 (handleMethods defers p.catchPanic before calling Format, GoString, Error or String), 587-619 (catchPanic recovers into the buffer)",
}

// sortMethods says sort calls the Len, Less and Swap methods of its sort.Interface operand: Len once, its result
// deciding the indexes; Less and Swap per pair of indexes the sort computes, Less's result consumed.
func sortMethods(operand c.Endpoint) func(*c.Summary) {
	ifc := func(name string) *c.Callee { m := c.M("sort", "Interface", name); return &m }
	idx := []c.Passed{c.Made(), c.Made()}
	consumed := []c.Returned{{How: c.HowDerived}}
	return func(s *c.Summary) {
		s.Callbacks = append(s.Callbacks,
			c.Callback{Function: operand, Method: ifc("Len"), When: c.WhenNow, Results: consumed},
			c.Callback{Function: operand, Method: ifc("Less"), When: c.WhenEach, Params: idx, Results: consumed},
			c.Callback{Function: operand, Method: ifc("Swap"), When: c.WhenEach, Params: idx})
	}
}

// formCorrections are what the records do not state: a result that may be nil (a record has no "nil: maybe") and a method the library calls on an operand (the re-read records leave it out and are incomplete only for it). A record
// read again that is silent on them does not refute them, so they apply to every record (testdata/rule_oracles.txt
// and callback_oracles.txt have each one's line).
var formCorrections = map[c.Callee]resultCorrection{
	// The record cites that the result is never nil, and states no result contract.
	c.Fn("bytes", "NewBufferString"): {fresh, std + "src/bytes/buffer.go:486-488 (it returns the address of a new Buffer)"},
	// A value that implements Unmarshaler is handed the bytes of its own JSON value, and its error is Unmarshal's.
	// The decoder also calls UnmarshalJSON or UnmarshalText of values below v; the rest of the body is the record's.
	c.Fn("encoding/json", "Unmarshal"): {all(method(c.Arg(1), c.M("encoding/json", "Unmarshaler", "UnmarshalJSON"), []c.Passed{from(c.Arg(0), true)}, to(c.Res(0), c.HowCopy)),
		operandMethods(c.Arg(1))),
		std + "src/encoding/json/decode.go:432-513 (indirect finds an Unmarshaler or TextUnmarshaler in v or below it; u.UnmarshalJSON(d.data[start:d.off]))"},
	// Decode calls UnmarshalJSON or UnmarshalText of v or of values below it; the rest of the body is the record's.
	c.M("encoding/json", "Decoder", "Decode"): {operandMethods(c.Arg(0)), std + "src/encoding/json/stream.go:51-81 (dec.d.unmarshal(v)), decode.go:432-513 (indirect finds an Unmarshaler or TextUnmarshaler in v or below it)"},
	// Errorf formats its operands by their Format, Error, String or GoString methods; the rest of the body is the
	// record's.
	c.Fn("fmt", "Errorf"): {all(fmtMethods(c.Arg(1), c.PassDerived(c.Arg(0))), operandMethods(c.Arg(1))), std + "src/fmt/print.go:621-679 (handleMethods calls the operand's Formatter, error, Stringer or GoStringer method)"},
	// Sort calls data's Len, Less and Swap (the record says only that data is invoked); the rest is the record's.
	c.Fn("sort", "Sort"): {sortMethods(c.Arg(0)), std + "src/sort/sort.go:50-57 (n := data.Len(); pdqsort calls data.Less and data.Swap, zsortinterface.go)"},
	// Marshal returns nil bytes with its error.
	c.Fn("encoding/json", "Marshal"): {nilMaybe(0), std + "src/encoding/json/encode.go:205-216 (return nil, err)"},
	// Sprint formats an operand that is a Stringer by its String method; the text is part of the result.
	// It also calls an operand's Format, Error or GoString method (handleMethods); the rest of the body is the
	// record's.
	c.Fn("fmt", "Sprint"): {all(fmtMethods(c.Arg(0), c.Made()), operandMethods(c.Arg(0))),
		std + "src/fmt/print.go:277-283 (Sprint), 621-679 (handleMethods calls the operand's Formatter, error, Stringer or GoStringer method)"},
	// Sprintf formats its operands by their Format, Error, String or GoString methods; the rest is the record's.
	c.Fn("fmt", "Sprintf"): {all(fmtMethods(c.Arg(1), c.PassDerived(c.Arg(0))), operandMethods(c.Arg(1))), std + "src/fmt/print.go:237-243 (Sprintf), 621-679 (handleMethods calls the operand's Formatter, error, Stringer or GoStringer method)"},
}
