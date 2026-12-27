package link

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestStepsGrowLinearly: what following the steps of a job costs, and the rows it stores, grow with the steps, whatever the
// ones before each leave open: commands that may write any file, actions and variables no file says, actions of the repository that
// use one another.
func TestStepsGrowLinearly(t *testing.T) {
	t.Parallel()
	followed := func(n int) (cost, rows int) {
		x := scriptedCheckout(nil)
		x.runner = &catalog.RunnerRule{Workspace: catalog.RunnerPath{Variable: "WORK"}, Files: []catalog.RunnerPath{{Variable: "SETS"}, {Variable: "PATHS"}},
			Sets: "SETS", Paths: "PATHS", Prints: "say", Shells: []string{"sh"}, ActionFiles: []string{"act"}, Inputs: "in.", Own: "./", Same: "$/", Images: "image:", Nested: 9, Main: "main", Post: "post", Program: "run",
			Writers: []string{"write"}, Forks: []string{"fork"}, Types: "types", OfPulls: []string{"pull"}, Marked: []string{"marked"}, Called: "call", Levels: 9, Declared: "takes.", InputDefault: "else", InputType: "kind", InputTruth: "yes", Shared: []string{"run"}, Regardless: []string{"always"}, Hosted: []string{"own-"}, EventName: "event", Repository: "here", Heads: []catalog.RunnerHead{{Name: "head"}}, Identity: "id"}
		x.actions = []catalog.ActionRule{{Name: "a/checkout", Versions: []string{"v1"}, Checkout: &catalog.CheckoutForm{}}}
		step := func(i int, role model.KeyRole, text string) *startPart {
			at := startPlace{path: "w", line: uint32(i + 1)}
			return &startPart{row: uint32(i + 2), at: at, said: map[model.KeyRole]startWord{role: {text: text, exact: true, at: at}}}
		}
		j := &startJob{path: "w", file: &startPart{}, job: &startPart{row: 1}, steps: []*startPart{step(0, model.KeyRunUses, "a/checkout@v1")}}
		x.files.acts = map[string]*startAction{}
		for d := range 4 { // each uses the next one twice
			p := fmt.Sprintf("d%d/act", d)
			next := fmt.Sprintf("./d%d", d+1)
			x.tree.files[p] = true
			x.files.acts[p] = &startAction{file: &startPart{}, steps: []*startPart{step(1, model.KeyRunUses, next), step(2, model.KeyRunUses, next), step(3, model.KeyRunCommand, "ld x")}}
		}
		for i := 1; i <= n; i += 3 {
			if i%30 == 1 {
				j.steps = append(j.steps, step(i, model.KeyRunUses, "./d0"))
			}
			j.steps = append(j.steps, step(i, model.KeyRunUses, fmt.Sprintf("b/%d@v1", i)), step(i+1, model.KeyRunCommand, "get >> $SETS"), step(i+2, model.KeyRunCommand, "ld x"))
		}
		r := &model.StartRecord{}
		require.NoError(t, x.job(context.Background(), r, model.NewInterner(&r.Strings), j))
		require.Len(t, r.Starts.Path, (n+2)/3+n/30*15, "each ld x is found, and those of the 15 actions a use of the first leads through")
		return x.files.followed, len(r.Gaps.Path) + len(r.Commands.Path)
	}
	cost, rows := followed(600)
	cost2, rows2 := followed(1200)
	require.Less(t, float64(cost2), 2.5*float64(cost), "%d then %d", cost, cost2)
	require.Less(t, float64(rows2), 2.2*float64(rows), "%d then %d", rows, rows2)
}

// TestCalledWorkflowsAreBounded: workflows that each call the next one twice are followed as often as startWays and scriptRuns say, and the
// answer says that there is more.
func TestCalledWorkflowsAreBounded(t *testing.T) {
	t.Parallel()
	x := scriptedCheckout(nil)
	x.runner = &catalog.RunnerRule{Own: "./", Same: "$/", Called: "call", Levels: 20}
	job := func(i int, text string) *startJob {
		p := fmt.Sprintf("w%d", i)
		at := startPlace{path: p, line: 1}
		part := &startPart{row: 1, at: at, said: map[model.KeyRole]startWord{model.KeyRunUses: {text: text, at: at}}}
		return &startJob{path: p, file: &startPart{events: []string{"call"}}, job: part, steps: []*startPart{part}}
	}
	for i := range 15 {
		x.tree.files[fmt.Sprintf("w%d", i)] = true
		x.files.jobs = append(x.files.jobs, job(i, fmt.Sprintf("./w%d", i+1)), job(i, fmt.Sprintf("./w%d", i+1)))
	}
	x.files.jobs[0].file.events = []string{"write"}
	x.files.jobs[1].file.events = []string{"write"}
	of := x.origins(x.files.jobs[28], nil)
	require.Len(t, of, startWays+1)
	require.True(t, of[startWays].more)
	x.files.jobs[0].file.events = []string{"call"}
	r := &model.StartRecord{}
	require.NoError(t, x.job(context.Background(), r, model.NewInterner(&r.Strings), x.files.jobs[0]))
	require.LessOrEqual(t, x.called, 2*scriptRuns)
	read := ""
	for _, g := range r.Gaps.Read {
		read += r.Strings.At(g)
	}
	require.Contains(t, read, "more workflows than are followed")
}
