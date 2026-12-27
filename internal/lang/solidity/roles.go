package solidity

import (
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// testKey names a function declaration of a file for its test role: its contract, name and declaration line.
type testKey struct {
	owner, name string
	line        uint32
}

// forgeRuns reports a checkout file whose contracts Foundry's test runner (forge test) runs: a source or test file
// of a Foundry project. Measured with forge 1.8.5 (proof solidity-s15-recog): it runs the test functions of contracts
// in src/ and test/, not those of script/ (class Tooling) or of dependencies (lib/, node_modules: class Vendored).
func (p *plan) forgeRuns(f int) bool {
	c := p.files[f].Class
	return !p.isStub(f) && p.headers[f] != nil && p.projectOf(f).kind == projFoundry &&
		(c == model.CodeClassSource || c == model.CodeClassTest)
}

// testRoleOf is the role forge's runner calls a public or external function named name with params parameters as:
// a name starting with "test" is a test (testFuzz…, and testFail…, which forge 1.x refuses to run and older forge ran
// expecting a revert, included), a fuzz target when it takes parameters (forge passes them random values); a name
// starting with "invariant" or "statefulFuzz" is an invariant test (forge calls it after each random sequence of
// calls), a test entry: the roles have no invariant kind. Any other name has none (setUp, which the runner calls
// before each test of its contract on a fresh copy of the state, has no form).
func testRoleOf(name string, params int) model.CallableRole {
	switch {
	case strings.HasPrefix(name, "test") && params > 0:
		return model.RoleFuzz
	case strings.HasPrefix(name, "test"), strings.HasPrefix(name, "invariant"), strings.HasPrefix(name, "statefulFuzz"):
		return model.RoleTestEntry
	}
	return model.RoleNone
}

// testRoles finds the functions forge runs as tests: for every non-abstract contract of a file forge runs, each
// public or external function with a body that is a member of the contract (the first declaration of its name and
// parameter types in the contract's linearisation: its own, or one it inherits and does not override) and whose name
// is a test's. The role is the declaration's (a checkout file's: a stub has no body), so a test an abstract base
// declares is a test when a contract forge runs inherits it, and has no role when none does. A contract whose
// linearisation is not known (a base that does not resolve) contributes its own declarations only.
func (p *plan) testRoles() {
	p.tests = map[int]map[testKey]model.CallableRole{}
	for _, f := range p.sources() {
		if !p.forgeRuns(f) {
			continue
		}
		for _, c := range p.headers[f].Contracts {
			if c.Kind != declContract {
				continue
			}
			members := []ckey{{f, c.Name}}
			if r := p.lin[ckey{f, c.Name}]; r.fail == "" && r.why == model.ReasonInvalid {
				members = r.list
			}
			seen := map[string]bool{}
			for _, m := range members {
				if p.headers[m.file] == nil {
					continue
				}
				for _, fn := range p.headers[m.file].Funcs {
					if fn.Owner != m.name || fn.Kind != fnFunction {
						continue
					}
					sig := signatureText(fn)
					if seen[sig] {
						continue
					}
					seen[sig] = true
					if !fn.Body || fn.Vis == "internal" || fn.Vis == "private" || p.isStub(m.file) {
						continue
					}
					if role := testRoleOf(fn.Name, len(fn.Params)); role != model.RoleNone {
						if p.tests[m.file] == nil {
							p.tests[m.file] = map[testKey]model.CallableRole{}
						}
						p.tests[m.file][testKey{m.name, fn.Name, fn.Line}] = role
					}
				}
			}
		}
	}
}

// signatureText is a function's name and parameter types as written: what an override must repeat.
func signatureText(fn funcFact) string {
	ts := make([]string, len(fn.Params))
	for i, s := range fn.Params {
		ts[i] = s.Type
	}
	return fn.Name + "(" + strings.Join(ts, ",") + ")"
}

// testText is the test roles of file f's declarations, in a fixed order: part of its fragment's key, since a
// contract of another file inheriting one of its tests gives it a role.
func (p *plan) testText(f int) string {
	var out []string
	for k, r := range p.tests[f] {
		out = append(out, fmt.Sprintf("%s.%s@%d=%s", k.owner, k.name, k.line, r))
	}
	sort.Strings(out)
	return strings.Join(out, ";")
}

// getterLine is the line of an inherited entry key that names a public state variable's getter (a function's line
// is 1-based).
const getterLine = 0

// inheritedEntries finds the members an abstract contract declares that a deployable contract of the repository runs
// as its own entries (Solidity documentation, "Inheritance": a derived contract's external interface holds every
// public and external function, receive, fallback and public state variable getter it inherits and does not
// override): for every non-abstract contract of a checkout file, each slot of its linearisation (a function's name
// and parameter types; receive and fallback by name; a getter's name and key types) belongs to the most derived
// contract declaring it, and an abstract contract's public or external member that owns a slot is an entry (Outside),
// as its deployable heir's own are. A contract whose linearisation is not known (a base that does not resolve)
// counts over the part of its hierarchy that is (a missing base may override a member: it is counted an entry).
func (p *plan) inheritedEntries() {
	p.entries = map[int]map[testKey]bool{}
	for _, f := range p.sources() {
		for _, c := range p.headers[f].Contracts {
			if c.Kind != declContract {
				continue
			}
			p.outsideMembers(ckey{f, c.Name}, func(m ckey, kind declKind, o outsideMember) {
				if kind != declAbstract || p.isStub(m.file) {
					return
				}
				if p.entries[m.file] == nil {
					p.entries[m.file] = map[testKey]bool{}
				}
				p.entries[m.file][testKey{m.name, o.name, o.line}] = true
			})
		}
	}
}

// outsideMember is a member of a contract's external interface as the contract that declares it writes it: a function
// (fn), receive or fallback, or the getter of a public state variable (fn nil, line getterLine).
type outsideMember struct {
	name, signature string
	line            uint32
	fn              *funcFact
}

// outsideMembers visits the members of deployable contract k's external interface, each once, with the contract that
// declares it and that contract's kind: every slot of the linearisation belongs to the most derived contract declaring
// it (inheritedEntries).
func (p *plan) outsideMembers(k ckey, visit func(m ckey, kind declKind, o outsideMember)) {
	seen := map[string]bool{}
	claim := func(slot string) bool {
		if seen[slot] {
			return false
		}
		seen[slot] = true
		return true
	}
	for _, m := range p.linearize(k).declaring(k) {
		cf := p.contractOf(m)
		if cf == nil {
			continue
		}
		for i := range p.headers[m.file].Funcs {
			fn := &p.headers[m.file].Funcs[i]
			if fn.Owner != m.name {
				continue
			}
			switch fn.Kind {
			case fnFunction:
				sig := signatureText(*fn)
				if claim(sig) && fn.Body && (fn.Vis == "public" || fn.Vis == "external") {
					visit(m, cf.Kind, outsideMember{name: fn.Name, signature: sig, line: fn.Line, fn: fn})
				}
			case fnReceive, fnFallback:
				if claim(fn.Name) {
					visit(m, cf.Kind, outsideMember{name: fn.Name, signature: fn.Name + "()", line: fn.Line, fn: fn})
				}
			case fnModifier, fnConstructor:
			}
		}
		for _, v := range cf.Vars {
			if sig, ok := getterSignature(v); ok && claim(sig) {
				visit(m, cf.Kind, outsideMember{name: v.Name, signature: sig, line: getterLine})
			}
		}
	}
}

// getterSignature is the signature text of a public state variable's getter (signatureText's form): its name and a
// parameter per mapping key (the key's type) and array level (uint256); false for a variable without a getter or
// whose type does not read.
func getterSignature(v varFact) (string, bool) {
	if !v.Public {
		return "", false
	}
	t, err := parseType(v.Type)
	if err != nil {
		return "", false
	}
	var keys []string
	for t.kind == tMapping || t.kind == tArray {
		if t.kind == tMapping {
			keys = append(keys, t.key.canonical())
		} else {
			keys = append(keys, "uint256")
		}
		t = t.elem
	}
	return v.Name + "(" + strings.Join(keys, ",") + ")", true
}

// entryText is the inherited entries of file f's declarations, in a fixed order: part of its fragment's key, since
// a deployable contract of another file inheriting one of its members makes it an entry.
func (p *plan) entryText(f int) string {
	var out []string
	for k := range p.entries[f] {
		out = append(out, fmt.Sprintf("%s.%s@%d", k.owner, k.name, k.line))
	}
	sort.Strings(out)
	return strings.Join(out, ";")
}

// inheritedEntry reports whether the member name declared at line of the contract in scope sc is an entry of a
// deployable contract inheriting it (inheritedEntries; getterLine for a getter).
func (dw *declWriter) inheritedEntry(sc scope, name string, line uint32) bool {
	return dw.p.entries[dw.f][testKey{sc.contract, name, line}]
}

// testRole is the role forge's runner calls the function declared at n's line as (testRoles).
func (dw *declWriter) testRole(sc scope, name string, line uint32) model.CallableRole {
	if r, ok := dw.p.tests[dw.f][testKey{sc.contract, name, line}]; ok {
		return r
	}
	return model.RoleNone
}
