package main

import (
	"fmt"
	"strconv"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// finding is one thing wrong with one rule.
type finding struct{ rule, check, what string }

func (f finding) String() string { return f.rule + ": " + f.check + ": " + f.what }

// use is what a rule says happens at an endpoint, which decides what the endpoint may be.
type use uint8

const (
	useRead   use = iota // a value read: any position
	useWrite             // memory written below an argument or the receiver (a result endpoint is a value reached)
	useInput             // an input of the call: an argument or the receiver, never a result
	useInvoke            // an input the callee invokes
)

// located is an endpoint with where the rule states it and what the rule says happens there.
type located struct {
	where string
	ep    record.Endpoint
	use   use
}

// endpoints lists every endpoint a record states, in a fixed order. A conditional's subject is listed only when its
// condition is over an input rather than the panic way out.
func endpoints(r record.Record) []located {
	var out []located
	add := func(where string, e record.Endpoint, u use) { out = append(out, located{where, e, u}) }
	for _, ev := range r.Events {
		add("event "+ev.Kind, ev.Object, useRead)
	}
	for i, x := range r.Roles {
		add(fmt.Sprintf("role %d at", i), x.At, useInput)
	}
	for i, w := range r.Config {
		if w.Path != nil {
			add(fmt.Sprintf("config %d path", i), *w.Path, useInput)
		}
		if w.Handler != nil {
			add(fmt.Sprintf("config %d handler", i), *w.Handler, useInput)
		}
	}
	s := r.Summary
	if s == nil {
		return out
	}
	for i, x := range s.Result {
		if x.Alias != nil {
			add(fmt.Sprintf("result row %d alias", i), *x.Alias, useInput)
		}
		if x.Points != nil {
			add(fmt.Sprintf("result row %d points", i), *x.Points, useInput)
		}
	}
	for i, f := range s.Flows {
		add(fmt.Sprintf("flow %d from", i), f.From, useRead)
		add(fmt.Sprintf("flow %d to", i), f.To, useWrite)
	}
	for i, w := range s.Writes {
		add(fmt.Sprintf("write %d", i), w, useWrite)
	}
	for i, w := range s.Invokes {
		add(fmt.Sprintf("invokes %d", i), w, useInvoke)
	}
	for i, x := range s.Result {
		for j, y := range x.Yields {
			if y.From != nil {
				add(fmt.Sprintf("result row %d yields %d from", i, j), *y.From, useInput)
			}
		}
	}
	for i, cb := range s.Callbacks {
		add(fmt.Sprintf("callback %d function", i), cb.Function, useInvoke)
		for j, p := range cb.Params {
			if p.From != nil {
				add(fmt.Sprintf("callback %d parameter %d from", i, j), *p.From, useInput)
			}
		}
		for j, x := range cb.Results {
			if x.To != nil {
				add(fmt.Sprintf("callback %d result %d to", i, j), *x.To, useWrite)
			}
		}
	}
	for i, f := range s.Facts {
		if f.Of != nil { // a fact of a passed value names no position; one naming both is refused by the catalogue
			add(fmt.Sprintf("fact %d of", i), *f.Of, useRead)
		}
		if f.Term != nil {
			add(fmt.Sprintf("fact %d term", i), f.Term.Of, useRead)
		}
		for j, w := range f.When {
			add(fmt.Sprintf("fact %d condition %d", i, j), w.Of, useRead)
		}
	}
	for i, x := range s.Externals {
		add(fmt.Sprintf("external %d", i), x.To, useWrite)
	}
	for i, k := range s.Conditional {
		if k.Write != nil {
			add(fmt.Sprintf("conditional %d write", i), *k.Write, useWrite)
		}
		if k.Cond.Path == "" {
			add(fmt.Sprintf("conditional %d subject", i), k.Cond.Subject, useInput)
		}
	}
	return out
}

// checkFormat reports an enum value the catalogue does not know, an empty source list, and anything else the
// catalogue's own conversion rejects.
func checkFormat(r record.Record) []string {
	var bad []string
	if r.Pkg == "" || r.Name == "" {
		bad = append(bad, "a rule names its package and function")
	}
	if len(r.Sources) == 0 {
		bad = append(bad, "sources is empty")
	}
	for _, l := range r.Labels {
		if !record.Known("label", l) {
			bad = append(bad, fmt.Sprintf("label %q is not a known label", l))
		}
	}
	for _, ev := range r.Events {
		if !record.Known("event", ev.Kind) {
			bad = append(bad, fmt.Sprintf("event %q is not a known event", ev.Kind))
		}
	}
	if r.Exit != "" && !record.Known("exit", r.Exit) {
		bad = append(bad, fmt.Sprintf("exit %q is not process, goroutine, panic or hook", r.Exit))
	}
	for i, x := range r.Roles {
		if !record.Known("role", x.Role) {
			bad = append(bad, fmt.Sprintf("role %d: %q is not a known operand role", i, x.Role))
		}
	}
	for i, w := range r.Config {
		if !record.Known("config", w.Kind) {
			bad = append(bad, fmt.Sprintf("config %d: kind %q is not env, struct, file, flag or request_param (routing and registration are never hunted)", i, w.Kind))
		}
		if w.Source != "" && !record.Known("source", w.Source) {
			bad = append(bad, fmt.Sprintf("config %d: source %q is not a known input source", i, w.Source))
		}
	}
	for _, e := range endpoints(r) {
		if !record.Known("kind", e.ep.Kind) {
			bad = append(bad, fmt.Sprintf("%s: endpoint kind %q is not arg, recv or res", e.where, e.ep.Kind))
		}
	}
	if s := r.Summary; s != nil {
		for i, x := range s.Result {
			if !record.Known("nil", x.Nil) {
				bad = append(bad, fmt.Sprintf("result row %d: nil contract %q is not known", i, x.Nil))
			}
		}
		for i, k := range s.Conditional {
			if k.Result != nil && !record.Known("nil", k.Result.Nil) {
				bad = append(bad, fmt.Sprintf("conditional %d: nil contract %q is not known", i, k.Result.Nil))
			}
		}
		for i, f := range s.Flows {
			if !record.Known("how", f.How) {
				bad = append(bad, fmt.Sprintf("flow %d: how %q is not copy, derived or transformed", i, f.How))
			}
		}
	}
	if len(bad) == 0 {
		if _, err := record.Convert(r); err != nil {
			bad = append(bad, err.Error())
		}
	}
	return bad
}

// checkVersion checks the rule names the module whose source is checked and a version range, well formed, that holds
// the version of that source. A rule with no range is refused: it would hold for every version of the
// library, while it was read at one.
func checkVersion(r record.Record, module, version string) []string {
	var bad []string
	switch r.Module {
	case "":
		bad = append(bad, "no module: a rule names the module it was read from")
	case module:
	default:
		bad = append(bad, fmt.Sprintf("module %s, but the source checked is of module %s", r.Module, module))
	}
	v := r.Versions
	if v == nil {
		return append(bad, "no version range: a rule states the versions it was read from")
	}
	form := len(bad)
	for _, s := range []string{v.Min, v.Max} {
		if !c.ValidVersion(s) {
			bad = append(bad, fmt.Sprintf("%q is not a version (letters, dotted numbers, an optional pre-release)", s))
		}
	}
	if len(bad) > form {
		return bad
	}
	rng := c.Versions{Min: v.Min, Max: v.Max}
	switch order, ok := c.CompareVersions(v.Min, v.Max); {
	case !ok:
		return append(bad, fmt.Sprintf("versions %s: the two ends are spelled with different prefixes", rng))
	case order > 0:
		return append(bad, fmt.Sprintf("versions %s: the first is above the last", rng))
	}
	if !rng.Holds(version) {
		bad = append(bad, fmt.Sprintf("versions %s do not hold %s, the version of the source checked", rng, version))
	}
	return bad
}

// checkDuplicates reports a callee stated twice for a common version: in one file, or in two files whose ranges
// share a version (a rule stating no range holds for every version). It returns the lines that repeat an earlier one.
func checkDuplicates(lines []line, rep *report) map[int]bool {
	repeats := map[int]bool{}
	seen := map[string][]line{}
	for k, l := range lines {
		name := ruleName(l.rec)
		for _, prev := range seen[name] {
			if prev.file == l.file || shareVersion(prev.rec, l.rec) {
				rep.add(name, "duplicates", fmt.Sprintf("%s repeats the rule of %s", l.at(), prev.at()))
				repeats[k] = true
				break
			}
		}
		seen[name] = append(seen[name], l)
	}
	return repeats
}

// shareVersion reports whether two records' ranges share a version; a record with no range shares every one.
func shareVersion(a, b record.Record) bool {
	if a.Versions == nil || b.Versions == nil {
		return true
	}
	lo, ok1 := c.CompareVersions(a.Versions.Min, b.Versions.Max)
	hi, ok2 := c.CompareVersions(b.Versions.Min, a.Versions.Max)
	return ok1 && ok2 && lo <= 0 && hi <= 0
}

// checkSignature compares the summary's counts with the declaration.
func checkSignature(r record.Record, d decl) []string {
	s := r.Summary
	if s == nil {
		return nil
	}
	var bad []string
	if n := d.paramCount(); s.Params != n {
		bad = append(bad, fmt.Sprintf("params is %d, the declaration has %d", s.Params, n))
	}
	if v := d.isVariadic(); s.Variadic != v {
		bad = append(bad, fmt.Sprintf("variadic is %t, the declaration says %t", s.Variadic, v))
	}
	if n := d.resultCount(); s.Results != n {
		bad = append(bad, fmt.Sprintf("results is %d, the declaration has %d", s.Results, n))
	}
	if r.Recv != "" && !d.hasReceiver() { // an associated function, a library's function: called with no receiver
		for _, e := range endpoints(r) {
			if e.ep.Kind == "recv" {
				bad = append(bad, fmt.Sprintf("%s: the receiver, and the declaration takes none", e.where))
			}
		}
	}
	return bad
}

// checkEndpoints reports an endpoint out of range of the rule's own counts (on the record's integers: the
// catalogue's conversion narrows an index to a byte, so 256 would read as 0), or of a kind its use forbids, and a
// result row whose slot is out of range.
func checkEndpoints(r record.Record) []string {
	s := r.Summary
	if s == nil {
		return nil
	}
	var bad []string
	for _, e := range endpoints(r) {
		switch {
		case e.ep.Index < 0:
			bad = append(bad, fmt.Sprintf("%s: negative index %d", e.where, e.ep.Index))
		case e.ep.Kind == "arg" && e.ep.Index >= s.Params:
			bad = append(bad, fmt.Sprintf("%s: argument %d outside %d parameters", e.where, e.ep.Index, s.Params))
		case e.ep.Kind == "res" && e.ep.Index >= s.Results:
			bad = append(bad, fmt.Sprintf("%s: result %d outside %d results", e.where, e.ep.Index, s.Results))
		case e.ep.Kind == "recv" && r.Recv == "":
			bad = append(bad, fmt.Sprintf("%s: receiver of a function that has none", e.where))
		case e.ep.Kind == "recv" && e.ep.Index != 0:
			bad = append(bad, fmt.Sprintf("%s: the receiver has no index (%d)", e.where, e.ep.Index))
		case e.ep.Kind == "res" && (e.use == useInput || e.use == useInvoke):
			bad = append(bad, fmt.Sprintf("%s: a result, not a parameter or the receiver", e.where))
		}
	}
	slot := func(where string, k int) {
		if k < 0 || k >= s.Results {
			bad = append(bad, fmt.Sprintf("%s: slot %d outside %d results", where, k, s.Results))
		}
	}
	for i, x := range s.Result {
		slot(fmt.Sprintf("result row %d", i), x.Slot)
	}
	for i, k := range s.Conditional {
		if k.Result != nil {
			slot(fmt.Sprintf("conditional %d result", i), k.Result.Slot)
		}
	}
	return bad
}

// The condition vocabulary is the catalogue's fact vocabulary (catalog/fact.go); an empty measure is the value.
var (
	measures  = map[string]bool{"": true, "value": true, "len": true, "cap": true}
	operators = map[string]bool{"==": true, "!=": true, "<": true, "<=": true, ">": true, ">=": true}
)

// checkConditions reports a conditional row without exactly one of write and result, or with a malformed condition:
// an unknown measure, operator or literal kind, or a literal its kind does not allow (nil has no text and is compared
// with a value by == or !=; a bool is true or false, compared the same way; a number is an integer; a string is
// compared with a value).
func checkConditions(r record.Record) []string {
	if r.Summary == nil {
		return nil
	}
	var bad []string
	for i, k := range r.Summary.Conditional {
		at := fmt.Sprintf("conditional %d", i)
		if (k.Write == nil) == (k.Result == nil) {
			bad = append(bad, at+": must have exactly one of write and result")
		}
		cd := k.Cond
		if cd.Path != "" {
			if cd.Path != "panic" {
				bad = append(bad, fmt.Sprintf("%s: condition path %q is not panic", at, cd.Path))
			}
			continue
		}
		if cd.Subject.Kind != "arg" && cd.Subject.Kind != "recv" {
			bad = append(bad, fmt.Sprintf("%s: condition subject must be an argument or the receiver", at))
		}
		if !measures[cd.Measure] {
			bad = append(bad, fmt.Sprintf("%s: unknown measure %q", at, cd.Measure))
		}
		if !operators[cd.Operator] {
			bad = append(bad, fmt.Sprintf("%s: unknown operator %q", at, cd.Operator))
		}
		value := cd.Measure == "" || cd.Measure == "value"
		equality := cd.Operator == "==" || cd.Operator == "!="
		switch cd.LiteralKind {
		case "number":
			if _, err := strconv.ParseInt(cd.Literal, 10, 64); err != nil {
				bad = append(bad, fmt.Sprintf("%s: literal %q is not a number", at, cd.Literal))
			}
		case "nil":
			if cd.Literal != "" || !value || !equality {
				bad = append(bad, at+": nil is compared with a value, by == or !=, and has no text")
			}
		case "bool":
			if cd.Literal != "true" && cd.Literal != "false" || !value || !equality {
				bad = append(bad, at+": a boolean is true or false, compared with a value by == or !=")
			}
		case "string":
			if !value {
				bad = append(bad, at+": a string is compared with a value")
			}
		default:
			bad = append(bad, fmt.Sprintf("%s: unknown literal kind %q", at, cd.LiteralKind))
		}
	}
	return bad
}
