// Package ported is the part of the catalogue that came from the old index's Go library tables (the recorded
// library summaries, the structural call roles, the nil-return, lock and resource contracts),
// now maintained here: data keyed by exact callee identity in ported.json.gz (one JSON record per line), and the
// repairs in corrections*.go for what the record format cannot state.
// A hand-written rule of another package overrides a ported fact of the same kind, and the catalogue reports it.
package ported

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/record"
	"github.com/corbulo-ai/scrinia/internal/model"
)

//go:embed ported.json.gz
var data []byte

// Load decodes the vocabulary into a catalogue package; a value it does not know fails loudly. Each record is
// converted as it states (catalog/record), then repaired where the old tables were wrong (repair) — a record read
// again from the library source only where its format cannot state the repair (reread).
func Load() (*c.Package, error) {
	recs, err := Records()
	if err != nil {
		return nil, err
	}
	p := &c.Package{ID: 100, Name: "ported", Kind: c.PackagePorted}
	for _, e := range recs {
		out, err := record.Convert(e)
		if err != nil {
			return nil, fmt.Errorf("ported %s.%s#%s: %w", e.Pkg, e.Recv, e.Name, err)
		}
		repair(&out, reread(e))
		p.Entries = append(p.Entries, out)
	}
	return p, nil
}

// NeverNil is p, the package Load gives, with the facts the result contracts state (catalog.NeverNil) of the records
// read again from the library source: a contract of the old tables cites no line a guarantee could rest on.
func NeverNil(p *c.Package) (*c.Package, error) {
	recs, err := Records()
	if err != nil {
		return nil, err
	}
	out := *p
	out.Entries = append([]c.Entry(nil), p.Entries...)
	for i, r := range recs { // Load makes one entry per record, in their order
		if reread(r) {
			out.Entries[i] = out.Entries[i].WithNeverNil()
		}
	}
	return &out, nil
}

// citation is a source in the hunters' card form (`<module or package>@<version> <file>:<line>[-<line>]: <claim>`).
// The old tables' records cite their provenance instead ("libsummary/go_std.json: …", "call-role catalogue …",
// "engines …", "nil-return contracts …", "lock row …", "resource protocol …").
var citation = regexp.MustCompile(`^[^\s@]+@\S+ \S+:\d+(-\d+)?: \S`)

// reread says a record was read again from the library source: every source it names is a citation.
func reread(r record.Record) bool {
	for _, s := range r.Sources {
		if !citation.MatchString(s) {
			return false
		}
	}
	return len(r.Sources) > 0
}

// repair applies the ported repairs: on every record, what the record format cannot state — when each callback runs
// (and the exit kind of a never-returning callee whose record states none), a method the library calls on an operand and a result that may
// be nil (formCorrections), and that the callee stops the panics of the methods it calls (catchCorrections); on a record of the old tables only (not reread), the result and rule corrections read
// again from the library source and the sources of sourceless writes. A record read again states those itself.
// formCorrections also complete five re-read records whose only unstated behaviour is calling methods of an
// any-typed operand (the validator refuses `invokes` of one): encoding/json.Unmarshal and Decoder.Decode
// (UnmarshalJSON/UnmarshalText of v and values below it), fmt.Errorf, Sprint and Sprintf (Format, Error, String,
// GoString of the operands). Those completions are this code's, not validator-checked records.
func repair(out *c.Entry, reread bool) {
	sum := out.Summary
	if sum == nil {
		return
	}
	if sum.NoReturn && out.Exit == model.LeaveInvalid { // a record's own exit is kept
		out.Exit = exitKind(out.Callee.Pkg, out.Callee.Name)
	}
	if w, ok := callbackWhen[out.Callee]; ok {
		for i := range sum.Callbacks {
			sum.Callbacks[i].When = w
		}
	}
	corrections := []map[c.Callee]resultCorrection{formCorrections, readToEnd}
	if !reread {
		corrections = append(corrections, resultCorrections, ruleCorrections)
	}
	for _, fixes := range corrections {
		if fix, ok := fixes[out.Callee]; ok {
			fix.apply(sum)
			out.Source += "; " + fix.source
		}
	}
	if source, ok := catchCorrections[out.Callee]; ok {
		out.Catches = true
		out.Source += "; " + source
	}
	if !reread {
		sourceWrites(sum, out.Callee.Recv != "")
	}
	markDeterministic(out)
}

