package link

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// toolRules are the rules of two made-up tools: one runs the scripts of a package, the other the file named.
var toolRules = []catalog.CommandRule{
	{Words: []string{"pk"}, Dir: "--in", Env: []string{"PK_ONE", "PK_TWO"},
		Scripts: &catalog.ScriptForms{File: "pk.json", Above: true, Run: []string{"run"}, Around: true}},
	{Words: []string{"ld"}, Env: []string{"PK_ONE", "LD_MORE"}, Loads: []catalog.LoadForm{{Names: []string{"*"}}}},
}

// scriptedCheckout is a checkout of packages, each its directory with its scripts by line, that also holds the file x.
func scriptedCheckout(packages map[string][]string) *starter {
	x := &starter{rules: toolRules, tree: &tree{files: map[string]bool{"x": true}, dirs: map[string]bool{".": true}}, follows: map[[2]string]*follower{},
		files:  &startFiles{manifests: map[string]*startManifest{}, makes: map[string]*makeFile{}, ran: map[startPlace][]startRunner{}},
		mains:  map[string][]startFound{"x": {{callable: model.KeyHash{2}}}, ".": {{callable: model.KeyHash{3}}}},
		bodies: map[string][]startFound{"x": {{callable: model.KeyHash{1}}}}}
	for dir, lines := range packages {
		p := strings.TrimPrefix(dir+"/pk.json", "./")
		x.mains[p] = nil
		x.tree.files[p], x.tree.dirs[dir] = true, true
		m := &startManifest{scripts: map[string]startScript{}}
		for i, l := range lines {
			m.scripts[fmt.Sprintf("s%d", i)] = startScript{text: l, at: startPlace{path: p, line: uint32(i + 1)}}
		}
		x.files.manifests[p] = m
	}
	return x
}

// scriptsCheckout is a checkout of the shell scripts s0.sh, s1.sh … with the texts, and of a package that runs the first.
func scriptsCheckout(texts []string) *starter {
	x := scriptedCheckout(map[string][]string{".": {"./s0.sh", "ld x"}})
	x.files.shells = map[string]*startShell{}
	for i, text := range texts {
		p := fmt.Sprintf("s%d.sh", i)
		s := &startShell{shell: "sh"}
		for j, l := range strings.Split(text, "\n") {
			s.add(l, uint32(j+2))
		}
		x.files.shells[p], x.tree.files[p], x.mains[p] = s, true, nil
	}
	return x
}

// TestShellScriptsGrowLinearly: following shell scripts costs with their text, however they call each other.
func TestShellScriptsGrowLinearly(t *testing.T) {
	t.Parallel()
	each := func(n int, text func(i int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = text(i)
		}
		out[n-1] = "ld x"
		return out
	}
	for name, of := range map[string]func(n int) []string{
		"each runs the next twice": func(n int) []string {
			return each(n, func(i int) string { return fmt.Sprintf("./s%d.sh\n./s%d.sh", i+1, i+1) })
		},
		"twice with other words": func(n int) []string {
			return each(n, func(i int) string { return fmt.Sprintf("./s%d.sh $1a\n./s%d.sh $1b", i+1, i+1) })
		},
		"twice with other variables": func(n int) []string {
			return each(n, func(i int) string { return fmt.Sprintf("export A=$A\\a\n./s%d.sh\nB$A=1 ./s%d.sh", i+1, i+1) })
		},
		"each reads the next twice": func(n int) []string {
			return each(n, func(i int) string { return fmt.Sprintf(". ./s%d.sh\n. ./s%d.sh", i+1, i+1) })
		},
		"one runs many": func(n int) []string { return []string{strings.Repeat("ld x\n", n) + "ld x"} },
		"many conditions": func(n int) []string {
			var b strings.Builder
			for i := range n {
				fmt.Fprintf(&b, "[ -n \"$A%d\" ] && F$X=x\npk%d \"$F\" || exit\n", i, i)
			}
			return []string{b.String() + "ld x"}
		},
		"many exports": func(n int) []string {
			var b strings.Builder
			for i := range n {
				fmt.Fprintf(&b, "export A%d=%d\nother%d\n", i, i, i)
			}
			return []string{b.String() + "ld x"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			op := func(n int) func() {
				return func() { require.NotEmpty(t, commandsPlaced(t, scriptsCheckout(of(n))).Commands.Path) }
			}
			ratio := testexec.ThreadCPUGrowth(t, op(200), op(400))
			t.Logf("twice the text: %.1f times the work", ratio)
			require.Less(t, ratio, 3.5)
		})
	}
}

