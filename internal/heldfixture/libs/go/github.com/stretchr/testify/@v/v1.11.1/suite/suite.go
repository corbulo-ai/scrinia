// Declarations of github.com/stretchr/testify/suite at v1.11.1 (declarations only, no body).

package suite

import (
	p1 "github.com/stretchr/testify/assert"
	p3 "github.com/stretchr/testify/require"
	p2 "sync"
	p0 "testing"
	p4 "time"
)

type AfterTest interface {
	AfterTest(suiteName string, testName string)
}
type BeforeTest interface {
	BeforeTest(suiteName string, testName string)
}

func Run(t *p0.T, suite TestingSuite)

type SetupAllSuite interface{ SetupSuite() }
type SetupSubTest interface{ SetupSubTest() }
type SetupTestSuite interface{ SetupTest() }
type Suite struct {
	*p1.Assertions
	mu      p2.RWMutex
	require *p3.Assertions
	t       *p0.T
	s       TestingSuite
}

func (*Suite) T() *p0.T
func (*Suite) SetT(t *p0.T)
func (*Suite) SetS(s TestingSuite)
func (*Suite) Require() *p3.Assertions
func (*Suite) Assert() *p1.Assertions
func (*Suite) Run(name string, subtest func()) bool

type SuiteInformation struct {
	Start     p4.Time
	End       p4.Time
	TestStats map[string]*TestInformation
}

func (*SuiteInformation) start(testName string)
func (*SuiteInformation) end(testName string, passed bool)
func (*SuiteInformation) Passed() bool

type TearDownAllSuite interface{ TearDownSuite() }
type TearDownSubTest interface{ TearDownSubTest() }
type TearDownTestSuite interface{ TearDownTest() }
type TestInformation struct {
	TestName string
	Start    p4.Time
	End      p4.Time
	Passed   bool
}
type TestingSuite interface {
	SetS(suite TestingSuite)
	SetT(*p0.T)
	T() *p0.T
}
type WithStats interface {
	HandleStats(suiteName string, stats *SuiteInformation)
}
