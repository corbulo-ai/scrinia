package rust

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// attr is one attribute as written: its path, and its `= value` string or its delimited argument tokens.
type attr struct {
	name  string
	value *token  // `= "..."`: the value; nil otherwise
	args  []token // `(...)`: the tokens between the delimiters; nil otherwise
}

// pathAlt is a #[path] file of a module: the path, under the condition that selects it (nil: always).
type pathAlt struct {
	path string
	when *cond
}

// effect is what an item's attributes state about its presence and its module file: the conjunction of its cfg
// predicates, and its #[path] attributes (a cfg_attr may select one under a condition).
type effect struct {
	cfg      *cond
	paths    []pathAlt
	macroUse bool // #[macro_use]
}

// builtinAttrs are the attributes the language defines (Reference, "Attributes", built-in attributes index) other
// than those with a row of their own: they are declaration facts, never a macro.
var builtinAttrs = map[string]bool{"ignore": true, "should_panic": true, "automatically_derived": true,
	"macro_export": true, "macro_use": true, "proc_macro": true, "proc_macro_derive": true, "proc_macro_attribute": true,
	"allow": true, "warn": true, "deny": true, "forbid": true, "expect": true, "deprecated": true, "must_use": true,
	"link": true, "link_name": true, "link_ordinal": true, "no_link": true, "repr": true, "crate_type": true,
	"no_main": true, "link_section": true, "used": true, "crate_name": true, "inline": true, "cold": true,
	"no_builtins": true, "target_feature": true, "track_caller": true, "instruction_set": true, "doc": true,
	"no_std": true, "no_implicit_prelude": true, "recursion_limit": true, "type_length_limit": true,
	"panic_handler": true, "global_allocator": true, "windows_subsystem": true, "feature": true,
	"non_exhaustive": true, "debugger_visualizer": true, "collapse_debuginfo": true, "unsafe": true, "naked": true,
	"coverage": true, "diagnostic::on_unimplemented": true, "diagnostic::do_not_recommend": true,
	// the compiler's own attributes the standard library is written with (its staged API and lang items, rustc's
	// builtin attributes and builtin macros: library/core, alloc and std of the pinned toolchain): none is an
	// attribute macro that could gate its item (gates.go markGates)
	"stable": true, "unstable": true, "lang": true, "allow_internal_unstable": true, "allow_internal_unsafe": true,
	"derive_const": true, "must_not_suspend": true, "fundamental": true, "optimize": true, "unstable_feature_bound": true,
	"linkage": true, "prelude_import": true, "marker": true, "define_opaque": true, "default": true, "cfi_encoding": true,
	"alloc_error_handler": true, "thread_local": true, "autodiff_forward": true, "autodiff_reverse": true,
	"offload_kernel": true}

// toolPrefixes are the tool attribute namespaces the compiler accepts without a macro (Reference, "Tool attributes"),
// with the diagnostic namespace and the rustc_ attributes the compiler reserves for itself.
var toolPrefixes = []string{"rustfmt::", "clippy::", "rustdoc::", "miri::", "diagnostic::", "rustc_"}

// attrRow is the construct row an attribute counts on.
func attrRow(name string) uint16 {
	switch name {
	case "cfg", "cfg_attr":
		return rAttrCfg
	case "path":
		return rAttrPath
	case "test", "bench":
		return rAttrTest
	case "derive":
		return rAttrDerive
	case "no_mangle", "export_name":
		return rAttrExport
	}
	if builtinAttrs[name] {
		return rAttrItem
	}
	for _, p := range toolPrefixes {
		if strings.HasPrefix(name, p) {
			return rAttrItem
		}
	}
	return rAttrMacro
}

// shapesPresence reports an attribute this stage interprets: cfg, cfg_attr and path.
func shapesPresence(name string) bool { return name == "cfg" || name == "cfg_attr" || name == "path" }

// apply adds an attribute's effect (cfg, cfg_attr, path) to e; other attributes change nothing.
func (e *effect) apply(a attr) error {
	switch a.name {
	case "cfg":
		c, err := predicateOf(a.args)
		if err != nil {
			return fmt.Errorf("cfg: %w", err)
		}
		e.cfg = and(e.cfg, c)
	case "path":
		if a.value == nil || a.value.kind != 's' {
			return fmt.Errorf("path attribute without a string value")
		}
		e.paths = append(e.paths, pathAlt{path: a.value.text})
	case "cfg_attr":
		return e.applyCfgAttr(a.args)
	}
	return nil
}

// applyCfgAttr applies cfg_attr(predicate, attrs...): each attribute holds only when the predicate does.
func (e *effect) applyCfgAttr(args []token) error {
	parts := splitTop(args)
	if len(parts) < 1 {
		return fmt.Errorf("cfg_attr without a predicate")
	}
	pred, err := predicateTokens(parts[0])
	if err != nil {
		return fmt.Errorf("cfg_attr predicate: %w", err)
	}
	for _, p := range parts[1:] {
		a, err := attrOf(p)
		if err != nil {
			return fmt.Errorf("cfg_attr: %w", err)
		}
		var inner effect
		if err := inner.apply(a); err != nil {
			return err
		}
		if inner.cfg != nil {
			e.cfg = and(e.cfg, &cond{op: model.CondOr, kids: []*cond{{op: model.CondNot, kids: []*cond{pred}}, inner.cfg}})
		}
		for _, pa := range inner.paths {
			e.paths = append(e.paths, pathAlt{path: pa.path, when: and(pred, pa.when)})
		}
	}
	return nil
}

// predicateOf parses cfg's argument tokens: exactly one predicate.
func predicateOf(args []token) (*cond, error) {
	parts := splitTop(args)
	if len(parts) != 1 {
		return nil, fmt.Errorf("cfg takes one predicate, has %d", len(parts))
	}
	return predicateTokens(parts[0])
}

func predicateTokens(toks []token) (*cond, error) {
	p := &condParser{toks: toks}
	c, err := p.pred()
	if err != nil {
		return nil, err
	}
	if p.i != len(toks) {
		return nil, fmt.Errorf("trailing tokens after the predicate")
	}
	return c, nil
}

// attrOf reads one attribute of a cfg_attr list: a path, then `= value` or a delimited argument list.
func attrOf(toks []token) (attr, error) {
	if len(toks) == 0 || toks[0].kind != 'i' {
		return attr{}, fmt.Errorf("an attribute without a path")
	}
	a := attr{name: toks[0].text}
	rest := toks[1:]
	switch {
	case len(rest) == 0:
	case rest[0].kind == '=' && len(rest) == 2:
		a.value = &rest[1]
	case (rest[0].kind == '(' || rest[0].kind == '[') && len(rest) >= 2 && closes(rest[0].kind, rest[len(rest)-1].kind):
		a.args = rest[1 : len(rest)-1]
	default:
		return attr{}, fmt.Errorf("attribute %s has unreadable arguments", a.name)
	}
	return a, nil
}

func closes(open, closing byte) bool {
	return open == '(' && closing == ')' || open == '[' && closing == ']'
}

// splitTop splits tokens at the commas outside any delimiters, dropping an empty last part (a trailing comma).
func splitTop(toks []token) [][]token {
	var out [][]token
	depth, start := 0, 0
	for i, t := range toks {
		switch t.kind {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, toks[start:i])
				start = i + 1
			}
		}
	}
	if start < len(toks) {
		out = append(out, toks[start:])
	}
	return out
}
