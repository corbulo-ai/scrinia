package memgraph_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestStartFailing_notStored: an operation for which the value it fails on is not stored (here a reference to a function, which fails on nothing) is a gap at its
// place, and the question is answered for the others; asked start by start too, where its place in the order is kept.
func TestStartFailing_notStored(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "main.go": `package main

import "os"

func room(n int) []byte { return make([]byte, n) }

func main() { room(len(os.Args)) }
`})
	ctx := context.Background()
	find := func(op string) query.Node {
		s, err := h.Reader.Run(ctx, query.Written{Text: []byte(`{"ask": "find", "start": {"kinds": ["value"], "when": {"repo": "yes", "ops": ["` + op + `"]}}}`)})
		require.NoError(t, err)
		require.NotEmpty(t, s.Nodes)
		return s.Nodes[0]
	}
	made, without := find("ConstructCollection"), find("FuncRef")
	origins := []byte(`{"ask": "follow", "extends": "library-cut-origins", "startFailing": true}`)

	alone, err := h.Reader.Run(ctx, query.Written{Text: origins, Starts: []string{made.Handle}})
	require.NoError(t, err)
	both, err := h.Reader.Run(ctx, query.Written{Text: origins, Starts: []string{without.Handle, made.Handle}})
	require.NoError(t, err)
	require.False(t, both.Complete)
	require.Subset(t, both.Result, alone.Result)
	var at []string
	for _, b := range both.Breaks {
		if b.Kind == "not_modelled" {
			at = append(at, b.At)
		}
	}
	require.Equal(t, []string{without.ID}, at)

	each, err := h.Reader.Run(ctx, query.Written{Text: origins, Starts: []string{without.Handle, made.Handle}, EachStart: true})
	require.NoError(t, err)
	require.Len(t, each.Query.Starts, 2)
	require.Equal(t, without.ID, each.Query.Starts[0])
}
