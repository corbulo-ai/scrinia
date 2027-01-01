package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestThen_sameLock: whether the lock that a row takes is taken again before it is given back, told by the field that holds the lock: also
// in a callee, which `same: Subject` does not see. A lock of which it is not known which it is decides nothing.
func TestThen_sameLock(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package main

import "sync"

type S struct {
	mu, other sync.Mutex
	many      map[string]*sync.Mutex
}

func (s *S) size() { s.mu.Lock(); s.mu.Unlock() }

func (s *S) Again() { s.mu.Lock(); s.size(); s.mu.Unlock() }
func (s *S) After() { s.mu.Lock(); s.mu.Unlock(); s.size() }
func (s *S) Other() { s.mu.Lock(); s.other.Lock() }
func (s *S) Unknown() { s.mu.Lock(); s.many["x"].Lock() }

func main() { s := &S{}; s.Again(); s.After(); s.Other(); s.Unknown() }
`})
	const claim = `then(effect: [LockAcquire], same: Lock, claim: SomePath, before: {effect: [LockRelease], same: Subject}, assume: [OutsideReturns])`
	var got struct {
		Ops struct {
			Then []struct {
				Key  string
				Rows []struct{ Name, Place string }
			}
		}
	}
	askGQL(t.Context(), t, rd, newSession(t), `{ ops(effect: [LockAcquire], op: [Call]) { `+claim+` { key rows(first: 20) { name place } } } }`, &got)
	keys := map[string][]string{}
	for _, g := range got.Ops.Then {
		for _, r := range g.Rows {
			keys[g.Key] = append(keys[g.Key], r.Name)
		}
	}
	for key, want := range map[string][]string{"Holds": {"Again"}, "Refuted": {"size", "After", "Other", "Other"}, "Unresolved": {"Unknown"}, "absent": {"Unknown"}} {
		for i, n := range want {
			want[i] = "example.com/m.S." + n
		}
		require.ElementsMatch(t, want, keys[key], key)
	}

	for doc, says := range map[string]string{
		`{ ops(effect: [LockAcquire], op: [Call], owner: "S.Unknown") { rows { ` + claim + ` { result } } } }`:                     "takes or gives back no lock whose field or variable is known",
		`{ ops(effect: [LockAcquire], op: [Call]) { rows { then(callee: ["S.size"], same: Lock, claim: SomePath) { result } } } }`: "same: Lock is about a lock taken or given back",
	} {
		out, err := gql.Run(t.Context(), gql.Config{Reader: rd, Session: newSession(t)}, doc, gql.JSON)
		require.NoError(t, err)
		require.Contains(t, out, says)
	}
}
