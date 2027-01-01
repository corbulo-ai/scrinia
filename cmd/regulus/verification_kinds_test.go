package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification"
)

// kindMissed begins what a line has that is a candidate and that the graph does not show there: the map says of its kind
// what to look for. One that the graph shows after all is a MAP.
const kindMissed = " MISSED "

// kindGroupOf begins the line of a program's heading that names the groups it is about: "Group: State", or several with
// "; " between them.
const kindGroupOf = "Group: "

// TestVerificationKinds reads the map of a small program in each language. A line that holds candidates says so itself,
// after MAP: "counter runs; clock step", each the kind and the last part of the name, with "behind" where it comes after the
// others. What has no place stands in the heading. No other line may hold one, and what is MISSED is not there.
//
// The programs run beside each other, as many as go test's -parallel, which is the processors the run has. Those in C do
// not: the headers they need stand in the environment, and Setenv refuses a test beside others. A program that runs beside
// others waits until the C programs have ended, so none of them sees that environment. Each program in C is read twice,
// under this system's C library headers and under the forms of Apple's (gql/c_library_test.go, headerSets): the map is
// the same under both.
func TestVerificationKinds(t *testing.T) {
	var mu sync.Mutex                      // over the three
	programs := map[string][]string{}      // by group, the languages of its programs
	groups := map[string]bool{}            // those of the map
	shown := map[string]bool{}             // by kind that has a question: a program has a candidate of it
	t.Run("programs", func(t *testing.T) { // ends when the last of them has
		for _, path := range heldfixture.Glob(t, "testdata/kinds", "*.txtar") {
			program := heldfixture.Name(path)
			name, _, _ := strings.Cut(program, "-")
			t.Run(program, func(t *testing.T) {
				a := heldfixture.Read(t, path)
				read := func(t *testing.T) {
					_, rest, ok := strings.Cut(a.Comment, "\n"+kindGroupOf)
					require.True(t, ok, "the heading has no line %q", kindGroupOf)
					line, _, _ := strings.Cut(rest, "\n")
					about := strings.Split(line, "; ")
					mu.Lock()
					for _, group := range about {
						programs[group] = append(programs[group], name)
					}
					mu.Unlock()

					var want, missed []string
					mark := func(text, begin, place string, into *[]string) {
						for _, line := range strings.Split(text, "\n") {
							if _, marks, ok := strings.Cut(" "+line, begin); ok {
								marks, _, _ = strings.Cut(strings.TrimSuffix(strings.TrimSpace(marks), "*/"), kindMissed)
								for m := range strings.SplitSeq(marks, ";") {
									*into = append(*into, strings.TrimSpace(place+" "+strings.TrimSpace(m)))
								}
							}
						}
					}
					_, placeless, _ := strings.Cut(rest, "\n")
					mark(placeless, mapMark, "", &want)
					for file, text := range a.Files {
						for i, line := range strings.Split(text, "\n") {
							place := fmt.Sprintf("%s:%d", file, i+1)
							mark(line, mapMark, place, &want)
							mark(line, kindMissed, place, &missed)
						}
					}

					lim, err := capacity.Effective(1<<30, 1)
					require.NoError(t, err)
					rd := languageReader(t, name, a.Files)
					ask := askerOf(t, rd)
					calleesTogether(t.Context(), t, rd)
					m, err := verification.ReadKinds(context.Background(), lim, verification.Reading{}, ask)
					require.NoError(t, err)
					var got []string
					mu.Lock()
					for _, g := range m.Groups {
						groups[g.Name] = true
						for _, k := range g.Kinds {
							if len(k.Lists) > 0 {
								shown[k.Name] = shown[k.Name] || (slices.Contains(about, g.Name) && len(k.Candidates) > 0)
							}
						}
					}
					mu.Unlock()
					for _, g := range m.Groups {
						if !slices.Contains(about, g.Name) {
							continue
						}
						for _, k := range g.Kinds {
							for _, c := range k.Candidates {
								line := strings.TrimSpace(c.Place + " " + k.Name + " " + c.Name[strings.LastIndexAny(c.Name, ".:")+1:])
								if c.Behind != "" {
									line += " behind"
								}
								got = append(got, line)
							}
						}
					}
					slices.Sort(want)
					slices.Sort(got)
					require.Equal(t, strings.Join(want, "\n"), strings.Join(got, "\n"))
					sameAlone(t, lim, ask, m, about)
					for _, m := range missed {
						require.NotContains(t, got, m, "the graph shows it after all")
					}
				}
				if !slices.Contains(mapLanguages["C/C++"], name) {
					t.Parallel()
					read(t)
					return
				}
				headers, err := filepath.Abs(filepath.Join("testdata", "sysinclude"))
				require.NoError(t, err)
				// the headers of the libraries the program calls; then beside them the forms of Apple's C library headers
				// (gql/c_library_test.go, headerSets), under which the map is the same: sprintf there is the compiler's checked
				// form of itself, which is read as sprintf
				apple := repofile.Path(t, "internal/lang/c/testdata/apple-headers")
				for _, forms := range []struct{ name, cpath string }{{"this system's headers", headers},
					{"Apple's headers", headers + string(os.PathListSeparator) + apple}} {
					t.Run(forms.name, func(t *testing.T) {
						t.Setenv("CPATH", forms.cpath)
						read(t)
					})
				}
			})
		}
	})
	for group := range groups {
		for language, names := range mapLanguages {
			require.True(t, slices.ContainsFunc(names, func(name string) bool { return slices.Contains(programs[group], name) }),
				"no program of %s is about the group %s", language, cmp.Or(group, "(no name)"))
		}
	}
	for kind, is := range shown {
		require.True(t, is, "no program shows a candidate of the kind %s", kind)
	}
}

// sameAlone checks that each candidate of the groups, asked for by its place and by its name, is the one of the map m, though
// its lists are then asked only where it is.
func sameAlone(t *testing.T, lim *capacity.Limits, asker func(string) (verification.Ask, error), m *verification.KindMap, about []string) {
	t.Helper()
	for _, g := range m.Groups {
		if !slices.Contains(about, g.Name) {
			continue
		}
		for _, k := range g.Kinds {
			for _, c := range k.Candidates {
				for _, of := range []string{c.Place, c.Name} {
					if of == "" {
						continue
					}
					var want []verification.Candidate
					for _, o := range k.Candidates {
						if o.Place == of || o.Name == of {
							want = append(want, plainCandidate(o))
						}
					}
					alone, err := verification.ReadKind(context.Background(), lim, verification.Reading{}, k.Name, of, asker)
					require.NoError(t, err, "%s %s", k.Name, of)
					var got []verification.Candidate
					for _, o := range alone.Groups[0].Kinds[0].Candidates {
						got = append(got, plainCandidate(o))
					}
					require.Equal(t, want, got, "%s %s", k.Name, of)
				}
			}
		}
	}
}

// plainCandidate is what c says of itself, without what only the whole map or the one candidate has.
func plainCandidate(c *verification.Candidate) verification.Candidate {
	out := verification.Candidate{Name: c.Name, Place: c.Place, Behind: c.Behind, Reached: c.Reached,
		At: slices.Sorted(slices.Values(c.At)), Unknown: slices.Sorted(slices.Values(c.Unknown))}
	for _, f := range c.Functions {
		out.Functions = append(out.Functions, verification.FunctionAt{Name: f.Name, Place: f.Place})
	}
	slices.SortFunc(out.Functions, func(a, b verification.FunctionAt) int {
		return cmp.Or(strings.Compare(a.Place, b.Place), strings.Compare(a.Name, b.Name))
	})
	return out
}
