package shape

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Case is a test or suite registration: the test body, the last function argument (test(name, fn, timeout),
// test(name, options, fn)), is an entry the runner calls later (EntryTest), registered under the name at argument
// 0 (W8); the runner passes it a context it makes. A call with no function argument registers nothing
// (test.skip(condition, reason) inside a test).
func Case(n uint8) *S {
	fn := c.LastFunc()
	return Sig(n).Void().Calls(c.Callback{Function: fn, When: c.WhenLater, Params: []c.Passed{c.Made()}}).
		Wire(c.Wiring{Kind: c.WireRegister, Path: P(A0), Handler: &fn, Entry: model.EntryTest, If: c.Arity(fn, c.FormPassed)})
}

// Suite is a suite registration (describe(name, fn), describe(name, options, fn)): the runner calls the factory, the
// last function argument, once while it collects the file's tests, so the tests it registers are the entries; the
// factory itself is no test (no entry).
func Suite(n uint8) *S {
	return Sig(n).Void().Calls(c.Callback{Function: c.LastFunc(), When: c.WhenLater})
}

// Hook is a setup or teardown registration (label l): the body, the last function argument (hook(fn, timeout),
// hook(title, fn)), is an entry the runner calls before or after tests (once per test for the each-hooks).
func Hook(l model.LabelKind) *S {
	fn := c.LastFunc()
	return Sig(2).Void().Calls(c.Callback{Function: fn, When: c.WhenRepeated, Params: []c.Passed{c.Made()}}).Label(l).
		Wire(c.Wiring{Kind: c.WireRegister, Handler: &fn, Entry: model.EntryTest})
}

// Assert is an assertion: the test fails (it throws) when it does not hold.
func Assert(n uint8) *S { return Sig(n).Variadic().Label(model.LabelAssert).Throws() }

// ThrowAssert is a matcher asserting that the actual (a function) throws: it calls the actual now, catching what
// it throws (expect(() => f()).toThrow()).
func ThrowAssert() *S {
	actual := Self.At("actual")
	return Assert(1).Calls(c.Callback{Function: actual, When: c.WhenNow}).Role(model.EffectClaimRaises, actual)
}

// claims are what the matchers say of the actual, compared with argument 0 where the claim compares. One not listed says
// nothing the roles can carry (toBeDefined lets null pass, toMatchObject compares some members), and is an assertion all
// the same. A matcher read through not claims the opposite: the call's receiver says so, no rule can.
var claims = map[string]model.EffectRole{
	"toBe": model.EffectClaimEqual, "toEqual": model.EffectClaimEqual, "toStrictEqual": model.EffectClaimEqual,
	"toBeTruthy": model.EffectClaimTrue, "toBeFalsy": model.EffectClaimFalse,
	"toBeNull": model.EffectClaimAbsent, "toBeUndefined": model.EffectClaimAbsent,
	"toContain": model.EffectClaimContains, "toContainEqual": model.EffectClaimContains, "toHaveLength": model.EffectClaimLength,
	"toBeGreaterThan": model.EffectClaimAbove, "toBeGreaterThanOrEqual": model.EffectClaimAtLeast,
	"toBeLessThan": model.EffectClaimBelow, "toBeLessThanOrEqual": model.EffectClaimAtMost,
}

// Matcher is the matcher name of an assertion object (Expect): an assertion, with what it claims of the actual.
func Matcher(name string) *S {
	r, ok := claims[name]
	if !ok {
		return Assert(1)
	}
	x := Assert(1).Role(r, Self.At("actual"))
	if r == model.EffectClaimTrue || r == model.EffectClaimFalse || r == model.EffectClaimAbsent {
		return x
	}
	return x.Role(model.EffectExpected, A0)
}

// Expect is expect(actual): the assertion object over argument 0 its matchers test.
func Expect() *S { return Sig(2).Fresh().Into(R0.At("actual"), A0).Label(model.LabelAssert) }

// MockModule is vi.mock or jest.mock (path, factory): it replaces the module at argument 0 for its importers with
// the result of the factory at argument 1, which the runner calls later when the module is first imported. The
// exports importers get have no endpoint here, so the contract is Open; the result is what the member returns
// (vi.mock: undefined; jest.mock: the jest object, Alias).
func MockModule(n uint8) *S {
	return Sig(n).Void().Calls(c.Callback{Function: A1, When: c.WhenLater, If: c.Arity(A1, c.FormFunction)}).
		Label(model.LabelTestDouble).Open()
}

// Spy replaces the member named by argument 1 of the object at argument 0 with a fresh spy (a write to A0's
// members) that calls the original; that call is the spy's own contract, so the contract is Open.
func Spy(n uint8) *S { return Sig(n).Fresh().Clears(A0.Elem()).Label(model.LabelTestDouble).Open() }

// GlobalStub replaces a global (a global binding, process.env, the timer functions) that no endpoint names and
// returns the receiver (the vi or jest object): Open.
func GlobalStub(n uint8) *S { return Sig(n).Alias(Self).Label(model.LabelTestDouble).Open() }

// MockFn makes a mock function (vi.fn(impl), jest.fn(impl)): calling the mock calls the implementation at
// argument 0 with the mock's own arguments and returns its result. That is a contract of the result function,
// which a summary cannot state (the arguments come from the mock's callers), so the contract is Open.
func MockFn() *S {
	return Sig(1).Fresh().Label(model.LabelTestDouble).
		Calls(c.Callback{Function: A0, When: c.WhenRepeated, If: c.Arity(A0, c.FormFunction)}).Open()
}

// Matchers are the assertion methods of an expect(...) object: the Jest-compatible set Jest, Vitest and
// Playwright's expect share, except ThrowMatchers. resolves and rejects are properties (getters), never calls, so
// no call rule keys them; that they await the actual is open (a member read states no callback).
var Matchers = []string{"toBe", "toEqual", "toStrictEqual", "toBeTruthy", "toBeFalsy", "toBeNull", "toBeUndefined",
	"toBeDefined", "toBeNaN", "toContain", "toContainEqual", "toHaveLength", "toHaveProperty", "toMatch", "toMatchObject",
	"toBeGreaterThan", "toBeGreaterThanOrEqual", "toBeLessThan", "toBeLessThanOrEqual",
	"toBeCloseTo", "toBeInstanceOf", "toHaveBeenCalled", "toHaveBeenCalledTimes", "toHaveBeenCalledWith",
	"toHaveBeenLastCalledWith", "toHaveBeenNthCalledWith", "toHaveReturned", "toHaveReturnedWith", "toMatchSnapshot",
	"toMatchInlineSnapshot"}

// ThrowMatchers are the matchers that call the actual (ThrowAssert).
var ThrowMatchers = []string{"toThrow", "toThrowError"}
