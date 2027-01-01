package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/fanout"
	"github.com/corbulo-ai/scrinia/internal/local"
)

// TestServe: with `scrinia serve` running, ask answers from the graph it keeps, exactly as it answers alone: the answer, what is said
// beside it and the exit status. A new index is answered from at once, a removed one is gone, and stopping it leaves ask working.
func TestServe(t *testing.T) {
	t.Setenv(local.EnvHome, t.TempDir())
	dir := repo(t, filepath.Join(t.TempDir(), "api"), api)
	_, errs, code := scrinia(t, with("index", dir)...)
	require.Equal(t, exitOK, code, errs)

	const callers = `{ function(name: "find") { function { callers { total complete rows { place } } } } }`
	type answer struct {
		out, errs string
		code      int
	}
	asks := [][]string{
		with("ask", "-json", "-in", "api", callers),
		with("ask", "-in", "api", callers, `{ functions { rows { name } } }`),
		with("ask", "-in", "api", `{ nothing }`),
		with("ask", "-in", "api", "-graph", "7", callers),
		with("code", "-in", "api", "main.go:12"),
		with("ask", "-json", "-in", "api", "-limit", "1ns", `{ functions { total complete rows { name } } }`),
	}
	ask := func() (all []answer) {
		for _, a := range asks {
			var x answer
			x.out, x.errs, x.code = scrinia(t, a...)
			all = append(all, x)
		}
		return all
	}
	alone := ask()
	require.Equal(t, exitOK, alone[0].code)
	require.Equal(t, exitUsage, alone[2].code)

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var said bytes.Buffer
	ended := exitFault
	serving := fanout.Start(ctx, "serve", func(ctx context.Context) error {
		ended = run(ctx, streams{&said, &said}, with("serve", "api"))
		return nil
	})
	h, err := local.OpenHome()
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		st, err := os.Stat(socket(h))
		return err == nil && st.Mode().Perm() == 0o600
	}, 30*time.Second, 10*time.Millisecond)

	require.Equal(t, alone, ask())
	scratch, err := os.ReadDir(h.Dir("scratch"))
	require.NoError(t, err)
	require.Len(t, scratch, 1, "only the server reads the graph: a question makes no reader of its own")
	_, errs, code = scrinia(t, with("serve")...)
	require.Equal(t, exitUsage, code)
	require.Contains(t, errs, "running already")

	write(t, dir, map[string]string{"new.go": "package main\n\nfunc added() string { return find(\"x\") }\n"})
	_, errs, code = scrinia(t, with("index", dir)...)
	require.Equal(t, exitOK, code, errs)
	out, errs, code := scrinia(t, asks[0]...)
	require.Equal(t, exitOK, code, errs)
	require.Contains(t, out, `"total":2`)

	_, errs, code = scrinia(t, "remove", "api")
	require.Equal(t, exitOK, code, errs)
	_, _, code = scrinia(t, asks[0]...)
	require.Equal(t, exitUsage, code)

	stop()
	require.NoError(t, serving.Wait())
	require.Contains(t, []int{exitOK, exitCancelled}, ended, said.String())
	require.NoFileExists(t, socket(h))
}
