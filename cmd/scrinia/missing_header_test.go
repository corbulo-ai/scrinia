package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/local"
)

// TestMissingHeadersAreSaid: a run that read functions in part for want of a header says how many and which header.
func TestMissingHeadersAreSaid(t *testing.T) {
	t.Setenv(local.EnvHome, t.TempDir())
	clang := program(t, "clang-14")
	for _, c := range []struct{ text, says string }{
		{"#include <event.h>\nint f(int a) { return a; }\nint g(int a) { CHECK f(a); return EV_READ; }\n",
			"Functions with a part that was not read: 1. Answers say where it matters. Headers that were not found: event.h.\n"},
		{"#include <event.h>\nint f(int a) { return a; }\nint g(evutil_socket_t a) { return f(EV_READ); }\n", ""},
	} {
		dir := repo(t, filepath.Join(t.TempDir(), "c"), map[string]string{"a.c": c.text})
		out, errs, code := scrinia(t, with("index", "-offline", "-clang", clang, dir)...)
		require.Equal(t, exitOK, code, errs)
		if c.says == "" {
			require.NotContains(t, out, "not read")
			continue
		}
		require.Contains(t, out, c.says)
	}
}
