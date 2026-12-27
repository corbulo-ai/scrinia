// Declarations of github.com/stretchr/testify/mock at v1.11.1 (declarations only, no body).

package mock

import (
	p2 "github.com/stretchr/objx"
	p1 "reflect"
	p3 "sync"
	p0 "time"
)

const Anything = "mock.Anything"

func AnythingOfType(t string) AnythingOfTypeArgument

type AnythingOfTypeArgument = anythingOfTypeArgument
type Arguments []interface{}

func (Arguments) Get(index int) interface{}
func (Arguments) Is(objects ...interface{}) bool
func (Arguments) Diff(objects []interface{}) (string, int)
func (Arguments) Assert(t TestingT, objects ...interface{}) bool
func (Arguments) String(indexOrNil ...int) string
func (Arguments) Int(index int) int
func (Arguments) Error(index int) error
func (Arguments) Bool(index int) bool
func AssertExpectationsForObjects(t TestingT, testObjects ...interface{}) bool

type Call struct {
	Parent          *Mock
	Method          string
	Arguments       Arguments
	ReturnArguments Arguments
	callerInfo      []string
	Repeatability   int
	totalCalls      int
	optional        bool
	WaitFor         <-chan p0.Time
	waitTime        p0.Duration
	RunFn           func(Arguments)
	PanicMsg        *string
	requires        []*Call
}

func (*Call) lock()
func (*Call) unlock()
func (*Call) Return(returnArguments ...interface{}) *Call
func (*Call) Panic(msg string) *Call
func (*Call) Once() *Call
func (*Call) Twice() *Call
func (*Call) Times(i int) *Call
func (*Call) WaitUntil(w <-chan p0.Time) *Call
func (*Call) After(d p0.Duration) *Call
func (*Call) Run(fn func(args Arguments)) *Call
func (*Call) Maybe() *Call
func (*Call) On(methodName string, arguments ...interface{}) *Call
func (*Call) Unset() *Call
func (*Call) NotBefore(calls ...*Call) *Call
func FunctionalOptions(values ...interface{}) *FunctionalOptionsArgument

type FunctionalOptionsArgument struct{ values []interface{} }

func (*FunctionalOptionsArgument) String() string
func InOrder(calls ...*Call)
func IsType(t interface{}) *IsTypeArgument

type IsTypeArgument struct{ t p1.Type }

func MatchedBy(fn interface{}) argumentMatcher

type Mock struct {
	ExpectedCalls []*Call
	Calls         []Call
	test          TestingT
	testData      p2.Map
	mutex         p3.Mutex
}

func (*Mock) String() string
func (*Mock) TestData() p2.Map
func (*Mock) Test(t TestingT)
func (*Mock) fail(format string, args ...interface{})
func (*Mock) On(methodName string, arguments ...interface{}) *Call
func (*Mock) findExpectedCall(method string, arguments ...interface{}) (int, *Call)
func (*Mock) findClosestCall(method string, arguments ...interface{}) (*Call, string)
func (*Mock) Called(arguments ...interface{}) Arguments
func (*Mock) MethodCalled(methodName string, arguments ...interface{}) Arguments
func (*Mock) AssertExpectations(t TestingT) bool
func (*Mock) checkExpectation(call *Call) (bool, string)
func (*Mock) AssertNumberOfCalls(t TestingT, methodName string, expectedCalls int) bool
func (*Mock) AssertCalled(t TestingT, methodName string, arguments ...interface{}) bool
func (*Mock) AssertNotCalled(t TestingT, methodName string, arguments ...interface{}) bool
func (*Mock) IsMethodCallable(t TestingT, methodName string, arguments ...interface{}) bool
func (*Mock) methodWasCalled(methodName string, expected []interface{}) bool
func (*Mock) expectedCalls() []*Call
func (*Mock) calls() []Call

type TestingT interface {
	Errorf(format string, args ...interface{})
	FailNow()
	Logf(format string, args ...interface{})
}
type anythingOfTypeArgument string
type argumentMatcher struct{ fn p1.Value }

func (argumentMatcher) Matches(argument interface{}) bool
func (argumentMatcher) String() string
