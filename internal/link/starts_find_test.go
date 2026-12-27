package link

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/shellrun"
)

// foundIn is a tree of files, some of them links, beside what GNU find 4.8.0 and the shells printed in it in the C locale: for the
// words given to find, or for a pattern a shell with Options reads.
type foundIn struct {
	Files, Links []string
	Calls        []struct {
		Words, Options, Prints []string
		Shell, Pattern         string
	}
}

// inTree is a scripter in directory /r/w, which is directory w of a checkout that holds files there.
func inTree(files, links []string) *scripter {
	t := &tree{files: map[string]bool{}, dirs: map[string]bool{".": true}, odd: map[string]model.FileSkip{}}
	for _, f := range files {
		p := "w/" + f
		t.files[p] = true
		for d := path.Dir(p); !t.dirs[d]; d = path.Dir(d) {
			t.dirs[d] = true
		}
		if slices.Contains(links, f) {
			t.odd[p] = model.SkipSymlink
		}
	}
	return &scripter{tree: t, files: &startFiles{}, look: func(p string, _ bool) startWay {
		if rel, ok := strings.CutPrefix(p, "/r/"); ok && t.holds(rel) {
			return startWay{found: true, file: t.files[rel], source: rel}
		}
		return startWay{none: true, gap: startGap{read: "no " + p}}
	}}
}

// TestAgainstFind: for trees and calls made at random (testdata/find-*.json), a list without a gap is the one find, or the shell,
// printed. An order is not compared: none is stated.
func TestAgainstFind(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("testdata/find-*.json")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	told, asked, gaps, wrong := map[bool]int{}, map[bool]int{}, map[string]int{}, 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		var trees []foundIn
		require.NoError(t, json.Unmarshal(b, &trees))
		for _, in := range trees {
			for _, c := range in.Calls {
				r := inTree(in.Files, in.Links)
				var got []string
				ok, finds := false, c.Pattern == ""
				if finds {
					var words []catalog.CommandWord
					for _, w := range c.Words {
						words = append(words, catalog.CommandWord{Text: w, Exact: true, One: true})
					}
					got, _, ok = r.finds(words, "/r/w", startPlace{})
				} else {
					text := ""
					for _, o := range c.Options {
						text += "shopt -s " + o + "\n"
					}
					script, _ := shellline.Parse(text + "say " + c.Pattern)
					x := &shellAnswer{Result: shellrun.Follow(script, &shellrun.Call{
						Shell: map[string]shellrun.Shell{"bash": shellrun.Bash, "dash": shellrun.Dash, "busybox": shellrun.Busybox}[c.Shell], Dir: given("/r/w", true, 0),
					}), at: -1}
					l := &scriptNames{r: r, x: x, read: map[int]namesRead{}}
					got, ok = l.words(x.Runs[0].Words[1].Value)
				}
				asked[finds]++
				if !ok || len(r.gaps) > 0 {
					require.NotEmpty(t, r.gaps, "%+v", c)
					what, _, _ := strings.Cut(strings.TrimPrefix(r.gaps[0].read, "which files find names: "), " ")
					if finds {
						gaps[what]++
					}
					continue
				}
				told[finds]++
				slices.Sort(got)
				if !slices.Equal(got, c.Prints) && len(got)+len(c.Prints) > 0 {
					if wrong++; wrong < 6 {
						t.Errorf("files %q links %q\n%s %q %q %q\nprinted %q\nanswer  %q", in.Files, in.Links, c.Shell, c.Options, c.Pattern, c.Words, c.Prints, got)
					}
				}
			}
		}
	}
	t.Logf("find: %d calls, %d answered; patterns: %d, %d answered; %d wrong; not answered for %v", asked[true], told[true], asked[false], told[false], wrong, gaps)
	require.Zero(t, wrong)
	require.Greater(t, told[true], asked[true]/2)
	require.Greater(t, told[false], asked[false]/2)
}
