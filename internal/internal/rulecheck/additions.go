package main

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// checkAdditions checks what the added fields require of a rule: a contract only on an interface method (a
// declaration with no body), an exit stated exactly when the rule never returns, roles and configuration reads on a
// rule whose summary gives the counts their positions are checked against (checkEndpoints), roles_variadic only
// where the last role is the variadic parameter, each configuration kind with the positions it reads, and a bound
// result of function type bound to another result slot.
func checkAdditions(r record.Record, d decl) []string {
	var bad []string
	if r.Contract && d != nil && d.hasBody() {
		bad = append(bad, "contract on a declaration with a body: only an interface method's rule holds for every implementation")
	}
	s := r.Summary
	noReturn := s != nil && s.NoReturn
	switch {
	case noReturn && r.Exit == "":
		bad = append(bad, "never returns, and states no exit: how it leaves is stated, never assumed")
	case !noReturn && r.Exit != "":
		bad = append(bad, fmt.Sprintf("exit %q, and the rule does not say no_return", r.Exit))
	}
	if (len(r.Roles) > 0 || r.RolesComplete || r.RolesVariadic || len(r.Config) > 0) && s == nil {
		return append(bad, "roles or configuration reads name positions: the rule states its summary's counts")
	}
	if r.RolesVariadic {
		last := len(r.Roles) - 1
		switch {
		case !s.Variadic:
			bad = append(bad, "roles_variadic, and the rule is not variadic")
		case last < 0 || r.Roles[last].At.Kind != "arg" || r.Roles[last].At.Index != s.Params-1:
			bad = append(bad, "roles_variadic: the last role is not on the variadic parameter")
		}
	}
	for i, w := range r.Config {
		need := func(ok bool, what string) {
			if !ok {
				bad = append(bad, fmt.Sprintf("config %d (%s): %s", i, w.Kind, what))
			}
		}
		switch w.Kind {
		case "env", "flag":
			need(w.Path != nil, "names the argument holding the name read")
		case "request_param":
			need(w.Path != nil, "names the argument holding the name read")
			need(w.Source != "", "names the request source")
		case "struct":
			need(w.Handler != nil, "names the argument holding the struct filled")
			need(w.TagKey != "", "names the tag key read")
		case "file":
			need(w.Path != nil || w.Default != "", "names the argument holding the file or its default")
		}
		need(!w.Rest || w.Handler != nil, "rest without a handler")
		need(w.Source == "" || w.Kind == "request_param", "only a request parameter names a source")
	}
	if s == nil || d == nil {
		return bad
	}
	for i, x := range s.Result {
		if x.Bound == nil {
			continue
		}
		where := fmt.Sprintf("result row %d", i)
		switch b := *x.Bound; {
		case b < 0 || b >= s.Results:
			bad = append(bad, fmt.Sprintf("%s: bound slot %d outside %d results", where, b, s.Results))
		case b == x.Slot:
			bad = append(bad, fmt.Sprintf("%s: bound to itself", where))
		}
		t, ok := d.slot(record.Endpoint{Kind: "res", Index: x.Slot})
		if !ok {
			continue
		}
		switch _, _, fn := t.function(); fn {
		case no:
			bad = append(bad, fmt.Sprintf("%s: bound, and result %d (%s) is not a function", where, x.Slot, t.text()))
		case unknown:
			bad = append(bad, fmt.Sprintf("%s: bound, and cannot confirm result %d is a function", where, x.Slot))
		}
	}
	return bad
}

// checkTag checks a tag line: its tag converts (a key, a known role, exactly one of a format and a configuration
// source, nothing a callee's rule states).
func checkTag(r record.Record) []string {
	var bad []string
	if len(r.Sources) == 0 {
		bad = append(bad, "sources is empty")
	}
	if _, err := record.ConvertTag(r); err != nil {
		bad = append(bad, err.Error())
	}
	return bad
}

// checkCell checks a cell line: it converts (record.ConvertCell), cites its source, and a real field it names is one
// the library declares (confirmed through the language's front end; a language whose declarations do not decide it
// is a finding).
func checkCell(r record.Record, lib library) []string {
	var bad []string
	if len(r.Sources) == 0 {
		bad = append(bad, "sources is empty")
	}
	cl, err := record.ConvertCell(r)
	if err != nil {
		return append(bad, err.Error())
	}
	if f := cl.Field; f != nil {
		switch lib.field(f.Pkg, f.Type, f.Name) {
		case no:
			bad = append(bad, fmt.Sprintf("%s.%s declares no field %q", f.Pkg, f.Type, f.Name))
		case unknown:
			bad = append(bad, fmt.Sprintf("cannot confirm field %q of %s.%s from this language's declarations", f.Name, f.Pkg, f.Type))
		case yes:
		}
	}
	return bad
}
