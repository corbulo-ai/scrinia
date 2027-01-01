package main

import (
	"slices"
	"testing"

	codemodel "github.com/corbulo-ai/scrinia/verification/model"
)

// A function that gives a lock back for a while and takes it again by a deferred call has a model. The deferred call stands at each way out of
// the function, and also where the program would end inside it: nothing ends it here, so nothing is asked there.
func TestModel_lockTakenByADeferredCall(t *testing.T) {
	t.Parallel()
	h := hold(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import "sync"

type server struct {
	mu sync.Mutex
	n  int
}

func (s *server) Add(f func() int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n += s.outside(f)
}

func (s *server) outside(f func() int) int {
	s.mu.Unlock()
	defer s.mu.Lock()
	return f()
}
`})
	m, _ := modelsIn(t, h, 1, "lock m.go:6")
	if len(m.Failed) != 0 || len(m.Models) == 0 {
		t.Fatalf("%d models, failed %v", len(m.Models), m.Failed)
	}
	for _, is := range m.Models {
		at := map[string]int{}
		for _, c := range is.Checks {
			if c.Form == codemodel.CheckWaits {
				st := is.Procedures[c.At[0].Procedure].Blocks[c.At[0].Block].Steps[c.At[0].Step]
				at[st.Of.Place]++
			}
		}
		if len(at) > 0 && (at["m.go:11"] == 0 || at["m.go:18"] == 0) {
			t.Errorf("asked whether the wait ends at %v, want it at both places that take the lock", at)
		}
	}
	if !slices.ContainsFunc(m.Models, func(is *codemodel.Model) bool {
		return slices.ContainsFunc(is.Checks, func(c codemodel.Check) bool { return c.Form == codemodel.CheckWaits })
	}) {
		t.Error("no model asks whether a wait for the lock ends")
	}
}
