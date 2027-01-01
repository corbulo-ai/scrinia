package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/local"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
)

// Without a flag that names a graph, the program reads that of the indexed checkout it is run in, or of the one -in means.
func TestFindsTheCheckout(t *testing.T) {
	t.Setenv(local.EnvHome, t.TempDir())
	checkout, err := local.RealPath(t.TempDir())
	ok(t, err)
	below := filepath.Join(checkout, "a", "b")
	ok(t, os.MkdirAll(below, 0o755))
	h, err := local.OpenHome()
	ok(t, err)
	x := local.NewIndex("shop", checkout)
	ok(t, h.Save(x))

	finds := func(args ...string) {
		t.Helper()
		o, command, err := parseOptions(append(args, "map"))
		ok(t, err)
		if command != "map" || o.Store != h.Dir("store") || o.Project != x.ID || o.Repository != "main" || o.Claim <= 0 || o.Width < 1 {
			t.Errorf("%v: %q of store %s, project %s, repository %s with %d bytes and %d processors", args, command, o.Store, o.Project, o.Repository, o.Claim, o.Width)
		}
	}
	refuses := func(says string, args ...string) {
		t.Helper()
		_, _, err := parseOptions(append(args, "map"))
		if readcmd.ExitCode(err) != readcmd.ExitRefused || !strings.Contains(err.Error(), says) {
			t.Errorf("%v: %v, want a refusal with %q", args, err, says)
		}
	}
	finds("-in", "shop", "-memory", "4G")
	finds("-in", below, "-memory", "4G", "-cpus", "2")
	refuses("not indexed yet")
	t.Chdir(below)
	finds("-memory", "4G")
	refuses("one or the other", "-in", "shop", "-project", x.ID)
	refuses("-store and -project are required", "-project", x.ID, "-memory", "4G")
	refuses("give one", "-memory", "4G", "-claim", "4294967296")
	refuses("want 1 or more", "-memory", "4G", "-cpus", "-1")
}
