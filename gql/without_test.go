package gql_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestThen_rowsWithoutSubject: calls of a plain function act on no object. Asked for the same object they are a group of their own,
// and the others get their verdicts.
func TestThen_rowsWithoutSubject(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import (
	"os"
	"sync"
)

type S struct{ mu sync.Mutex }

func F(s *S) {
	s.mu.Lock()
	s.mu.Unlock()
	os.Remove("a")
}
`})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, `{
		both: ops(callee: ["os.Remove", "sync.Mutex.Lock"], op: [Call]) { then(callee: ["os.Remove"], claim: SomePath, before: {effect: [LockRelease], same: Subject}) { key count rows { place } } }
		plain: ops(callee: ["os.Remove"]) { then(callee: ["os.Remove"], claim: SomePath, before: {effect: [LockRelease], same: Subject}) { key count } } }`, gql.JSON)
	require.NoError(t, err)
	require.JSONEq(t, `{"data":{"both":{"then":[{"key":"Refuted","count":1,"rows":[{"place":"m.go:11"}]},{"key":"absent","count":1,"rows":[{"place":"m.go:13"}]}]},
		"plain":{"then":[{"key":"absent","count":1}]}}}`, out)
}

// TestOps_without: an operation with an effect that is not wanted is left out.
func TestOps_without(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import "sync"

func F(mu *sync.Mutex, once *sync.Once) {
	mu.Lock()
	mu.Unlock()
}
`})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, `{
		all: ops(effect: [LockAcquire, LockRelease], op: [Call]) { total }
		keeps: ops(effect: [LockAcquire, LockRelease], without: [LockRelease], op: [Call]) { total complete rows { place } }
		inside: functions(named: "F") { rows { ops(effect: [LockAcquire, LockRelease], without: [LockAcquire]) { rows { place } } } } }`, gql.JSON)
	require.NoError(t, err)
	require.JSONEq(t, `{"data":{"all":{"total":2},"keeps":{"total":1,"complete":true,"rows":[{"place":"m.go:6"}]},
		"inside":{"rows":[{"ops":{"rows":[{"place":"m.go:7"}]}}]}}}`, out)
}