// sourceWrites gives every write of a complete summary that names no source the callee's inputs as its sources
// The old tables recorded where a callee writes, not from what, so a complete summary with
// a sourceless write stated, exactly, that no input reaches the memory written — wrong for a store (sync.Map.Store,
// atomic Store, errors.As's target, slices.Insert, Template.Parse) and harmless for a state change (Lock, Close),
// which has no input to name. Each input reaches each such write Derived: an over-approximation, never a miss.
func sourceWrites(s *c.Summary, method bool) {
	if !s.Complete {
		return
	}
	writes := append([]c.Endpoint(nil), s.Writes...)
	for _, k := range s.Conditional {
		if k.Write != nil {
			writes = append(writes, *k.Write)
		}
	}
	var ins []c.Endpoint
	for i := uint8(0); i < s.Params; i++ {
		ins = append(ins, c.Arg(i))
	}
	if method {
		ins = append(ins, c.Recv())
	}
	for _, w := range writes {
		sourced := false
		for _, f := range s.Flows {
			sourced = sourced || f.To.Kind == w.Kind && f.To.Index == w.Index // a flow into the endpoint, any field
		}
		if sourced {
			continue
		}
		for _, in := range ins {
			s.Flows = append(s.Flows, c.Flow{From: in, To: w, How: c.HowDerived})
		}
	}
}

// exitKind is how a ported never-returning callee whose record states no exit (the old tables' records; a re-read
// record states it) leaves, from its library's documented behaviour (PRIOR-ART §7 row 2): Panic* functions panic; runtime.Goexit and the testing failure and skip methods end the goroutine; the
// logrus and zap Fatal functions exit through a replaceable hook (logrus Logger.ExitFunc, zap WithFatalHook) so they
// may return; every other one (os.Exit, syscall.Exit, log.Fatal*, klog Exit*/Fatal*) ends the process.
func exitKind(pkg, name string) model.NoReturnKind {
	switch {
	case strings.HasPrefix(name, "Panic"):
		return model.LeavePanic
	case pkg == "runtime" || pkg == "testing":
		return model.LeaveGoroutineExit
	case pkg == "github.com/sirupsen/logrus" || pkg == "go.uber.org/zap":
		return model.LeaveHook
	}
	return model.LeaveProcessExit
}

// callbackWhen is when each ported callback runs, decided per rule from the library source at go1.25.7: a record says only whether a callback runs after the call returns (none of these does), which converts to
// Each. Every callee of a ported record with a callback is here (TestCallbackWhen_decidedPerRule).
var callbackWhen = map[c.Callee]c.When{
	// src/path/filepath/path.go:343-380, 422-433: walkFn is called for root and for each file and directory below it.
	c.Fn("path/filepath", "Walk"): c.WhenEach,
	// src/slices/slices.go:37-48: eq is called for each pair of elements until one differs.
	c.Fn("slices", "EqualFunc"): c.WhenEach,
	// src/sort/search.go:99-117: cmp is called at each probe of the binary search.
	c.Fn("sort", "Find"): c.WhenEach,
	// src/sort/search.go:58-73: f is called at each probe of the binary search.
	c.Fn("sort", "Search"): c.WhenEach,
	// src/sort/slice.go:24-30, 41-45: less is called for each comparison of the sort.
	c.Fn("sort", "Slice"):       c.WhenEach,
	c.Fn("sort", "SliceStable"): c.WhenEach,
	// src/sort/slice.go:52-61: less is called for each adjacent pair until one is out of order.
	c.Fn("sort", "SliceIsSorted"): c.WhenEach,
	// src/sync/once.go:52-80: f runs before Do returns, and only when no call of Do on o has run it: at most once.
	c.M("sync", "Once", "Do"): c.WhenMaybe,
}
