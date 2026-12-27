package python

import (
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Roles. A module's top level is its initialiser (it runs once, when the module is first imported). The block of a
// module-level `if __name__ == "__main__":` runs only when the file is the program (python file.py, python -m):
// never on import, so it is not part of the initialiser but its own callable, the program's entry (RoleMain).
// Tests are what the two standard runners collect: pytest's test_* functions and the test* methods of Test* classes
// in its test files, and the test* methods of unittest.TestCase subclasses (unittest runs them from any module a
// loader names).

// isTestFile is pytest's collection rule: test_*.py, *_test.py, conftest.py.
func isTestFile(p string) bool {
	base := path.Base(p)
	return strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py") || base == "conftest.py"
}

// unittestCase are the dotted paths unittest's TestCase class is imported by.
var unittestCase = map[string]bool{"unittest.TestCase": true, "unittest.case.TestCase": true, "unittest.IsolatedAsyncioTestCase": true}

// testRole is the role of callable name of module m (a method of c when c is not nil): a test the runner calls,
// or none.
func (u *unit) testRole(m *module, c *class, name string) model.CallableRole {
	if !strings.HasPrefix(name, "test") {
		return model.RoleNone
	}
	switch {
	case c == nil && isTestFile(m.path) && strings.HasPrefix(name, "test_"):
		return model.RoleTestEntry
	case c != nil && u.isTestCase(c.qn, map[string]bool{}):
		return model.RoleTestEntry
	case c != nil && isTestFile(m.path) && strings.HasPrefix(c.qn[strings.LastIndex(c.qn, ".")+1:], "Test"):
		return model.RoleTestEntry
	}
	return model.RoleNone
}

// isTestCase reports a class that derives, through classes of the unit, from unittest's TestCase.
func (u *unit) isTestCase(qn string, seen map[string]bool) bool {
	c := u.class(qn)
	if c == nil || seen[qn] {
		return false
	}
	seen[qn] = true
	for _, b := range c.libBases {
		if unittestCase[b] {
			return true
		}
	}
	for _, b := range c.bases {
		if u.isTestCase(b, seen) {
			return true
		}
	}
	return false
}

// isMainGuard reports the test __name__ == "__main__" (either way round).
func isMainGuard(t *Node) bool {
	if t == nil || t.C != "Compare" {
		return false
	}
	ops, cs := t.List("ops"), t.List("comparators")
	if len(ops) != 1 || ops[0].C != "Eq" || len(cs) != 1 {
		return false
	}
	l, r := t.Node("left"), cs[0]
	name := func(n *Node) bool { return n.C == "Name" && n.Str("id") == "__name__" }
	main := func(n *Node) bool { return n.C == "Constant" && n.K == "str" && n.Value() == "__main__" }
	return name(l) && main(r) || main(l) && name(r)
}

// mainBlock is the callable a main guard's block is: module-level code, run as the program's entry. A module may
// guard several blocks (bottle.py guards one at its top and one at its end): each is its own callable
// <module>.__main__ of ordinal ord, its place among the module's main guards in source order, as two defs of one
// name are two declarations of one name (ordinals): its span is its block's, and a module's first guard keeps the
// key a lone guard has.
func (u *unit) mainBlock(m *module, guard *Node, ord uint32) *ctree.Func {
	f := &ctree.Func{Name: m.name + ".__main__", Kind: model.CallableFunction, Role: model.RoleMain, Result: ctree.Void(), Site: site(guard),
		Ord: ord}
	x := &fn{u: u, m: m, scope: m.doc.Scope, ids: map[string]ctree.LocalID{}, types: map[string]*ctree.TypeRef{}, top: true,
		caughtNames: map[string]int{}, fnc: f}
	f.Body = x.block(guard.List("body"), site(guard))
	return f
}
