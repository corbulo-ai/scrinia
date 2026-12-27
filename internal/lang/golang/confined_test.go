package golang

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A variable whose address goes only to the receivers of its own type's methods that yield nothing is Confined
// (model.LocalConfined): nothing of its function hands its storage on. Each other way the storage leaves (an
// explicit address passed on, a copy of its value, a closure's capture, a method whose result is used, a method
// value) leaves the flag unset. Shadowed variables of one name are two slots, each judged alone.
func TestConfinedLocals(t *testing.T) {
	tr := translateAll(t, map[string]string{
		"go.mod": "module p\n\ngo 1.25\n",
		"p.go": `package p

import "sync"

func use(*sync.Mutex) {}

func Own(skip bool) {
	var mu sync.Mutex
	mu.Lock()
	if skip {
		return
	}
	mu.Unlock()
}

func Passed() {
	var mu sync.Mutex
	mu.Lock()
	use(&mu)
}

func Copied() sync.Mutex {
	var mu sync.Mutex
	mu.Lock()
	return mu
}

func Captured() func() {
	var mu sync.Mutex
	mu.Lock()
	return func() { mu.Unlock() }
}

func Result() bool {
	var mu sync.Mutex
	return mu.TryLock()
}

func MethodValue() func() {
	var mu sync.Mutex
	return mu.Lock
}

func Shadowed(b bool) {
	var mu sync.Mutex
	mu.Lock()
	if b {
		var mu sync.Mutex
		use(&mu)
	}
	mu.Unlock()
}
`,
	})
	require.Contains(t, printedBody(t, tr, "Own"), "L1 mu sync.Mutex var [AddressTaken Confined]")
	for _, f := range []string{"Passed", "Copied", "Captured", "Result", "MethodValue"} {
		require.NotContains(t, printedBody(t, tr, f), "Confined", f)
	}
	sh := printedBody(t, tr, "Shadowed")
	require.Contains(t, sh, "L1 mu sync.Mutex var [AddressTaken Confined] · L2 mu sync.Mutex var [AddressTaken]", sh)
}
