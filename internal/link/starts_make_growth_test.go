package link

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// TestMakeGrowth: what a call of make costs grows as its makefile does. Each shape is read at two sizes, and the bytes
// allocated are compared: twice the makefile may cost twice as much, and room for tables that double, not four times. A
// shape whose text itself doubles per level is read past makeWork, where two levels more may cost no more. The test runs
// alone: the counter is the process's.
func TestMakeGrowth(t *testing.T) {
	rules := []catalog.CommandRule{
		{Words: []string{"make"}, Targets: true, Dir: "-C", File: "-f", Source: "a tool that runs targets"},
		{Words: []string{"echo"}, Keeps: true, Source: "it prints"},
		{Words: []string{"cp"}, Writes: true, Source: "it writes its last word"},
	}
	line := func(text string) []makeLine { return []makeLine{{text: text}} }
	last := makeTarget{name: "last", recipe: line("cp a /out")}
	type shape struct {
		one, two int
		over     bool // past makeWork: the answer is what is not known
		file     func(n int) *makeFile
		more     func(n int) map[string]*makeFile // the files it includes
	}
	next := func(i int) makeInclude {
		return makeInclude{names: fmt.Sprintf("%d.mk", i), at: startPlace{line: uint32(i + 1)}}
	}
	includes := func(times int) func(n int) map[string]*makeFile { // each file the next one, so many times
		return func(n int) map[string]*makeFile {
			out := map[string]*makeFile{}
			for i := range n {
				f := &makeFile{variables: []makeVariable{{name: fmt.Sprintf("V%d", i), op: ":=", value: "x"}}}
				for range times {
					f.includes = append(f.includes, next(i+1))
				}
				out[fmt.Sprintf("%d.mk", i)] = f
			}
			out[fmt.Sprintf("%d.mk", n)] = &makeFile{variables: []makeVariable{{name: "N", op: "=", value: "a"}}}
			return out
		}
	}
	including := func(int) *makeFile {
		return &makeFile{includes: []makeInclude{next(0)}, targets: []makeTarget{{name: "all", at: startPlace{line: 9}, recipe: line("cp $(N) /out")}}}
	}
	for name, s := range map[string]shape{
		"two calls of the next level": {one: 6, two: 12, over: false, file: func(n int) *makeFile {
			f := &makeFile{targets: []makeTarget{{name: "all", recipe: append(line("$(MAKE) t0"), line("$(MAKE) t0")...)}}}
			for i := range n {
				next := fmt.Sprintf("$(MAKE) t%d", i+1)
				f.targets = append(f.targets, makeTarget{name: fmt.Sprintf("t%d", i), recipe: append(line(next), line(next)...)})
			}
			f.targets = append(f.targets, makeTarget{name: fmt.Sprintf("t%d", n), recipe: last.recipe})
			return f
		}},
		"two calls of the next level, each given its own value": {one: 14, two: 16, over: true, file: func(n int) *makeFile {
			f := &makeFile{targets: []makeTarget{{name: "all", recipe: line("$(MAKE) t0")}}}
			for i := range n {
				next := fmt.Sprintf("$(MAKE) t%d N=$(N)", i+1)
				f.targets = append(f.targets, makeTarget{name: fmt.Sprintf("t%d", i), recipe: append(line(next+"a"), line(next+"b")...)})
			}
			f.targets = append(f.targets, makeTarget{name: fmt.Sprintf("t%d", n), recipe: last.recipe})
			return f
		}},
		"a value twice the one before": {one: 24, two: 26, over: true, file: func(n int) *makeFile {
			f := &makeFile{variables: []makeVariable{{name: "V0", op: "=", value: "x"}}}
			for i := range n {
				f.variables = append(f.variables, makeVariable{name: fmt.Sprintf("V%d", i+1), op: "=", value: fmt.Sprintf("$(V%d)$(V%d)", i, i)})
			}
			f.targets = []makeTarget{{name: "all", recipe: append(line(fmt.Sprintf("echo $(V%d)", n)), last.recipe...)}}
			return f
		}},
		"variables the environment may set, a target each": {one: 200, two: 400, over: false, file: func(n int) *makeFile {
			f := &makeFile{targets: []makeTarget{{name: "all", recipe: last.recipe}}}
			for i := range n {
				f.variables = append(f.variables, makeVariable{name: fmt.Sprintf("W%d", i), op: "?=", value: "w"})
				f.targets[0].needs = append(f.targets[0].needs, fmt.Sprintf("x%d", i))
				f.targets = append(f.targets, makeTarget{name: fmt.Sprintf("x%d", i), recipe: line(fmt.Sprintf("echo $(W%d)", i))})
			}
			return f
		}},
		"variables an absent file may set, a target each": {one: 200, two: 400, over: false, file: func(n int) *makeFile {
			f := &makeFile{targets: []makeTarget{{name: "all", at: startPlace{line: 3}, recipe: last.recipe}},
				includes: []makeInclude{{names: "none.mk", optional: true, at: startPlace{line: 2}}}}
			for i := range n {
				f.variables = append(f.variables, makeVariable{name: fmt.Sprintf("W%d", i), op: "=", value: "w", at: startPlace{line: 1}})
				f.targets[0].needs = append(f.targets[0].needs, fmt.Sprintf("x%d", i))
				f.targets = append(f.targets, makeTarget{name: fmt.Sprintf("x%d", i), at: startPlace{line: 3}, recipe: line(fmt.Sprintf("echo $(W%d)", i))})
			}
			return f
		}},
		"files that include the next one":       {one: 200, two: 400, file: including, more: includes(1)},
		"files that include the next one twice": {one: 18, two: 20, over: true, file: including, more: includes(2)},
	} {
		cost := func(n int) (uint64, []startStep) {
			f := s.file(n)
			makes, files := map[string]*makeFile{"Makefile": f}, map[string]bool{"Makefile": true}
			if s.more != nil {
				for p, f := range s.more(n) {
					makes[p], files[p] = f, true
				}
			}
			x := newFollower(&tree{files: files, dirs: map[string]bool{".": true}}, &startFiles{
				makes: makes,
				stages: map[string][]*startScope{"Dockerfile": {{steps: []startStep{
					{key: "/src/", value: "."}, {key: "/src", run: &startRun{args: []string{"all"}}}}}}},
			}, "Dockerfile", ".", rules)
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			steps := x.steps(0)
			runtime.ReadMemStats(&b)
			return b.TotalAlloc - a.TotalAlloc, steps
		}
		_, _ = cost(s.one)
		one, steps := cost(s.one)
		two, _ := cost(s.two)
		var keys []string
		for _, step := range steps {
			keys = append(keys, step.key)
		}
		if s.over {
			require.Equal(t, []string{"/src/", buildstep.AnyFile}, keys, name)
			require.Contains(t, steps[1].said, "grows past what is read", name)
		} else {
			require.Contains(t, keys, "/out", name)
			require.NotContains(t, keys, buildstep.AnyFile, name)
		}
		t.Logf("%s: %d bytes at %d, %d at %d", name, one, s.one, two, s.two)
		require.LessOrEqual(t, float64(two), 3*float64(one), name)
	}
}
