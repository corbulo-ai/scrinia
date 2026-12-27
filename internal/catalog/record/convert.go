package record

import (
	"errors"
	"fmt"
	"math"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

var kinds = map[string]model.PositionKind{"arg": model.PositionArg, "recv": model.PositionReceiver, "res": model.PositionResult}

var hows = map[string]c.How{"copy": c.HowCopy, "derived": c.HowDerived, "transformed": c.HowTransformed}

var nils = map[string]c.Nil{"": c.NilUnknown, "never": c.NilNever, "always": c.NilAlways, "maybe": c.NilMaybe}

func labels() map[string]model.LabelKind {
	out := map[string]model.LabelKind{}
	for _, k := range model.LabelKindValues() {
		out[k.String()] = k
	}
	return out
}

func sources() map[string]model.InputSource {
	out := map[string]model.InputSource{}
	for _, k := range model.InputSourceValues() {
		out[k.String()] = k
	}
	return out
}

// Known reports whether v is a value of the named enumeration a record may use: "kind" (an endpoint's), "how",
// "nil", "event", "label", "exit", "role", "config", "tag_role", "tag_format", "tag_config" or "source". An unknown
// enumeration is never known.
func Known(enum, v string) bool {
	var ok bool
	switch enum {
	case "kind":
		_, ok = kinds[v]
	case "how":
		_, ok = hows[v]
	case "nil":
		_, ok = nils[v]
	case "event":
		_, ok = events[v]
	case "label":
		_, ok = labels()[v]
	case "exit":
		_, ok = exits[v]
	case "role":
		_, ok = roles[v]
	case "config":
		_, ok = configKinds[v]
	case "tag_role":
		_, ok = tagRoles[v]
	case "tag_format":
		_, ok = tagFormats[v]
	case "tag_config":
		_, ok = tagConfigs[v]
	case "source":
		_, ok = sources()[v]
	}
	return ok
}

// ep converts an endpoint.
func ep(e Endpoint) (c.Endpoint, error) {
	k, ok := kinds[e.Kind]
	if !ok {
		return c.Endpoint{}, fmt.Errorf("endpoint kind %q", e.Kind)
	}
	if e.Depth < 0 || e.Depth > math.MaxUint8 {
		return c.Endpoint{}, fmt.Errorf("endpoint depth %d", e.Depth)
	}
	return c.Endpoint{Kind: k, Index: uint8(e.Index), Field: e.Field, Below: e.Below, Depth: uint8(e.Depth)}, nil
}

// Convert turns a record into a catalogue entry stating exactly what the record states; a value the catalogue does
// not know is an error. A never-returning summary's exit kind is the record's "exit", unset when it states none. A
// tag line is no callee's rule: ConvertTag converts it.
func Convert(e Record) (c.Entry, error) {
	out := c.Entry{Callee: c.Callee{Pkg: e.Pkg, Recv: e.Recv, Name: e.Name}, ResultTypes: e.ResultTypes, Source: strings.Join(e.Sources, "; "),
		Module: e.Module, Contract: e.Contract, RolesComplete: e.RolesComplete, RolesVariadic: e.RolesVariadic}
	if e.Tag != nil {
		return out, errors.New("a tag line is a tag rule, not a callee's: ConvertTag converts it")
	}
	if e.Cell != nil {
		return out, errors.New("a cell line declares a cell, not a callee's rule: ConvertCell converts it")
	}
	if v := e.Versions; v != nil {
		out.Versions = c.Versions{Min: v.Min, Max: v.Max}
	}
	if e.Exit != "" {
		k, ok := exits[e.Exit]
		if !ok {
			return out, fmt.Errorf("exit %q", e.Exit)
		}
		out.Exit = k
	}
	for _, r := range e.Roles {
		k, ok := roles[r.Role]
		if !ok {
			return out, fmt.Errorf("role %q", r.Role)
		}
		at, err := ep(r.At)
		if err != nil {
			return out, err
		}
		out.Roles = append(out.Roles, c.OperandRole{Role: k, At: at})
	}
	for _, w := range e.Config {
		x, err := convertConfig(w)
		if err != nil {
			return out, err
		}
		out.Wiring = append(out.Wiring, x)
	}
	byName := labels()
	for _, l := range e.Labels {
		k, ok := byName[l]
		if !ok {
			return out, fmt.Errorf("label %q", l)
		}
		out.Labels = append(out.Labels, k)
	}
	for _, ev := range e.Events {
		k, ok := events[ev.Kind]
		if !ok {
			return out, fmt.Errorf("event %q", ev.Kind)
		}
		o, err := ep(ev.Object)
		if err != nil {
			return out, err
		}
		out.Events = append(out.Events, c.Event{Kind: k, Object: o})
	}
	s := e.Summary
	if s == nil {
		return out, nil
	}
	sum := &c.Summary{Params: uint8(s.Params), Variadic: s.Variadic, NResults: uint8(s.Results), Complete: s.Complete, Panics: s.Panics, NoReturn: s.NoReturn}
	for _, f := range s.Flows {
		from, err := ep(f.From)
		if err != nil {
			return out, err
		}
		to, err := ep(f.To)
		if err != nil {
			return out, err
		}
		h, ok := hows[f.How]
		if !ok {
			return out, fmt.Errorf("how %q", f.How)
		}
		sum.Flows = append(sum.Flows, c.Flow{From: from, To: to, How: h})
	}
	for _, w := range s.Writes {
		x, err := ep(w)
		if err != nil {
			return out, err
		}
		sum.Writes = append(sum.Writes, x)
	}
	for _, i := range s.Invokes {
		x, err := ep(i)
		if err != nil {
			return out, err
		}
		sum.Invokes = append(sum.Invokes, x)
	}
	for _, r := range s.Result {
		res, err := result(r)
		if err != nil {
			return out, err
		}
		sum.Results = append(sum.Results, res)
	}
	for _, cb := range s.Callbacks {
		x, err := convertCallback(cb)
		if err != nil {
			return out, err
		}
		sum.Callbacks = append(sum.Callbacks, x)
	}
	for _, f := range s.Facts {
		x, err := convertFact(f)
		if err != nil {
			return out, err
		}
		sum.Facts = append(sum.Facts, x)
	}
	for _, k := range s.Conditional {
		subj, err := ep(k.Cond.Subject)
		if err != nil && k.Cond.Path == "" {
			return out, err
		}
		x := c.Conditional{Cond: c.Condition{Path: k.Cond.Path, Subject: subj, Measure: k.Cond.Measure, Operator: k.Cond.Operator,
			LiteralKind: k.Cond.LiteralKind, Literal: k.Cond.Literal}}
		if k.Write != nil {
			w, err := ep(*k.Write)
			if err != nil {
				return out, err
			}
			x.Write = &w
		}
		if k.Result != nil {
			res, err := result(*k.Result)
			if err != nil {
				return out, err
			}
			x.Result = &res
		}
		sum.Conditional = append(sum.Conditional, x)
	}
	for _, x := range s.Externals {
		to, err := ep(x.To)
		if err != nil {
			return out, err
		}
		src, ok := sources()[x.Source]
		if !ok {
			return out, fmt.Errorf("input source %q", x.Source)
		}
		sum.Externals = append(sum.Externals, c.External{To: to, Source: src})
	}
	out.Summary = sum
	return out, nil
}

// recordWhen is when a recorded callback runs: the record says only whether it runs after the call returns. Until
// a record states it, the value is the one that holds whatever the library does on that side of the
// return: any number of times before (Each), or any number of times after (Repeated) — a reader then never takes an
// invocation as happening once.
func recordWhen(later bool) c.When {
	if later {
		return c.WhenRepeated
	}
	return c.WhenEach
}

// pass converts one passed value.
func pass(p Passed) (c.Passed, error) {
	k, ok := passKinds[p.Kind]
	if !ok {
		return c.Passed{}, fmt.Errorf("pass kind %q", p.Kind)
	}
	out := c.Passed{Kind: k, Derived: p.Derived}
	if p.From != nil {
		from, err := ep(*p.From)
		if err != nil {
			return out, err
		}
		if part, ok := passParts[p.Kind]; ok {
			from = part(from)
		}
		out.From = &from
	} else if _, ok := passParts[p.Kind]; ok {
		return out, fmt.Errorf("pass kind %q names no input", p.Kind)
	}
	if p.Source != "" {
		s, ok := sources()[p.Source]
		if !ok {
			return out, fmt.Errorf("input source %q", p.Source)
		}
		out.Source = s
	}
	return out, nil
}

// convertCallback converts one callback.
func convertCallback(cb Callback) (c.Callback, error) {
	fn, err := ep(cb.Function)
	if err != nil {
		return c.Callback{}, err
	}
	out := c.Callback{Function: fn, Optional: cb.Optional, When: recordWhen(cb.Later)}
	if m := cb.Method; m != nil {
		out.Method = &c.Callee{Pkg: m.Pkg, Recv: m.Recv, Name: m.Name}
	}
	for _, p := range cb.Params {
		x, err := pass(p)
		if err != nil {
			return out, err
		}
		out.Params = append(out.Params, x)
	}
	for _, r := range cb.Results {
		h, ok := hows[r.How]
		if !ok {
			return out, fmt.Errorf("how %q", r.How)
		}
		x := c.Returned{How: h}
		if r.To != nil {
			to, err := ep(*r.To)
			if err != nil {
				return out, err
			}
			x.To = &to
		}
		out.Results = append(out.Results, x)
	}
	return out, nil
}

func lit(l Literal) (c.Literal, error) {
	k, ok := litKinds[l.Kind]
	if !ok {
		return c.Literal{}, fmt.Errorf("literal kind %q", l.Kind)
	}
	return c.Literal{Kind: k, Value: l.Value}, nil
}

// compared converts a measure and an operator.
func compared(measure, op string) (c.Measure, c.Comparison, error) {
	m, ok := measures[measure]
	if !ok {
		return 0, 0, fmt.Errorf("measure %q", measure)
	}
	o, ok := comparisons[op]
	if !ok {
		return 0, 0, fmt.Errorf("operator %q", op)
	}
	return m, o, nil
}

// convertFact converts one fact.
func convertFact(f Fact) (c.Fact, error) {
	var out c.Fact
	var err error
	if out.Measure, out.Op, err = compared(f.Measure, f.Op); err != nil {
		return out, err
	}
	if f.Of != nil {
		if out.Of, err = ep(*f.Of); err != nil {
			return out, err
		}
	}
	if p := f.Passed; p != nil {
		out.Passed = &c.PassedAt{Callback: uint8(p.Callback), Param: uint8(p.Param)}
	}
	if f.Lit != nil {
		l, err := lit(*f.Lit)
		if err != nil {
			return out, err
		}
		out.Lit = &l
	}
	if t := f.Term; t != nil {
		of, err := ep(t.Of)
		if err != nil {
			return out, err
		}
		m, ok := measures[t.Measure]
		if !ok {
			return out, fmt.Errorf("measure %q", t.Measure)
		}
		out.Term = &c.Term{Of: of, Measure: m, Divide: t.Divide, Add: t.Add, Before: t.Before}
	}
	for _, w := range f.When {
		var k c.Cond
		if k.Measure, k.Op, err = compared(w.Measure, w.Op); err != nil {
			return out, err
		}
		if k.Of, err = ep(w.Of); err != nil {
			return out, err
		}
		if k.Lit, err = lit(w.Lit); err != nil {
			return out, err
		}
		out.When = append(out.When, k)
	}
	return out, nil
}
