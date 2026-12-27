package link

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// pomeriumLike is the makefile, with a target it does not reach.
func pomeriumLike() *makeFile {
	return &makeFile{
		variables: []makeVariable{
			{name: "PREFIX", op: "?=", value: "$(shell pwd)"}, {name: "BINDIR", op: ":=", value: "${PREFIX}/bin"},
			{name: "NAME", op: ":=", value: "other"}, {name: "TOOL", op: "?=", value: `"cc"`},
			{name: "VERSION", op: "?=", value: "$(shell git describe)"},
		},
		targets: []makeTarget{
			{name: ".PHONY", needs: []string{"build"}},
			{name: "build", needs: []string{"deps"}, recipe: []makeLine{{text: `@echo "==> $@"`}, {text: `@C=0 $(TOOL) build -v "$(VERSION)" -o $(BINDIR)/$(NAME) ./cmd/"$(NAME)"`}}},
			{name: "deps", recipe: []makeLine{{text: "-touch $$HOME/x"}}},
			{name: "lint", recipe: []makeLine{{text: "lint"}}},
		},
	}
}

// TestMakerLines: what a call of a target runs, worked out by the GNU make manual: a value of the command line replaces
// the file's, the environment's replaces only one set by ?=, and needs run first.
func TestMakerLines(t *testing.T) {
	t.Parallel()
	texts := func(c makeCall, target string) ([]string, bool) {
		var out []string
		ls, all := newMaker(pomeriumLike(), c).lines(target)
		for _, l := range ls {
			out = append(out, l.text)
		}
		return out, all
	}
	line := func(bin, name string) []string {
		return []string{"touch $HOME/x", `echo "==> build"`, `C=0 "cc" build -v "$X" -o ` + bin + "/" + name + " ./cmd/\"" + name + `"`}
	}
	for _, c := range []struct {
		call makeCall
		want []string
	}{
		{makeCall{dir: "/src"}, line("/src/bin", "other")},
		{makeCall{dir: "/src", given: map[string]string{"NAME": "server"}}, line("/src/bin", "server")},
		{makeCall{dir: "/src", env: map[string]string{"NAME": "env", "PREFIX": "/usr"}}, line("/usr/bin", "other")},
	} {
		got, all := texts(c.call, "build")
		require.Equal(t, c.want, got)
		require.True(t, all)
	}
	got, all := texts(makeCall{dir: "/src"}, "none")
	require.Empty(t, got)
	require.False(t, all, "no rule names it")
}

// TestMakerLines_own: the variables of one target (§6.11), as GNU make 4.3 has the same files: each want is what it prints.
func TestMakerLines_own(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ file, goal, want string }{
		"set before its line":                     {"B = $(A)x\nA = 1\nt: A ?= 2\nA = 3\nt:\n\t@echo $(A) $(B)", "t", "3 3x"},
		"not set before its line":                 {"t: A ?= 2\nA = 3\nt:\n\t@echo $(A)", "t", "2"},
		"in what it needs":                        {"A = 1\nt: A = 2\nt: u\nu:\n\t@echo $(A)", "t", "2"},
		"another needs it first":                  {"A = 1\nt: A = 2\nall: u t\nt: u\nu:\n\t@echo $(A)", "all", "1"},
		"added, replaced where it is read":        {"A := 1\nt: A += $(B)\nt: B = 2\nt:\n\t@echo $(A)", "t", "1 2"},
		"added to one that nothing sets":          {"A := $(B)\nt: A += 2\nt:\n\t@echo $(A)", "t", "2"},
		"added twice":                             {"A := 1\nt: A += 2\nt: A += 3\nt:\n\t@echo $(A)", "t", "1 2 3"},
		"in a variable of the file":               {"B = $(A)x\nA = 1\nt: A = 2\nt:\n\t@echo $(B)", "t", "2x"},
		"replaced at its line, by who needs it":   {"A = 1\nt: A = 2\nt: u\nu: B := $(A)\nu:\n\t@echo $(B)", "t", unsaid}, // 1
		"replaced at its line, by the file after": {"A = 1\nt: B := $(A)\nA = 2\nt:\n\t@echo $(B)", "t", unsaid},          // 1
	} {
		f := &makeFile{}
		for i, l := range strings.Split(c.file, "\n") {
			at := startPlace{path: "Makefile", line: uint32(i + 1)}
			if text, ok := strings.CutPrefix(l, "\t"); ok {
				last := &f.targets[len(f.targets)-1]
				last.recipe = append(last.recipe, makeLine{text: text, at: at})
				continue
			}
			target, rest, ruled := strings.Cut(l, ": ")
			if !ruled {
				rest = strings.TrimSuffix(l, ":")
			}
			words := strings.SplitN(rest, " ", 3)
			switch {
			case len(words) == 3 && strings.HasSuffix(words[1], "="):
				v := makeVariable{name: words[0], op: words[1], value: words[2], at: at}
				if ruled {
					f.targets = append(f.targets, makeTarget{name: target, at: at, variables: true, own: []makeVariable{v}})
				} else {
					f.variables = append(f.variables, v)
				}
			case ruled:
				f.targets = append(f.targets, makeTarget{name: target, at: at, needs: strings.Fields(rest)})
			default:
				f.targets = append(f.targets, makeTarget{name: rest, at: at})
			}
		}
		m := newMaker(f, makeCall{dir: "/src"})
		lines, all := m.lines(c.goal)
		require.True(t, all, name)
		require.Len(t, lines, 1, name)
		require.Equal(t, "echo "+c.want, lines[0].text, name)
		require.Equal(t, c.want == unsaid, len(m.unfollowed) > 0, name)
	}
}

// TestMakerVariable: one variable by what the file says of it.
func TestMakerVariable(t *testing.T) {
	t.Parallel()
	for want, vs := range map[string][]makeVariable{
		"a b":  {{name: "V", op: "=", value: "a"}, {name: "V", op: "+=", value: "b"}},
		"/d/x": {{name: "V", op: "=", value: "$(CURDIR)/x"}},
		"late": {{name: "V", op: "=", value: "$(W)"}, {name: "W", op: "=", value: "late"}},
		"$X":   {{name: "V", op: "=", value: "a"}, {name: "V", op: "=", value: "b", when: true}},
		"$X/a": {{name: "V", op: "=", value: "$(dir $(W))/a"}},
		"$X b": {{name: "V", op: "=", value: "$(V) b"}},
		"":     {{name: "W", op: "=", value: "a"}},
	} {
		require.Equal(t, want, newMaker(&makeFile{variables: vs}, makeCall{dir: "/d"}).variable("V"), "%v", vs)
	}
	included := &makeFile{unread: []startPlace{{path: "Makefile", line: 1}}}
	require.Equal(t, "$X", newMaker(included, makeCall{dir: "/d"}).variable("V"))
}
