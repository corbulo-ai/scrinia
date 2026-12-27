// Declarations of github.com/stretchr/testify/assert at v1.11.1 (declarations only, no body).

package assert

import (
	p1 "net/http"
	p2 "net/url"
	p0 "time"
)

var AnError error

type Assertions struct{ t TestingT }

func (*Assertions) Condition(comp Comparison, msgAndArgs ...interface{}) bool
func (*Assertions) Conditionf(comp Comparison, msg string, args ...interface{}) bool
func (*Assertions) Contains(s interface{}, contains interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) Containsf(s interface{}, contains interface{}, msg string, args ...interface{}) bool
func (*Assertions) DirExists(path string, msgAndArgs ...interface{}) bool
func (*Assertions) DirExistsf(path string, msg string, args ...interface{}) bool
func (*Assertions) ElementsMatch(listA interface{}, listB interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) ElementsMatchf(listA interface{}, listB interface{}, msg string, args ...interface{}) bool
func (*Assertions) Empty(object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) Emptyf(object interface{}, msg string, args ...interface{}) bool
func (*Assertions) Equal(expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) EqualError(theError error, errString string, msgAndArgs ...interface{}) bool
func (*Assertions) EqualErrorf(theError error, errString string, msg string, args ...interface{}) bool
func (*Assertions) EqualExportedValues(expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) EqualExportedValuesf(expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func (*Assertions) EqualValues(expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) EqualValuesf(expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func (*Assertions) Equalf(expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func (*Assertions) Error(err error, msgAndArgs ...interface{}) bool
func (*Assertions) ErrorAs(err error, target interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) ErrorAsf(err error, target interface{}, msg string, args ...interface{}) bool
func (*Assertions) ErrorContains(theError error, contains string, msgAndArgs ...interface{}) bool
func (*Assertions) ErrorContainsf(theError error, contains string, msg string, args ...interface{}) bool
func (*Assertions) ErrorIs(err error, target error, msgAndArgs ...interface{}) bool
func (*Assertions) ErrorIsf(err error, target error, msg string, args ...interface{}) bool
func (*Assertions) Errorf(err error, msg string, args ...interface{}) bool
func (*Assertions) Eventually(condition func() bool, waitFor p0.Duration, tick p0.Duration, msgAndArgs ...interface{}) bool
func (*Assertions) EventuallyWithT(condition func(collect *CollectT), waitFor p0.Duration, tick p0.Duration, msgAndArgs ...interface{}) bool
func (*Assertions) EventuallyWithTf(condition func(collect *CollectT), waitFor p0.Duration, tick p0.Duration, msg string, args ...interface{}) bool
func (*Assertions) Eventuallyf(condition func() bool, waitFor p0.Duration, tick p0.Duration, msg string, args ...interface{}) bool
func (*Assertions) Exactly(expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) Exactlyf(expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func (*Assertions) Fail(failureMessage string, msgAndArgs ...interface{}) bool
func (*Assertions) FailNow(failureMessage string, msgAndArgs ...interface{}) bool
func (*Assertions) FailNowf(failureMessage string, msg string, args ...interface{}) bool
func (*Assertions) Failf(failureMessage string, msg string, args ...interface{}) bool
func (*Assertions) False(value bool, msgAndArgs ...interface{}) bool
func (*Assertions) Falsef(value bool, msg string, args ...interface{}) bool
func (*Assertions) FileExists(path string, msgAndArgs ...interface{}) bool
func (*Assertions) FileExistsf(path string, msg string, args ...interface{}) bool
func (*Assertions) Greater(e1 interface{}, e2 interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) GreaterOrEqual(e1 interface{}, e2 interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) GreaterOrEqualf(e1 interface{}, e2 interface{}, msg string, args ...interface{}) bool
func (*Assertions) Greaterf(e1 interface{}, e2 interface{}, msg string, args ...interface{}) bool
func (*Assertions) HTTPBodyContains(handler p1.HandlerFunc, method string, url string, values p2.Values, str interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) HTTPBodyContainsf(handler p1.HandlerFunc, method string, url string, values p2.Values, str interface{}, msg string, args ...interface{}) bool
func (*Assertions) HTTPBodyNotContains(handler p1.HandlerFunc, method string, url string, values p2.Values, str interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) HTTPBodyNotContainsf(handler p1.HandlerFunc, method string, url string, values p2.Values, str interface{}, msg string, args ...interface{}) bool
func (*Assertions) HTTPError(handler p1.HandlerFunc, method string, url string, values p2.Values, msgAndArgs ...interface{}) bool
func (*Assertions) HTTPErrorf(handler p1.HandlerFunc, method string, url string, values p2.Values, msg string, args ...interface{}) bool
func (*Assertions) HTTPRedirect(handler p1.HandlerFunc, method string, url string, values p2.Values, msgAndArgs ...interface{}) bool
func (*Assertions) HTTPRedirectf(handler p1.HandlerFunc, method string, url string, values p2.Values, msg string, args ...interface{}) bool
func (*Assertions) HTTPStatusCode(handler p1.HandlerFunc, method string, url string, values p2.Values, statuscode int, msgAndArgs ...interface{}) bool
func (*Assertions) HTTPStatusCodef(handler p1.HandlerFunc, method string, url string, values p2.Values, statuscode int, msg string, args ...interface{}) bool
func (*Assertions) HTTPSuccess(handler p1.HandlerFunc, method string, url string, values p2.Values, msgAndArgs ...interface{}) bool
func (*Assertions) HTTPSuccessf(handler p1.HandlerFunc, method string, url string, values p2.Values, msg string, args ...interface{}) bool
func (*Assertions) Implements(interfaceObject interface{}, object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) Implementsf(interfaceObject interface{}, object interface{}, msg string, args ...interface{}) bool
func (*Assertions) InDelta(expected interface{}, actual interface{}, delta float64, msgAndArgs ...interface{}) bool
func (*Assertions) InDeltaMapValues(expected interface{}, actual interface{}, delta float64, msgAndArgs ...interface{}) bool
func (*Assertions) InDeltaMapValuesf(expected interface{}, actual interface{}, delta float64, msg string, args ...interface{}) bool
func (*Assertions) InDeltaSlice(expected interface{}, actual interface{}, delta float64, msgAndArgs ...interface{}) bool
func (*Assertions) InDeltaSlicef(expected interface{}, actual interface{}, delta float64, msg string, args ...interface{}) bool
func (*Assertions) InDeltaf(expected interface{}, actual interface{}, delta float64, msg string, args ...interface{}) bool
func (*Assertions) InEpsilon(expected interface{}, actual interface{}, epsilon float64, msgAndArgs ...interface{}) bool
func (*Assertions) InEpsilonSlice(expected interface{}, actual interface{}, epsilon float64, msgAndArgs ...interface{}) bool
func (*Assertions) InEpsilonSlicef(expected interface{}, actual interface{}, epsilon float64, msg string, args ...interface{}) bool
func (*Assertions) InEpsilonf(expected interface{}, actual interface{}, epsilon float64, msg string, args ...interface{}) bool
func (*Assertions) IsDecreasing(object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) IsDecreasingf(object interface{}, msg string, args ...interface{}) bool
func (*Assertions) IsIncreasing(object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) IsIncreasingf(object interface{}, msg string, args ...interface{}) bool
func (*Assertions) IsNonDecreasing(object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) IsNonDecreasingf(object interface{}, msg string, args ...interface{}) bool
func (*Assertions) IsNonIncreasing(object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) IsNonIncreasingf(object interface{}, msg string, args ...interface{}) bool
func (*Assertions) IsNotType(theType interface{}, object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) IsNotTypef(theType interface{}, object interface{}, msg string, args ...interface{}) bool
func (*Assertions) IsType(expectedType interface{}, object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) IsTypef(expectedType interface{}, object interface{}, msg string, args ...interface{}) bool
func (*Assertions) JSONEq(expected string, actual string, msgAndArgs ...interface{}) bool
func (*Assertions) JSONEqf(expected string, actual string, msg string, args ...interface{}) bool
func (*Assertions) Len(object interface{}, length int, msgAndArgs ...interface{}) bool
func (*Assertions) Lenf(object interface{}, length int, msg string, args ...interface{}) bool
func (*Assertions) Less(e1 interface{}, e2 interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) LessOrEqual(e1 interface{}, e2 interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) LessOrEqualf(e1 interface{}, e2 interface{}, msg string, args ...interface{}) bool
func (*Assertions) Lessf(e1 interface{}, e2 interface{}, msg string, args ...interface{}) bool
func (*Assertions) Negative(e interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) Negativef(e interface{}, msg string, args ...interface{}) bool
func (*Assertions) Never(condition func() bool, waitFor p0.Duration, tick p0.Duration, msgAndArgs ...interface{}) bool
func (*Assertions) Neverf(condition func() bool, waitFor p0.Duration, tick p0.Duration, msg string, args ...interface{}) bool
func (*Assertions) Nil(object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) Nilf(object interface{}, msg string, args ...interface{}) bool
func (*Assertions) NoDirExists(path string, msgAndArgs ...interface{}) bool
func (*Assertions) NoDirExistsf(path string, msg string, args ...interface{}) bool
func (*Assertions) NoError(err error, msgAndArgs ...interface{}) bool
func (*Assertions) NoErrorf(err error, msg string, args ...interface{}) bool
func (*Assertions) NoFileExists(path string, msgAndArgs ...interface{}) bool
func (*Assertions) NoFileExistsf(path string, msg string, args ...interface{}) bool
func (*Assertions) NotContains(s interface{}, contains interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotContainsf(s interface{}, contains interface{}, msg string, args ...interface{}) bool
func (*Assertions) NotElementsMatch(listA interface{}, listB interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotElementsMatchf(listA interface{}, listB interface{}, msg string, args ...interface{}) bool
func (*Assertions) NotEmpty(object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotEmptyf(object interface{}, msg string, args ...interface{}) bool
func (*Assertions) NotEqual(expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotEqualValues(expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotEqualValuesf(expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func (*Assertions) NotEqualf(expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func (*Assertions) NotErrorAs(err error, target interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotErrorAsf(err error, target interface{}, msg string, args ...interface{}) bool
func (*Assertions) NotErrorIs(err error, target error, msgAndArgs ...interface{}) bool
func (*Assertions) NotErrorIsf(err error, target error, msg string, args ...interface{}) bool
func (*Assertions) NotImplements(interfaceObject interface{}, object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotImplementsf(interfaceObject interface{}, object interface{}, msg string, args ...interface{}) bool
func (*Assertions) NotNil(object interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotNilf(object interface{}, msg string, args ...interface{}) bool
func (*Assertions) NotPanics(f PanicTestFunc, msgAndArgs ...interface{}) bool
func (*Assertions) NotPanicsf(f PanicTestFunc, msg string, args ...interface{}) bool
func (*Assertions) NotRegexp(rx interface{}, str interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotRegexpf(rx interface{}, str interface{}, msg string, args ...interface{}) bool
func (*Assertions) NotSame(expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotSamef(expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func (*Assertions) NotSubset(list interface{}, subset interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotSubsetf(list interface{}, subset interface{}, msg string, args ...interface{}) bool
func (*Assertions) NotZero(i interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) NotZerof(i interface{}, msg string, args ...interface{}) bool
func (*Assertions) Panics(f PanicTestFunc, msgAndArgs ...interface{}) bool
func (*Assertions) PanicsWithError(errString string, f PanicTestFunc, msgAndArgs ...interface{}) bool
func (*Assertions) PanicsWithErrorf(errString string, f PanicTestFunc, msg string, args ...interface{}) bool
func (*Assertions) PanicsWithValue(expected interface{}, f PanicTestFunc, msgAndArgs ...interface{}) bool
func (*Assertions) PanicsWithValuef(expected interface{}, f PanicTestFunc, msg string, args ...interface{}) bool
func (*Assertions) Panicsf(f PanicTestFunc, msg string, args ...interface{}) bool
func (*Assertions) Positive(e interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) Positivef(e interface{}, msg string, args ...interface{}) bool
func (*Assertions) Regexp(rx interface{}, str interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) Regexpf(rx interface{}, str interface{}, msg string, args ...interface{}) bool
func (*Assertions) Same(expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) Samef(expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func (*Assertions) Subset(list interface{}, subset interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) Subsetf(list interface{}, subset interface{}, msg string, args ...interface{}) bool
func (*Assertions) True(value bool, msgAndArgs ...interface{}) bool
func (*Assertions) Truef(value bool, msg string, args ...interface{}) bool
func (*Assertions) WithinDuration(expected p0.Time, actual p0.Time, delta p0.Duration, msgAndArgs ...interface{}) bool
func (*Assertions) WithinDurationf(expected p0.Time, actual p0.Time, delta p0.Duration, msg string, args ...interface{}) bool
func (*Assertions) WithinRange(actual p0.Time, start p0.Time, end p0.Time, msgAndArgs ...interface{}) bool
func (*Assertions) WithinRangef(actual p0.Time, start p0.Time, end p0.Time, msg string, args ...interface{}) bool
func (*Assertions) YAMLEq(expected string, actual string, msgAndArgs ...interface{}) bool
func (*Assertions) YAMLEqf(expected string, actual string, msg string, args ...interface{}) bool
func (*Assertions) Zero(i interface{}, msgAndArgs ...interface{}) bool
func (*Assertions) Zerof(i interface{}, msg string, args ...interface{}) bool

type BoolAssertionFunc func(TestingT, bool, ...interface{}) bool

func CallerInfo() []string

type CollectT struct{ errors []error }

func (CollectT) Helper()
func (*CollectT) Errorf(format string, args ...interface{})
func (*CollectT) FailNow()
func (*CollectT) Reset()
func (*CollectT) Copy(TestingT)
func (*CollectT) fail()
func (*CollectT) failed() bool

type CompareType = compareResult
type Comparison func() (success bool)
type ComparisonAssertionFunc func(TestingT, interface{}, interface{}, ...interface{}) bool

func Condition(t TestingT, comp Comparison, msgAndArgs ...interface{}) bool
func Conditionf(t TestingT, comp Comparison, msg string, args ...interface{}) bool
func Contains(t TestingT, s interface{}, contains interface{}, msgAndArgs ...interface{}) bool
func Containsf(t TestingT, s interface{}, contains interface{}, msg string, args ...interface{}) bool
func DirExists(t TestingT, path string, msgAndArgs ...interface{}) bool
func DirExistsf(t TestingT, path string, msg string, args ...interface{}) bool
func ElementsMatch(t TestingT, listA interface{}, listB interface{}, msgAndArgs ...interface{}) (ok bool)
func ElementsMatchf(t TestingT, listA interface{}, listB interface{}, msg string, args ...interface{}) bool
func Empty(t TestingT, object interface{}, msgAndArgs ...interface{}) bool
func Emptyf(t TestingT, object interface{}, msg string, args ...interface{}) bool
func Equal(t TestingT, expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func EqualError(t TestingT, theError error, errString string, msgAndArgs ...interface{}) bool
func EqualErrorf(t TestingT, theError error, errString string, msg string, args ...interface{}) bool
func EqualExportedValues(t TestingT, expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func EqualExportedValuesf(t TestingT, expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func EqualValues(t TestingT, expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func EqualValuesf(t TestingT, expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func Equalf(t TestingT, expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func Error(t TestingT, err error, msgAndArgs ...interface{}) bool
func ErrorAs(t TestingT, err error, target interface{}, msgAndArgs ...interface{}) bool
func ErrorAsf(t TestingT, err error, target interface{}, msg string, args ...interface{}) bool

type ErrorAssertionFunc func(TestingT, error, ...interface{}) bool

func ErrorContains(t TestingT, theError error, contains string, msgAndArgs ...interface{}) bool
func ErrorContainsf(t TestingT, theError error, contains string, msg string, args ...interface{}) bool
func ErrorIs(t TestingT, err error, target error, msgAndArgs ...interface{}) bool
func ErrorIsf(t TestingT, err error, target error, msg string, args ...interface{}) bool
func Errorf(t TestingT, err error, msg string, args ...interface{}) bool
func Eventually(t TestingT, condition func() bool, waitFor p0.Duration, tick p0.Duration, msgAndArgs ...interface{}) bool
func EventuallyWithT(t TestingT, condition func(collect *CollectT), waitFor p0.Duration, tick p0.Duration, msgAndArgs ...interface{}) bool
func EventuallyWithTf(t TestingT, condition func(collect *CollectT), waitFor p0.Duration, tick p0.Duration, msg string, args ...interface{}) bool
func Eventuallyf(t TestingT, condition func() bool, waitFor p0.Duration, tick p0.Duration, msg string, args ...interface{}) bool
func Exactly(t TestingT, expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func Exactlyf(t TestingT, expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func Fail(t TestingT, failureMessage string, msgAndArgs ...interface{}) bool
func FailNow(t TestingT, failureMessage string, msgAndArgs ...interface{}) bool
func FailNowf(t TestingT, failureMessage string, msg string, args ...interface{}) bool
func Failf(t TestingT, failureMessage string, msg string, args ...interface{}) bool
func False(t TestingT, value bool, msgAndArgs ...interface{}) bool
func Falsef(t TestingT, value bool, msg string, args ...interface{}) bool
func FileExists(t TestingT, path string, msgAndArgs ...interface{}) bool
func FileExistsf(t TestingT, path string, msg string, args ...interface{}) bool
func Greater(t TestingT, e1 interface{}, e2 interface{}, msgAndArgs ...interface{}) bool
func GreaterOrEqual(t TestingT, e1 interface{}, e2 interface{}, msgAndArgs ...interface{}) bool
func GreaterOrEqualf(t TestingT, e1 interface{}, e2 interface{}, msg string, args ...interface{}) bool
func Greaterf(t TestingT, e1 interface{}, e2 interface{}, msg string, args ...interface{}) bool
func HTTPBody(handler p1.HandlerFunc, method string, url string, values p2.Values) string
func HTTPBodyContains(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, str interface{}, msgAndArgs ...interface{}) bool
func HTTPBodyContainsf(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, str interface{}, msg string, args ...interface{}) bool
func HTTPBodyNotContains(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, str interface{}, msgAndArgs ...interface{}) bool
func HTTPBodyNotContainsf(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, str interface{}, msg string, args ...interface{}) bool
func HTTPError(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, msgAndArgs ...interface{}) bool
func HTTPErrorf(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, msg string, args ...interface{}) bool
func HTTPRedirect(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, msgAndArgs ...interface{}) bool
func HTTPRedirectf(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, msg string, args ...interface{}) bool
func HTTPStatusCode(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, statuscode int, msgAndArgs ...interface{}) bool
func HTTPStatusCodef(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, statuscode int, msg string, args ...interface{}) bool
func HTTPSuccess(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, msgAndArgs ...interface{}) bool
func HTTPSuccessf(t TestingT, handler p1.HandlerFunc, method string, url string, values p2.Values, msg string, args ...interface{}) bool
func Implements(t TestingT, interfaceObject interface{}, object interface{}, msgAndArgs ...interface{}) bool
func Implementsf(t TestingT, interfaceObject interface{}, object interface{}, msg string, args ...interface{}) bool
func InDelta(t TestingT, expected interface{}, actual interface{}, delta float64, msgAndArgs ...interface{}) bool
func InDeltaMapValues(t TestingT, expected interface{}, actual interface{}, delta float64, msgAndArgs ...interface{}) bool
func InDeltaMapValuesf(t TestingT, expected interface{}, actual interface{}, delta float64, msg string, args ...interface{}) bool
func InDeltaSlice(t TestingT, expected interface{}, actual interface{}, delta float64, msgAndArgs ...interface{}) bool
func InDeltaSlicef(t TestingT, expected interface{}, actual interface{}, delta float64, msg string, args ...interface{}) bool
func InDeltaf(t TestingT, expected interface{}, actual interface{}, delta float64, msg string, args ...interface{}) bool
func InEpsilon(t TestingT, expected interface{}, actual interface{}, epsilon float64, msgAndArgs ...interface{}) bool
func InEpsilonSlice(t TestingT, expected interface{}, actual interface{}, epsilon float64, msgAndArgs ...interface{}) bool
func InEpsilonSlicef(t TestingT, expected interface{}, actual interface{}, epsilon float64, msg string, args ...interface{}) bool
func InEpsilonf(t TestingT, expected interface{}, actual interface{}, epsilon float64, msg string, args ...interface{}) bool
func IsDecreasing(t TestingT, object interface{}, msgAndArgs ...interface{}) bool
func IsDecreasingf(t TestingT, object interface{}, msg string, args ...interface{}) bool
func IsIncreasing(t TestingT, object interface{}, msgAndArgs ...interface{}) bool
func IsIncreasingf(t TestingT, object interface{}, msg string, args ...interface{}) bool
func IsNonDecreasing(t TestingT, object interface{}, msgAndArgs ...interface{}) bool
func IsNonDecreasingf(t TestingT, object interface{}, msg string, args ...interface{}) bool
func IsNonIncreasing(t TestingT, object interface{}, msgAndArgs ...interface{}) bool
func IsNonIncreasingf(t TestingT, object interface{}, msg string, args ...interface{}) bool
func IsNotType(t TestingT, theType interface{}, object interface{}, msgAndArgs ...interface{}) bool
func IsNotTypef(t TestingT, theType interface{}, object interface{}, msg string, args ...interface{}) bool
func IsType(t TestingT, expectedType interface{}, object interface{}, msgAndArgs ...interface{}) bool
func IsTypef(t TestingT, expectedType interface{}, object interface{}, msg string, args ...interface{}) bool
func JSONEq(t TestingT, expected string, actual string, msgAndArgs ...interface{}) bool
func JSONEqf(t TestingT, expected string, actual string, msg string, args ...interface{}) bool
func Len(t TestingT, object interface{}, length int, msgAndArgs ...interface{}) bool
func Lenf(t TestingT, object interface{}, length int, msg string, args ...interface{}) bool
func Less(t TestingT, e1 interface{}, e2 interface{}, msgAndArgs ...interface{}) bool
func LessOrEqual(t TestingT, e1 interface{}, e2 interface{}, msgAndArgs ...interface{}) bool
func LessOrEqualf(t TestingT, e1 interface{}, e2 interface{}, msg string, args ...interface{}) bool
func Lessf(t TestingT, e1 interface{}, e2 interface{}, msg string, args ...interface{}) bool
func Negative(t TestingT, e interface{}, msgAndArgs ...interface{}) bool
func Negativef(t TestingT, e interface{}, msg string, args ...interface{}) bool
func Never(t TestingT, condition func() bool, waitFor p0.Duration, tick p0.Duration, msgAndArgs ...interface{}) bool
func Neverf(t TestingT, condition func() bool, waitFor p0.Duration, tick p0.Duration, msg string, args ...interface{}) bool
func New(t TestingT) *Assertions
func Nil(t TestingT, object interface{}, msgAndArgs ...interface{}) bool
func Nilf(t TestingT, object interface{}, msg string, args ...interface{}) bool
func NoDirExists(t TestingT, path string, msgAndArgs ...interface{}) bool
func NoDirExistsf(t TestingT, path string, msg string, args ...interface{}) bool
func NoError(t TestingT, err error, msgAndArgs ...interface{}) bool
func NoErrorf(t TestingT, err error, msg string, args ...interface{}) bool
func NoFileExists(t TestingT, path string, msgAndArgs ...interface{}) bool
func NoFileExistsf(t TestingT, path string, msg string, args ...interface{}) bool
func NotContains(t TestingT, s interface{}, contains interface{}, msgAndArgs ...interface{}) bool
func NotContainsf(t TestingT, s interface{}, contains interface{}, msg string, args ...interface{}) bool
func NotElementsMatch(t TestingT, listA interface{}, listB interface{}, msgAndArgs ...interface{}) (ok bool)
func NotElementsMatchf(t TestingT, listA interface{}, listB interface{}, msg string, args ...interface{}) bool
func NotEmpty(t TestingT, object interface{}, msgAndArgs ...interface{}) bool
func NotEmptyf(t TestingT, object interface{}, msg string, args ...interface{}) bool
func NotEqual(t TestingT, expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func NotEqualValues(t TestingT, expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func NotEqualValuesf(t TestingT, expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func NotEqualf(t TestingT, expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func NotErrorAs(t TestingT, err error, target interface{}, msgAndArgs ...interface{}) bool
func NotErrorAsf(t TestingT, err error, target interface{}, msg string, args ...interface{}) bool
func NotErrorIs(t TestingT, err error, target error, msgAndArgs ...interface{}) bool
func NotErrorIsf(t TestingT, err error, target error, msg string, args ...interface{}) bool
func NotImplements(t TestingT, interfaceObject interface{}, object interface{}, msgAndArgs ...interface{}) bool
func NotImplementsf(t TestingT, interfaceObject interface{}, object interface{}, msg string, args ...interface{}) bool
func NotNil(t TestingT, object interface{}, msgAndArgs ...interface{}) bool
func NotNilf(t TestingT, object interface{}, msg string, args ...interface{}) bool
func NotPanics(t TestingT, f PanicTestFunc, msgAndArgs ...interface{}) bool
func NotPanicsf(t TestingT, f PanicTestFunc, msg string, args ...interface{}) bool
func NotRegexp(t TestingT, rx interface{}, str interface{}, msgAndArgs ...interface{}) bool
func NotRegexpf(t TestingT, rx interface{}, str interface{}, msg string, args ...interface{}) bool
func NotSame(t TestingT, expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func NotSamef(t TestingT, expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func NotSubset(t TestingT, list interface{}, subset interface{}, msgAndArgs ...interface{}) (ok bool)
func NotSubsetf(t TestingT, list interface{}, subset interface{}, msg string, args ...interface{}) bool
func NotZero(t TestingT, i interface{}, msgAndArgs ...interface{}) bool
func NotZerof(t TestingT, i interface{}, msg string, args ...interface{}) bool
func ObjectsAreEqual(expected interface{}, actual interface{}) bool
func ObjectsAreEqualValues(expected interface{}, actual interface{}) bool
func ObjectsExportedFieldsAreEqual(expected interface{}, actual interface{}) bool

type PanicAssertionFunc = func(t TestingT, f PanicTestFunc, msgAndArgs ...interface{}) bool
type PanicTestFunc func()

func Panics(t TestingT, f PanicTestFunc, msgAndArgs ...interface{}) bool
func PanicsWithError(t TestingT, errString string, f PanicTestFunc, msgAndArgs ...interface{}) bool
func PanicsWithErrorf(t TestingT, errString string, f PanicTestFunc, msg string, args ...interface{}) bool
func PanicsWithValue(t TestingT, expected interface{}, f PanicTestFunc, msgAndArgs ...interface{}) bool
func PanicsWithValuef(t TestingT, expected interface{}, f PanicTestFunc, msg string, args ...interface{}) bool
func Panicsf(t TestingT, f PanicTestFunc, msg string, args ...interface{}) bool
func Positive(t TestingT, e interface{}, msgAndArgs ...interface{}) bool
func Positivef(t TestingT, e interface{}, msg string, args ...interface{}) bool
func Regexp(t TestingT, rx interface{}, str interface{}, msgAndArgs ...interface{}) bool
func Regexpf(t TestingT, rx interface{}, str interface{}, msg string, args ...interface{}) bool
func Same(t TestingT, expected interface{}, actual interface{}, msgAndArgs ...interface{}) bool
func Samef(t TestingT, expected interface{}, actual interface{}, msg string, args ...interface{}) bool
func Subset(t TestingT, list interface{}, subset interface{}, msgAndArgs ...interface{}) (ok bool)
func Subsetf(t TestingT, list interface{}, subset interface{}, msg string, args ...interface{}) bool

type TestingT interface {
	Errorf(format string, args ...interface{})
}

func True(t TestingT, value bool, msgAndArgs ...interface{}) bool
func Truef(t TestingT, value bool, msg string, args ...interface{}) bool

type ValueAssertionFunc func(TestingT, interface{}, ...interface{}) bool

func WithinDuration(t TestingT, expected p0.Time, actual p0.Time, delta p0.Duration, msgAndArgs ...interface{}) bool
func WithinDurationf(t TestingT, expected p0.Time, actual p0.Time, delta p0.Duration, msg string, args ...interface{}) bool
func WithinRange(t TestingT, actual p0.Time, start p0.Time, end p0.Time, msgAndArgs ...interface{}) bool
func WithinRangef(t TestingT, actual p0.Time, start p0.Time, end p0.Time, msg string, args ...interface{}) bool
func YAMLEq(t TestingT, expected string, actual string, msgAndArgs ...interface{}) bool
func YAMLEqf(t TestingT, expected string, actual string, msg string, args ...interface{}) bool
func Zero(t TestingT, i interface{}, msgAndArgs ...interface{}) bool
func Zerof(t TestingT, i interface{}, msg string, args ...interface{}) bool

type compareResult int
