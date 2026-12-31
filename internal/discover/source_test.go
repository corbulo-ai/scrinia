package discover

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/stretchr/testify/require"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
}

func TestWalk(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.src", "content a")
	write(t, root, "sub/b.txt", "bb")
	write(t, root, ".git/HEAD", "ref")
	require.NoError(t, os.Symlink("a.src", filepath.Join(root, "link.src")))
	entries, err := Walk{Root: root}.Entries(context.Background())
	require.NoError(t, err)
	require.Equal(t, []Entry{
		{Path: ".git", Kind: EntryVCSDir},
		{Path: "a.src", Kind: EntryRegular, Size: 9},
		{Path: "link.src", Kind: EntrySymlink, Target: "a.src"},
		{Path: "sub/b.txt", Kind: EntryRegular, Size: 2},
	}, entries)
}

func TestList(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.src", "content a")
	write(t, root, "untracked.src", "content a")
	entries, err := List{Root: root, Paths: []string{"gone.src", "a.src", "a.src"}}.Entries(context.Background())
	require.NoError(t, err)
	require.Equal(t, []Entry{
		{Path: "a.src", Kind: EntryRegular, Size: 9},
		{Path: "gone.src", Kind: EntryMissing},
	}, entries, "only listed paths, deduplicated, sorted; untracked files are not seen")
	_, err = List{Root: root, Paths: []string{"../escape.src"}}.Entries(context.Background())
	require.ErrorContains(t, err, "not a clean relative path")
}

func TestPathHints(t *testing.T) {
	tests := []struct {
		path string
		want model.PathHints
	}{
		{"third_party/x/a.src", model.HintThirdParty},
		{"Examples/Demo/main.src", model.HintExamples},
		{"internal/tools/gen/x.src", model.HintTooling | model.HintGeneratedDir},
		{"build.src", 0},
		{"node_modules/x/y.src", model.HintForeignVendor},
	}
	for _, tt := range tests {
		require.Equal(t, tt.want, pathHints(tt.path), tt.path)
	}
}

// A checkout read's error states its source at the boundary that raised it (run.SourceCheckout): a directory read as
// a file (EISDIR) and an absent path (ENOENT), through Walk and List. The error text names the checkout path only.
func TestRead_errorIsTheCheckouts(t *testing.T) {
	root := t.TempDir()
	write(t, root, "dir/a.src", "a")
	for _, src := range []FileSource{Walk{Root: root}, List{Root: root, Paths: []string{"dir"}}} {
		for _, p := range []string{"dir", "absent.src"} {
			_, err := src.Read(p)
			var se *run.SourceError
			require.ErrorAs(t, err, &se, "%T %s", src, p)
			require.Equal(t, run.SourceCheckout, se.Source)
			require.NotContains(t, err.Error(), root)
			// a directory is no file (lang.ErrDirectory: a reader of an optional path reads it as absent)
			require.Equal(t, p == "dir", errors.Is(err, lang.ErrDirectory), "%T %s: %v", src, p, err)
		}
	}
}

// TestNothingBehindALinkOutOfTheCheckout: a listed path whose directory is a link is not in the checkout, and no path
// is read through a link that leads out of it. A checkout that is itself reached through a link (a composed root's) is
// read, and what is in it by the same rule.
func TestNothingBehindALinkOutOfTheCheckout(t *testing.T) {
	outside, checkout, root := t.TempDir(), t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "s.src"), []byte("secret"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(checkout, "a.src"), []byte("a"), 0o644))
	for name, to := range map[string]string{"d": outside, "link.src": filepath.Join(outside, "s.src"), "in.src": "a.src", "zero": "/dev/zero"} {
		require.NoError(t, os.Symlink(to, filepath.Join(checkout, name)))
	}
	require.NoError(t, os.Symlink(checkout, filepath.Join(root, "one")))
	for prefix, l := range map[string]List{
		"":     {Root: checkout},
		"one/": {Root: root, Checkouts: []string{"one"}},
	} {
		l.Paths = []string{prefix + "a.src", prefix + "d/s.src"}
		got, err := l.Entries(context.Background())
		require.NoError(t, err)
		require.Equal(t, []Entry{{Path: prefix + "a.src", Kind: EntryRegular, Size: 1}, {Path: prefix + "d/s.src", Kind: EntryMissing}}, got)
		for _, p := range []string{"a.src", "in.src"} {
			b, err := l.Read(prefix + p)
			require.NoError(t, err)
			require.Equal(t, "a", string(b))
		}
		for _, p := range []string{"d/s.src", "link.src", "zero"} {
			_, err := l.Read(prefix + p)
			require.ErrorIs(t, err, fs.ErrNotExist, p)
			require.ErrorContains(t, err, "leads out of the checkout")
			require.NotContains(t, err.Error(), checkout)
		}
	}
}