// commandsPlaced places the commands of x.
func commandsPlaced(t testing.TB, x *starter) *model.StartRecord {
	t.Helper()
	r := &model.StartRecord{}
	require.NoError(t, x.commands(context.Background(), r, model.NewInterner(&r.Strings)))
	return r
}

// TestCommandsGrowLinearly: what following the commands of the scripts costs, and the rows it stores, grow with the text,
// however the scripts call each other.
func TestCommandsGrowLinearly(t *testing.T) {
	t.Parallel()
	each := func(n int, line func(i int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = line(i)
		}
		out[n-1] = "ld x"
		return out
	}
	for name, of := range map[string]func(n int) map[string][]string{
		"each runs the next twice": func(n int) map[string][]string {
			return map[string][]string{".": each(n, func(i int) string { return fmt.Sprintf("pk run s%d && pk run s%d", i+1, i+1) })}
		},
		"twice with other variables": func(n int) map[string][]string {
			return map[string][]string{".": each(n, func(i int) string { return fmt.Sprintf("PK_ONE=1 pk run s%d && PK_TWO=1 pk run s%d", i+1, i+1) })}
		},
		"twice with other words": func(n int) map[string][]string {
			return map[string][]string{".": each(n, func(i int) string { return fmt.Sprintf("pk run s%d -- a%d && pk run s%d -- b%d", i+1, i, i+1, i) })}
		},
		"each runs a file and the next": func(n int) map[string][]string {
			return map[string][]string{".": each(n, func(i int) string { return fmt.Sprintf("ld x && pk run s%d", i+1) })}
		},
		"two packages call each other": func(n int) map[string][]string {
			line := func(other string) func(int) string {
				return func(i int) string {
					return fmt.Sprintf("pk --in ../%s run s%d && pk --in ../%s run s%d", other, i, other, (i+1)%n)
				}
			}
			return map[string][]string{"a": each(n, line("b")), "b": each(n, line("a"))}
		},
		"many scripts": func(n int) map[string][]string {
			return map[string][]string{".": each(n, func(int) string { return "ld x" })}
		},
		"many packages": func(n int) map[string][]string {
			out := map[string][]string{}
			for i := range n {
				out[fmt.Sprintf("p%d", i)] = []string{"ld ../x"}
			}
			return out
		},
		"many commands of a line": func(n int) map[string][]string {
			return map[string][]string{".": {strings.Repeat("ld x && ", n) + "ld x"}}
		},
		"one runs many": func(n int) map[string][]string {
			lines := each(n, func(int) string { return "ld x" })
			var all []string
			for i := range n {
				all = append(all, fmt.Sprintf("pk run s%d", i))
			}
			return map[string][]string{".": append(lines, strings.Join(all, " && "))}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cost := func(n int) (work, rows int) {
				x := scriptedCheckout(of(n))
				r := commandsPlaced(t, x)
				require.NotEmpty(t, r.Commands.Path)
				return x.files.followed, len(r.Commands.Path) + len(r.Starts.Path) + len(r.Places.Path) + len(r.Gaps.Path)
			}
			w1, r1 := cost(200)
			w2, r2 := cost(400)
			t.Logf("200: %d followed, %d rows; 400: %d, %d", w1, r1, w2, r2)
			require.Less(t, w2, w1*5/2, "the commands followed and steps looked at")
			require.Less(t, r2, r1*5/2, "the rows stored")
		})
	}
}

