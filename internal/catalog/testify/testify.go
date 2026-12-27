// Package testify is the catalogue of github.com/stretchr/testify: assertions (assert, require and their
// Assertions methods), test doubles (mock), and suite registration. The assertion names are every exported
// function of assert and require whose first parameter is a TestingT, and every exported method of their
// Assertions type, at v1.11.1.
package testify

import (
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	assertPkg  = "github.com/stretchr/testify/assert"
	requirePkg = "github.com/stretchr/testify/require"
	mockPkg    = "github.com/stretchr/testify/mock"
	suitePkg   = "github.com/stretchr/testify/suite"
)

// Package is the testify catalogue package.
var Package = &c.Package{ID: 20, Name: "testify", Entries: entries()}

var assertFuncs = []string{
	"Condition", "Conditionf", "Contains", "Containsf", "DirExists", "DirExistsf", "ElementsMatch", "ElementsMatchf",
	"Empty", "Emptyf", "Equal", "EqualError", "EqualErrorf", "EqualExportedValues", "EqualExportedValuesf", "Equalf",
	"EqualValues", "EqualValuesf", "Error", "ErrorAs", "ErrorAsf", "ErrorContains", "ErrorContainsf", "Errorf",
	"ErrorIs", "ErrorIsf", "Eventually", "Eventuallyf", "EventuallyWithT", "EventuallyWithTf", "Exactly", "Exactlyf",
	"Fail", "Failf", "FailNow", "FailNowf", "False", "Falsef", "FileExists", "FileExistsf", "Greater", "Greaterf",
	"GreaterOrEqual", "GreaterOrEqualf", "HTTPBodyContains", "HTTPBodyContainsf", "HTTPBodyNotContains",
	"HTTPBodyNotContainsf", "HTTPError", "HTTPErrorf", "HTTPRedirect", "HTTPRedirectf", "HTTPStatusCode",
	"HTTPStatusCodef", "HTTPSuccess", "HTTPSuccessf", "Implements", "Implementsf", "InDelta", "InDeltaf",
	"InDeltaMapValues", "InDeltaMapValuesf", "InDeltaSlice", "InDeltaSlicef", "InEpsilon", "InEpsilonf",
	"InEpsilonSlice", "InEpsilonSlicef", "IsDecreasing", "IsDecreasingf", "IsIncreasing", "IsIncreasingf",
	"IsNonDecreasing", "IsNonDecreasingf", "IsNonIncreasing", "IsNonIncreasingf", "IsNotType", "IsNotTypef", "IsType",
	"IsTypef", "JSONEq", "JSONEqf", "Len", "Lenf", "Less", "Lessf", "LessOrEqual", "LessOrEqualf", "Negative",
	"Negativef", "Never", "Neverf", "New", "Nil", "Nilf", "NoDirExists", "NoDirExistsf", "NoError", "NoErrorf",
	"NoFileExists", "NoFileExistsf", "NotContains", "NotContainsf", "NotElementsMatch", "NotElementsMatchf",
	"NotEmpty", "NotEmptyf", "NotEqual", "NotEqualf", "NotEqualValues", "NotEqualValuesf", "NotErrorAs",
	"NotErrorAsf", "NotErrorIs", "NotErrorIsf", "NotImplements", "NotImplementsf", "NotNil", "NotNilf", "NotPanics",
	"NotPanicsf", "NotRegexp", "NotRegexpf", "NotSame", "NotSamef", "NotSubset", "NotSubsetf", "NotZero", "NotZerof",
	"Panics", "Panicsf", "PanicsWithError", "PanicsWithErrorf", "PanicsWithValue", "PanicsWithValuef", "Positive",
	"Positivef", "Regexp", "Regexpf", "Same", "Samef", "Subset", "Subsetf", "True", "Truef", "WithinDuration",
	"WithinDurationf", "WithinRange", "WithinRangef", "YAMLEq", "YAMLEqf", "Zero", "Zerof",
}

