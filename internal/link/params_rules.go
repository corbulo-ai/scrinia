package link

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The class of a callback's parameter, taken from the library that calls it (workstream A). A function handed
// to a library call is called by the library: its callers are not the repository's, so its call-layer caller set is
// open (UsedAsValue) and the classes callers pass (params_value.go) cannot fix its parameters. When the catalogue rule
// of that library call states the class of the value it passes a parameter (catalog.Passed.Class: Express passes a
// route handler a Request and a Response), that invocation is a caller passing an instance of the class. A function
// whose every value taken is handed directly to such a call (each creation of its value an argument a rule's
// callback invokes), and whose other callers are direct calls, has its parameter's classes fixed: the rules' stated
// classes and its direct callers'. Any other use of its value, a rule stating no class for the parameter, a callback
// the rule calls only under a condition, or a function the rule's wiring takes for an error handler (its declared
// parameter count is the wiring's ErrorParams: it is not passed the request first) leaves the parameter open.

// libSite is a call of a library declaration the catalogue may rule: its site and its catalogue identity.
type libSite struct {
	site   callSite
	callee catalog.Callee
}

// ruleReg is one handing of a function's value to a library call whose rule invokes it: the creation op that makes
// the value, the class the invocation passes each parameter (nil: none stated), and the error handler parameter
// count of the rule's wiring (0: none).
type ruleReg struct {
	site        callSite
	passed      []*catalog.ClassName
	errorParams uint8
}

// nameKey is an external declaration of a link output: its unit table row and key.
type nameKey struct {
	unit uint32
	key  model.KeyHash
}

// outputNames are a link output's name rows by declaration.
func outputNames(o *model.LinkOutputTables) map[nameKey]declName {
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return o.Strings.At(x)
	}
	out := make(map[nameKey]declName, len(o.Names.Key))
	for n := range o.Names.Key {
		out[nameKey{o.Names.Unit[n], o.Names.Key[n]}] = declName{recv: str(o.Names.Recv[n]), name: str(o.Names.Name[n]), overload: str(o.Names.Overload[n])}
	}
	return out
}

// libraryCallee is the catalogue identity of a link output's call row to external declaration d of the unit at
// path: the receiver and catalogue name (the overload key, else the name) its name row states, as link looked its
// rules up (target.callee).
func libraryCallee(names map[nameKey]declName, d nameKey, path string) (catalog.Callee, bool) {
	nm, ok := names[d]
	if !ok {
		return catalog.Callee{}, false
	}
	return target{recv: nm.recv, name: nm.name, overload: nm.overload}.callee(path), true
}

// ruleRegistrations are one unit's handings of a repository function's value to library calls whose rule invokes
// it: per library call site (sites, at the versions the unit requires), per callback of its rules that invokes a
// function argument unconditionally, every argument the callback covers (the argument at its position; with the
// rule's variadic last parameter, every argument from it on and each element the call packs) that is the creation of
// a function value (created: the creation rows by op, to the callee's index in b).
func ruleRegistrations(cat *catalog.Catalog, required map[string]string, bs map[model.KeyHash]*fn, sites []libSite,
	created map[callOp]uint32, b *paramPortionBuilder) []regRow {
	var out []regRow
	for _, ls := range sites {
		rules := cat.LookupAt(ls.callee, required[ls.callee.Pkg])
		if len(rules.Entries) == 0 {
			continue
		}
		f := bs[ls.site.body]
		if f == nil || ls.site.op >= uint32(len(f.body.Ops.Kind)) || f.body.Ops.Kind[ls.site.op] != model.OpCall {
			continue
		}
		sp := f.body.Ops.Extra[ls.site.op]
		args := f.body.Operands[sp.Off : sp.Off+sp.N]
		for _, e := range rules.Entries {
			s := e.Summary
			if s == nil {
				continue
			}
			var errorParams uint8
			for _, w := range e.Wiring {
				errorParams = max(errorParams, w.ErrorParams)
			}
			for n := range s.Callbacks {
				cb := &s.Callbacks[n]
				if cb.Method != nil || cb.If != nil || cb.Function.Kind != model.PositionArg {
					continue // a method of an operand (callbackMethods), or a call under a condition the site may not meet
				}
				k := int(cb.Function.Index)
				var covered []model.Operand
				switch {
				case cb.Function.Index == catalog.LastFuncIndex:
					// the last function-valued argument (catalog.LastFunc): the call's last argument when it is the
					// creation of a function value and no spread stands before it; otherwise which argument it is
					// is not read here, and the function stays open
					if n := len(args); n > 0 && f.body.FirstSpread(model.OpIx(ls.site.op)) < 0 {
						covered = append(covered, args[n-1])
					}
				case k >= len(args):
				case s.Variadic && cb.Function.Index+1 == s.Params:
					covered = append(append(covered, args[k:]...), f.body.PackedElems(model.OpIx(ls.site.op))...)
				default:
					covered = append(covered, args[k])
				}
				passed := make([]*catalog.ClassName, len(cb.Params))
				for x := range cb.Params {
					passed[x] = cb.Params[x].Class
				}
				for _, x := range covered {
					if e, ok := created[callOp{body: ls.site.body, op: uint32(x)}]; ok {
						out = append(out, regRow{Body: b.body(ls.site.body), Op: uint32(x), Callee: e, Passed: passed, ErrorParams: errorParams})
					}
				}
			}
		}
	}
	return out
}

// ruleClasses are the classes the rule registrations regs pass parameter pos of a function declaring nParams
// parameters, or why the parameter is open: a registration whose wiring takes the function for an error handler,
// or one stating no class for the parameter.
func (pr *paramRun) ruleClasses(regs []ruleReg, pos, nParams uint32) (classes []classRef, open string) {
	var out []classRef
	for _, r := range regs {
		if r.errorParams > 0 && nParams == uint32(r.errorParams) {
			return nil, "an error handler the rule passes other parameters"
		}
		if pos >= uint32(len(r.passed)) || r.passed[pos] == nil {
			return nil, "a library call passing a value of no stated class"
		}
		// a library class by its published identity, as a typed call of its methods names it: a library slice holding
		// its declarations is linked through its rules (ruledStubs), never as repository code
		c := r.passed[pos]
		out = append(out, classRef{Pkg: c.Pkg, Name: c.Name})
	}
	return out, ""
}

// memberReadSite is the member name and the base of op i of body f when it reads a member of a value of no
// established class by name (a FieldRead whose field symbol names no declaring type).
func memberReadSite(f *fn, i int) (name string, base uint32, ok bool) {
	o := &f.body.Ops
	if o.Kind[i] != model.OpFieldRead || f.frag.Header.Semantics&model.UnitArityCalls == 0 {
		return "", 0, false
	}
	s := f.tab.sym(model.SymIx(o.B[i]))
	if s.recv != "" || s.pkg != "" || s.name == "" {
		return "", 0, false
	}
	base = uint32(o.A[i])
	if base >= uint32(len(o.Kind)) {
		return "", 0, false
	}
	return s.name, base, true
}