// TestTargetsGrowLinearly: the same for the targets of a makefile, alone and each needing the one before it.
func TestTargetsGrowLinearly(t *testing.T) {
	t.Parallel()
	for name, needs := range map[string]func(i int) []string{
		"alone":                  func(int) []string { return nil },
		"needing the one before": func(i int) []string { return []string{fmt.Sprintf("t%d", max(i-1, 0))}[:min(i, 1)] },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cost := func(n int) (work, rows int) {
				x := scriptedCheckout(nil)
				x.tree.files["Makefile"] = true
				file := &makeFile{}
				for i := range n {
					at := startPlace{path: "Makefile", line: uint32(2*i + 1)}
					file.targets = append(file.targets, makeTarget{name: fmt.Sprintf("t%d", i), needs: needs(i), at: at,
						recipe: []makeLine{{text: "ld x", at: startPlace{path: "Makefile", line: at.line + 1}}}})
				}
				x.files.makes["Makefile"] = file
				r := commandsPlaced(t, x)
				require.Len(t, r.Commands.Path, n)
				return x.files.followed, len(r.Commands.Path) + len(r.Starts.Path) + len(r.Places.Path) + len(r.Gaps.Path)
			}
			w1, r1 := cost(200)
			w2, r2 := cost(400)
			t.Logf("200: %d followed, %d rows; 400: %d, %d", w1, r1, w2, r2)
			require.Less(t, w2, w1*5/2, "the commands followed and steps looked at")
			require.Less(t, r2, r1*5/2, "the rows stored")
		})
	}
}

// TestDirectoryIsNoProgram: a script whose program is a directory, or has no name at all, starts nothing, and says so.
func TestDirectoryIsNoProgram(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"''", "./", "../", "../a"} {
		r := commandsPlaced(t, scriptedCheckout(map[string][]string{"a": {line}}))
		require.Empty(t, r.Starts.Scope, line)
		require.NotEmpty(t, r.Gaps.Scope, line)
	}
}

// TestScriptRunsAgain: a script that one command runs a second time is followed once, with a gap at its line: what ran
// since may have written the file it starts. A second command of a line has its own gap at the line that may have.
func TestScriptRunsAgain(t *testing.T) {
	t.Parallel()
	r := commandsPlaced(t, scriptedCheckout(map[string][]string{".": {"ld x", "pk run s0", "pk run s0 && pk run s0", "pk run s2"}}))
	gaps := map[uint32][]uint32{}
	for i, row := range r.Gaps.Scope {
		gaps[r.Commands.Line[row]] = append(gaps[r.Commands.Line[row]], r.Gaps.Line[i])
	}
	require.Equal(t, []uint32{1, 2, 3, 3, 4}, r.Commands.Line)
	require.Equal(t, map[uint32][]uint32{3: {1}, 4: {1}}, gaps, "what the first run of ld may have written, at its line")
	require.Len(t, r.Starts.Path, 5, "each starts the one file, once")
}

// FuzzCommands: whatever the scripts of a package say, their commands are followed, at a cost the text bounds.
func FuzzCommands(f *testing.F) {
	for _, s := range []string{"ld x\npk run s0 && pk run s0", "cd a && ld ../x\r\npk --in a run s1", "pk run s0 -- \"a b\" 'c' $X\nld", "A=1 pk run s1 | ld x &\n(ld x)",
		"ld x > y\x00\xff\né ld x", "pk run s0\npk run", "exec ld x; `ld x`; $(ld x)", "''\n./\n../a"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 4096 {
			t.Skip()
		}
		x := scriptedCheckout(map[string][]string{".": strings.Split(text, "\n"), "a": {"ld ../x"}})
		r := commandsPlaced(t, x)
		require.Less(t, x.files.followed, (len(text)+4)*4*scriptRuns*scriptRuns)
		for i, row := range r.Starts.Scope {
			require.Equal(t, model.NoStr, r.Starts.Path[i])
			require.Less(t, int(row), len(r.Commands.Path))
		}
	})
}