var requireFuncs = []string{
	"Condition", "Conditionf", "Contains", "Containsf", "DirExists", "DirExistsf", "ElementsMatch", "ElementsMatchf",
	"Empty", "Emptyf", "Equal", "EqualError", "EqualErrorf", "EqualExportedValues", "EqualExportedValuesf", "Equalf",
	"EqualValues", "EqualValuesf", "Error", "ErrorAs", "ErrorAsf", "ErrorContains", "ErrorContainsf", "Errorf",
	"ErrorIs", "ErrorIsf", "Eventually", "Eventuallyf", "EventuallyWithT", "EventuallyWithTf", "Exactly", "Exactlyf",
	"Fail", "Failf", "FailNow", "FailNowf", "False", "Falsef", "FileExists", "FileExistsf", "Greater", "Greaterf",
	"GreaterOrEqual", "GreaterOrEqualf", "HTTPBodyContains", "HTTPBodyContainsf", "HTTPBodyNotContains",
	"HTTPBodyNotContainsf", "HTTPError", "HTTPErrorf", "HTTPRedirect", "HTTPRedirectf", "HTTPStatusCode",
	"HTTPStatusCodef", "HTTPSuccess", "HTTPSuccessf", "Implements", "Implementsf", "InDelta", "InDeltaf",
	"InDeltaMapValues", "InDeltaMapValuesf", "InDeltaSlice", "InDeltaSlicef", "InEpsilon", "InEpsilonf",
	"InEpsilonSlice", "InEpsilonSlicef", "IsDecreasing", "IsDecreasingf", "IsIncreasing", "IsIncreasingf",
	"IsNonDecreasing", "IsNonDecreasingf", "IsNonIncreasing", "IsNonIncreasingf", "IsNotType", "IsNotTypef", "IsType",
	"IsTypef", "JSONEq", "JSONEqf", "Len", "Lenf", "Less", "Lessf", "LessOrEqual", "LessOrEqualf", "Negative",
	"Negativef", "Never", "Neverf", "New", "Nil", "Nilf", "NoDirExists", "NoDirExistsf", "NoError", "NoErrorf",
	"NoFileExists", "NoFileExistsf", "NotContains", "NotContainsf", "NotElementsMatch", "NotElementsMatchf",
	"NotEmpty", "NotEmptyf", "NotEqual", "NotEqualf", "NotEqualValues", "NotEqualValuesf", "NotErrorAs",
	"NotErrorAsf", "NotErrorIs", "NotErrorIsf", "NotImplements", "NotImplementsf", "NotNil", "NotNilf", "NotPanics",
	"NotPanicsf", "NotRegexp", "NotRegexpf", "NotSame", "NotSamef", "NotSubset", "NotSubsetf", "NotZero", "NotZerof",
	"Panics", "Panicsf", "PanicsWithError", "PanicsWithErrorf", "PanicsWithValue", "PanicsWithValuef", "Positive",
	"Positivef", "Regexp", "Regexpf", "Same", "Samef", "Subset", "Subsetf", "True", "Truef", "WithinDuration",
	"WithinDurationf", "WithinRange", "WithinRangef", "YAMLEq", "YAMLEqf", "Zero", "Zerof",
}

var assertMethods = []string{
	"Condition", "Conditionf", "Contains", "Containsf", "DirExists", "DirExistsf", "ElementsMatch", "ElementsMatchf",
	"Empty", "Emptyf", "Equal", "EqualError", "EqualErrorf", "EqualExportedValues", "EqualExportedValuesf", "Equalf",
	"EqualValues", "EqualValuesf", "Error", "ErrorAs", "ErrorAsf", "ErrorContains", "ErrorContainsf", "Errorf",
	"ErrorIs", "ErrorIsf", "Eventually", "Eventuallyf", "EventuallyWithT", "EventuallyWithTf", "Exactly", "Exactlyf",
	"Fail", "Failf", "FailNow", "FailNowf", "False", "Falsef", "FileExists", "FileExistsf", "Greater", "Greaterf",
	"GreaterOrEqual", "GreaterOrEqualf", "HTTPBodyContains", "HTTPBodyContainsf", "HTTPBodyNotContains",
	"HTTPBodyNotContainsf", "HTTPError", "HTTPErrorf", "HTTPRedirect", "HTTPRedirectf", "HTTPStatusCode",
	"HTTPStatusCodef", "HTTPSuccess", "HTTPSuccessf", "Implements", "Implementsf", "InDelta", "InDeltaf",
	"InDeltaMapValues", "InDeltaMapValuesf", "InDeltaSlice", "InDeltaSlicef", "InEpsilon", "InEpsilonf",
	"InEpsilonSlice", "InEpsilonSlicef", "IsDecreasing", "IsDecreasingf", "IsIncreasing", "IsIncreasingf",
	"IsNonDecreasing", "IsNonDecreasingf", "IsNonIncreasing", "IsNonIncreasingf", "IsNotType", "IsNotTypef", "IsType",
	"IsTypef", "JSONEq", "JSONEqf", "Len", "Lenf", "Less", "Lessf", "LessOrEqual", "LessOrEqualf", "Negative",
	"Negativef", "Never", "Neverf", "Nil", "Nilf", "NoDirExists", "NoDirExistsf", "NoError", "NoErrorf",
	"NoFileExists", "NoFileExistsf", "NotContains", "NotContainsf", "NotElementsMatch", "NotElementsMatchf",
	"NotEmpty", "NotEmptyf", "NotEqual", "NotEqualf", "NotEqualValues", "NotEqualValuesf", "NotErrorAs",
	"NotErrorAsf", "NotErrorIs", "NotErrorIsf", "NotImplements", "NotImplementsf", "NotNil", "NotNilf", "NotPanics",
	"NotPanicsf", "NotRegexp", "NotRegexpf", "NotSame", "NotSamef", "NotSubset", "NotSubsetf", "NotZero", "NotZerof",
	"Panics", "Panicsf", "PanicsWithError", "PanicsWithErrorf", "PanicsWithValue", "PanicsWithValuef", "Positive",
	"Positivef", "Regexp", "Regexpf", "Same", "Samef", "Subset", "Subsetf", "True", "Truef", "WithinDuration",
	"WithinDurationf", "WithinRange", "WithinRangef", "YAMLEq", "YAMLEqf", "Zero", "Zerof",
}

