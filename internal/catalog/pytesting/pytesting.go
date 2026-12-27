// Package pytesting is the catalogue of Python's test frameworks as tests call them (lang/python names a Python
// module m as py:m): unittest's TestCase assertions and unittest.mock's doubles, pytest's assertion helpers, and the
// standard sleep. A test asserts by these calls (or by the assert statement: pybuiltins' AssertionError), so the
// labels are what a test's assertion, double and sleep counts read.
//
// Keys: a TestCase subclass calls an assertion as self.assertEqual(...); with the class's one base outside the
// repository, lang/python names the call on that base as the class statement imports it (unittest.TestCase is
// (py:unittest, TestCase); unittest.case.TestCase (py:unittest.case, TestCase)), so both are keyed.
package pytesting

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"pytest", "unittest"}

const (
	unittestSource = "Python 3.10 Library Reference, unittest: TestCase assert methods (assertEqual … assertNoLogs, fail); unittest.mock: Mock, MagicMock, AsyncMock, patch, patch.object, patch.dict"
	pytestSource   = "pytest 8 API reference: pytest.raises, pytest.warns, pytest.deprecated_call, pytest.fail"
	timeSource     = "Python 3.10 Library Reference, time.sleep"
)

// Package is the Python test frameworks' catalogue package.
var Package = &c.Package{ID: 304, Name: "pytesting", Entries: entries()}

// testCaseAsserts are unittest.TestCase's assertion methods (and their deprecated aliases): each fails the test when
// it does not hold.
var testCaseAsserts = []string{"assertEqual", "assertNotEqual", "assertTrue", "assertFalse", "assertIs", "assertIsNot",
	"assertIsNone", "assertIsNotNone", "assertIn", "assertNotIn", "assertIsInstance", "assertNotIsInstance",
	"assertRaises", "assertRaisesRegex", "assertWarns", "assertWarnsRegex", "assertLogs", "assertNoLogs",
	"assertAlmostEqual", "assertNotAlmostEqual", "assertGreater", "assertGreaterEqual", "assertLess", "assertLessEqual",
	"assertRegex", "assertNotRegex", "assertCountEqual", "assertMultiLineEqual", "assertSequenceEqual",
	"assertListEqual", "assertTupleEqual", "assertSetEqual", "assertDictEqual", "fail",
	"assertEquals", "assertNotEquals", "assertAlmostEquals", "assertRegexpMatches", "assertRaisesRegexp", "assert_"}

// claims are what TestCase's assertions say of their arguments. The first argument is what the test looks at and the
// second what it is compared with, as the reference writes them; assertIn names the member first. An assertion not
// listed says nothing the roles can carry, and is one all the same.
var claims = map[string]*c.Claim{
	"assertEqual": c.ClaimWith(model.EffectClaimEqual, 0, 1), "assertEquals": c.ClaimWith(model.EffectClaimEqual, 0, 1),
	"assertIs": c.ClaimWith(model.EffectClaimEqual, 0, 1), "assertMultiLineEqual": c.ClaimWith(model.EffectClaimEqual, 0, 1),
	"assertListEqual": c.ClaimWith(model.EffectClaimEqual, 0, 1), "assertTupleEqual": c.ClaimWith(model.EffectClaimEqual, 0, 1),
	"assertSetEqual": c.ClaimWith(model.EffectClaimEqual, 0, 1), "assertDictEqual": c.ClaimWith(model.EffectClaimEqual, 0, 1),
	"assertNotEqual": c.ClaimWith(model.EffectClaimDiffers, 0, 1), "assertNotEquals": c.ClaimWith(model.EffectClaimDiffers, 0, 1),
	"assertIsNot":  c.ClaimWith(model.EffectClaimDiffers, 0, 1),
	"assertIsNone": c.ClaimOf(model.EffectClaimAbsent, 0), "assertIsNotNone": c.ClaimOf(model.EffectClaimPresent, 0),
	"assertTrue": c.ClaimOf(model.EffectClaimTrue, 0), "assert_": c.ClaimOf(model.EffectClaimTrue, 0),
	"assertFalse": c.ClaimOf(model.EffectClaimFalse, 0),
	"assertIn":    c.ClaimWith(model.EffectClaimContains, 1, 0), "assertNotIn": c.ClaimWith(model.EffectClaimLacks, 1, 0),
	"assertGreater": c.ClaimWith(model.EffectClaimAbove, 0, 1), "assertGreaterEqual": c.ClaimWith(model.EffectClaimAtLeast, 0, 1),
	"assertLess": c.ClaimWith(model.EffectClaimBelow, 0, 1), "assertLessEqual": c.ClaimWith(model.EffectClaimAtMost, 0, 1),
	"assertRaises": c.ClaimOf(model.EffectClaimRaisesKind, 0), "assertRaisesRegex": c.ClaimOf(model.EffectClaimRaisesKind, 0),
	"assertRaisesRegexp": c.ClaimOf(model.EffectClaimRaisesKind, 0),
}

// claimed are the operand roles of assertion name.
func claimed(name string) []c.OperandRole {
	if k, ok := claims[name]; ok {
		return k.Roles()
	}
	return nil
}

func entries() []c.Entry {
	assert := []model.LabelKind{model.LabelAssert}
	double := []model.LabelKind{model.LabelTestDouble}
	var out []c.Entry
	for _, pkg := range []string{"py:unittest", "py:unittest.case"} {
		for _, name := range testCaseAsserts {
			out = append(out, c.Rule(c.M(pkg, "TestCase", name), c.Entry{Labels: assert, Roles: claimed(name), Source: unittestSource}),
				c.Rule(c.M(pkg, "IsolatedAsyncioTestCase", name), c.Entry{Labels: assert, Roles: claimed(name), Source: unittestSource}))
		}
	}
	for _, pkg := range []string{"py:unittest.mock", "py:mock"} {
		for _, name := range []string{"Mock", "MagicMock", "AsyncMock", "NonCallableMock", "patch", "create_autospec"} {
			out = append(out, c.Rule(c.Fn(pkg, name), c.Entry{Labels: double, Source: unittestSource}))
		}
		for _, name := range []string{"object", "dict", "multiple"} {
			out = append(out, c.Rule(c.Fn(pkg+".patch", name), c.Entry{Labels: double, Source: unittestSource}))
		}
	}
	for _, name := range []string{"raises", "warns", "deprecated_call", "fail"} {
		e := c.Entry{Labels: assert, Source: pytestSource}
		if name == "raises" {
			e.Roles = c.ClaimOf(model.EffectClaimRaisesKind, 0).Roles()
		}
		out = append(out, c.Rule(c.Fn("py:pytest", name), e))
	}
	out = append(out, c.Rule(c.Fn("py:time", "sleep"), c.Entry{Labels: []model.LabelKind{model.LabelSleep}, Source: timeSource}))
	return out
}