// FuzzStartCommand: a command a file states as a line or a list is read, whatever it holds.
func FuzzStartCommand(f *testing.F) {
	for _, s := range []string{"cd api && ld x", "cd ../.. && ld x", "exec ld x", "A=1 B=$C ld x\r", "cd $X && ld", "'"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		var c startCommand
		c.add("command", startWord{text: text, exact: true})
		require.True(t, c.stated)
		require.False(t, c.list)
		if d := c.within("/w/x"); d != "" {
			require.True(t, strings.HasPrefix(d, "/"), d)
		}
	})
}

// TestFinds: what find prints for its words, of a small checkout; a condition that is not read is a gap that names it, and gives no
// list.
func TestFinds(t *testing.T) {
	t.Parallel()
	x := &tree{files: map[string]bool{"d/a.ts": true, "d/.h/b.ts": true, "d/e/c.mjs": true, "d/e/é.ts": true, "d/l": true}, dirs: map[string]bool{".": true, "d": true, "d/.h": true, "d/e": true},
		odd: map[string]model.FileSkip{"d/l": model.SkipSymlink}}
	for _, c := range []struct {
		words, want, gap string
		null             bool
	}{
		{words: "d -type f", want: "d/.h/b.ts d/a.ts d/e/c.mjs d/e/é.ts"},
		{words: "d", want: "d d/.h d/.h/b.ts d/a.ts d/e d/e/c.mjs d/e/é.ts d/l"},
		{words: "d/ -maxdepth 1 -type d", want: "d/ d/.h d/e"},
		{words: "d -mindepth 1 -type d,l", want: "d/.h d/e d/l"},
		{words: "./d -name *.ts -print0", want: "./d/.h/b.ts ./d/a.ts ./d/e/é.ts", null: true},
		{words: "d -path */.* -prune -o -iname *.TS -print", want: "d/a.ts d/e/é.ts"},
		{words: "d ! ( -name *.ts -o -type d ) -not -name l", want: "d/e/c.mjs"},
		{words: "d -name a.ts -print -o -name c.mjs -print", want: "d/a.ts d/e/c.mjs"},
		{words: "d -name ?.ts", gap: "-name ?.ts"},
		{words: "d -name *.ts -size +1k", gap: "-size"},
		{words: "d -name *.ts -exec node {} ;", gap: "-exec"},
		{words: "-L d", gap: "-L"},
		{words: "d -name *.ts -print0 -print", gap: "-print beside -print0"},
		{words: "d ( -name a", gap: "("},
		{words: ". -name config", gap: "./.git/config"},
		{words: ". -name *.mjs", want: "./d/e/c.mjs"},
		{words: "gone -name a", gap: "gone"},
	} {
		r := &scripter{tree: x, files: &startFiles{}, look: func(p string, _ bool) startWay {
			rel := strings.TrimPrefix(strings.TrimPrefix(p, "/r"), "/")
			if rel == "" {
				rel = "."
			}
			if x.holds(rel) {
				return startWay{found: true, file: x.files[rel], source: rel}
			}
			return startWay{none: true, gap: startGap{read: "no " + rel}}
		}}
		var words []catalog.CommandWord
		for _, w := range strings.Fields(c.words) {
			words = append(words, catalog.CommandWord{Text: w, Exact: true, One: true})
		}
		names, null, ok := r.finds(words, "/r", startPlace{})
		require.Equal(t, c.gap == "", ok, c.words)
		require.Equal(t, c.want, strings.Join(names, " "), c.words)
		require.Equal(t, c.null, null, c.words)
		if c.gap != "" {
			require.Len(t, r.gaps, 1, c.words)
			require.Contains(t, r.gaps[0].read, c.gap, c.words)
		}
	}
}