var requireMethods = []string{
	"Condition", "Conditionf", "Contains", "Containsf", "DirExists", "DirExistsf", "ElementsMatch", "ElementsMatchf",
	"Empty", "Emptyf", "Equal", "EqualError", "EqualErrorf", "EqualExportedValues", "EqualExportedValuesf", "Equalf",
	"EqualValues", "EqualValuesf", "Error", "ErrorAs", "ErrorAsf", "ErrorContains", "ErrorContainsf", "Errorf",
	"ErrorIs", "ErrorIsf", "Eventually", "Eventuallyf", "EventuallyWithT", "EventuallyWithTf", "Exactly", "Exactlyf",
	"Fail", "Failf", "FailNow", "FailNowf", "False", "Falsef", "FileExists", "FileExistsf", "Greater", "Greaterf",
	"GreaterOrEqual", "GreaterOrEqualf", "HTTPBodyContains", "HTTPBodyContainsf", "HTTPBodyNotContains",
	"HTTPBodyNotContainsf", "HTTPError", "HTTPErrorf", "HTTPRedirect", "HTTPRedirectf", "HTTPStatusCode",
	"HTTPStatusCodef", "HTTPSuccess", "HTTPSuccessf", "Implements", "Implementsf", "InDelta", "InDeltaf",
	"InDeltaMapValues", "InDeltaMapValuesf", "InDeltaSlice", "InDeltaSlicef", "InEpsilon", "InEpsilonf",
	"InEpsilonSlice", "InEpsilonSlicef", "IsDecreasing", "IsDecreasingf", "IsIncreasing", "IsIncreasingf",
	"IsNonDecreasing", "IsNonDecreasingf", "IsNonIncreasing", "IsNonIncreasingf", "IsNotType", "IsNotTypef", "IsType",
	"IsTypef", "JSONEq", "JSONEqf", "Len", "Lenf", "Less", "Lessf", "LessOrEqual", "LessOrEqualf", "Negative",
	"Negativef", "Never", "Neverf", "Nil", "Nilf", "NoDirExists", "NoDirExistsf", "NoError", "NoErrorf",
	"NoFileExists", "NoFileExistsf", "NotContains", "NotContainsf", "NotElementsMatch", "NotElementsMatchf",
	"NotEmpty", "NotEmptyf", "NotEqual", "NotEqualf", "NotEqualValues", "NotEqualValuesf", "NotErrorAs",
	"NotErrorAsf", "NotErrorIs", "NotErrorIsf", "NotImplements", "NotImplementsf", "NotNil", "NotNilf", "NotPanics",
	"NotPanicsf", "NotRegexp", "NotRegexpf", "NotSame", "NotSamef", "NotSubset", "NotSubsetf", "NotZero", "NotZerof",
	"Panics", "Panicsf", "PanicsWithError", "PanicsWithErrorf", "PanicsWithValue", "PanicsWithValuef", "Positive",
	"Positivef", "Regexp", "Regexpf", "Same", "Samef", "Subset", "Subsetf", "True", "Truef", "WithinDuration",
	"WithinDurationf", "WithinRange", "WithinRangef", "YAMLEq", "YAMLEqf", "Zero", "Zerof",
}

// claims are what the assertions say of their operands, counted from the first after the test (assert.Equal(t, expected,
// actual)); a name with a trailing f says the same with a formatted message. One not listed says nothing the roles can
// carry (Eventually, InDelta, JSONEq), and is an assertion all the same.
var claims = map[string]*c.Claim{
	"Equal": c.ClaimWith(model.EffectClaimEqual, 1, 0), "EqualValues": c.ClaimWith(model.EffectClaimEqual, 1, 0),
	"Exactly": c.ClaimWith(model.EffectClaimEqual, 1, 0), "Same": c.ClaimWith(model.EffectClaimEqual, 1, 0),
	"NotEqual": c.ClaimWith(model.EffectClaimDiffers, 1, 0), "NotEqualValues": c.ClaimWith(model.EffectClaimDiffers, 1, 0),
	"Nil": c.ClaimOf(model.EffectClaimAbsent, 0), "NotNil": c.ClaimOf(model.EffectClaimPresent, 0),
	"True": c.ClaimOf(model.EffectClaimTrue, 0), "False": c.ClaimOf(model.EffectClaimFalse, 0),
	"Empty": c.ClaimOf(model.EffectClaimEmpty, 0), "NotEmpty": c.ClaimOf(model.EffectClaimNotEmpty, 0),
	"Contains": c.ClaimWith(model.EffectClaimContains, 0, 1), "NotContains": c.ClaimWith(model.EffectClaimLacks, 0, 1),
	"Len":     c.ClaimWith(model.EffectClaimLength, 0, 1),
	"Greater": c.ClaimWith(model.EffectClaimAbove, 0, 1), "GreaterOrEqual": c.ClaimWith(model.EffectClaimAtLeast, 0, 1),
	"Less": c.ClaimWith(model.EffectClaimBelow, 0, 1), "LessOrEqual": c.ClaimWith(model.EffectClaimAtMost, 0, 1),
	"Error": c.ClaimOf(model.EffectClaimFails, 0), "ErrorAs": c.ClaimOf(model.EffectClaimFails, 0),
	"NoError":    c.ClaimOf(model.EffectClaimSucceeds, 0),
	"ErrorIs":    c.ClaimWith(model.EffectClaimFailsWith, 0, 1),
	"EqualError": c.ClaimWith(model.EffectClaimFailsText, 0, 1), "ErrorContains": c.ClaimWith(model.EffectClaimFailsText, 0, 1),
	"Panics": c.ClaimOf(model.EffectClaimRaises, 0), "NotPanics": c.ClaimOf(model.EffectClaimNotRaises, 0),
}

// claimed are the roles of assertion name's operands, its first operand at argument from.
func claimed(name string, from uint8) []c.OperandRole {
	k, ok := claims[name]
	if !ok {
		if k, ok = claims[strings.TrimSuffix(name, "f")]; !ok {
			return nil
		}
	}
	at := *k
	at.Of = c.Arg(k.Of.Index + from)
	if k.Want != nil {
		w := c.Arg(k.Want.Index + from)
		at.Want = &w
	}
	return at.Roles()
}

func entries() []c.Entry {
	assert := []model.LabelKind{model.LabelAssert}
	var out []c.Entry
	for _, set := range []struct {
		pkg   string
		funcs []string
		meths []string
	}{{assertPkg, assertFuncs, assertMethods}, {requirePkg, requireFuncs, requireMethods}} {
		for _, f := range set.funcs {
			out = append(out, c.Rule(c.Fn(set.pkg, f), c.Entry{Labels: assert, Roles: claimed(f, 1)}))
		}
		for _, m := range set.meths {
			out = append(out, c.Rule(c.M(set.pkg, "Assertions", m), c.Entry{Labels: assert, Roles: claimed(m, 0)}))
		}
	}
	for _, m := range []string{"On", "Called", "MethodCalled"} {
		out = append(out, c.Rule(c.M(mockPkg, "Mock", m), c.Entry{Labels: []model.LabelKind{model.LabelTestDouble}}))
	}
	// Return is a method of the *Call On returns, not of Mock
	out = append(out, c.Rule(c.M(mockPkg, "Call", "Return"), c.Entry{Labels: []model.LabelKind{model.LabelTestDouble}}))
	for _, m := range []string{"AssertExpectations", "AssertNumberOfCalls", "AssertCalled", "AssertNotCalled"} {
		out = append(out, c.Rule(c.M(mockPkg, "Mock", m), c.Entry{Labels: assert}))
	}
	a0, a1 := c.Arg(0), c.Arg(1)
	out = append(out,
		// suite.Run(t, s) runs the Test methods of s's type under t.
		c.Rule(c.Fn(suitePkg, "Run"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Handler: &a1, Entry: model.EntryTest,
			Methods: &c.MethodFilter{Form: c.MethodsPrefix, Prefix: "Test"}}}}),
		c.Rule(c.M(suitePkg, "Suite", "Run"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Path: &a0, Handler: &a1, Entry: model.EntryTest}}}),
	)
	return out
}
