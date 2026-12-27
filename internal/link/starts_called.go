package link

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// startCall is a job's call of a workflow of the repository: what it hands the jobs of that. Its variables, directory and shell it does not.
type startCall struct {
	by      *startJob
	up      *startCall // the call by which the calling job is followed, nil where it is by itself
	inputs  map[string]startInput
	secrets map[string][]string // those it hands on by name, in upper case, as jobRun.secretsIn says them
	all     bool                // it hands on every one it has
}

// startInput is an input of a called workflow: its text, with what the caller's files settle of it put in, and the secrets that holds. It is open
// where the text reads what only the caller has (its matrix, a job it needs).
type startInput struct {
	text  string
	holds []string
	open  bool
	truth bool      // it is true or false, no text
	said  startWord // as the call has it
}

// secret is what the called workflow reads as its secret name; handed is false for one it is not given, which is empty.
func (c *startCall) secret(name string) (names []string, handed bool) {
	at := strings.ToUpper(name)
	switch {
	case secretObject+at == runToken:
		return []string{runToken}, true
	case c.all && c.up != nil:
		return c.up.secret(name)
	case c.all:
		return []string{secretObject + name}, true
	case secretObject+name == anySecret:
		for _, n := range slices.Sorted(maps.Keys(c.secrets)) {
			names = append(names, c.secrets[n]...)
		}
		return append(names, runToken), true
	}
	names, handed = c.secrets[at]
	return names, handed
}

// given is the text of input name of the action the step stands in, else of the workflow, where a call says it.
func (j *jobRun) given(name string) (text string, is bool) {
	name = strings.ToLower(name)
	if j.in != nil {
		return j.in.inputs[name], true // the empty text for one neither handed nor given a default
	}
	if j.call != nil {
		in := j.call.inputs[name]
		return in.text, !in.open
	}
	return "", false
}

// callOf is the call of the workflow whose file is of by the job followed.
func (j *jobRun) callOf(of *startPart) *startCall {
	st, rule := j.j.job, j.x.runner
	c := &startCall{by: j.j, up: j.call, inputs: map[string]startInput{}, secrets: map[string][]string{}}
	put := func(name string, w startWord) {
		in := c.inputs[name]
		in.said, in.holds = w, j.secretsIn(w.text, nil)
		in.text, _ = j.expand(w.text, nil)
		in.open = false
		for rest := in.text; ; {
			e, some, closed := shellline.NextExpression(rest)
			if !closed {
				in.open = in.open || some
				break
			}
			names, _ := shellline.ExpressionNames(e.Text)
			in.open = in.open || slices.ContainsFunc(names, func(n shellline.ExpressionName) bool { return !slices.Contains(rule.Shared, n.Context) })
			rest = rest[e.To:]
		}
		c.inputs[name] = in
	}
	for key := range of.declared {
		if name, field, is := rule.Declares(key); is && field == rule.InputType {
			kind := of.declared[key].text
			c.inputs[name] = startInput{text: rule.Unsaid[kind], truth: kind == rule.InputTruth}
		}
	}
	for key, w := range of.declared {
		if name, field, is := rule.Declares(key); is && field == rule.InputDefault {
			put(name, w)
		}
	}
	for name, w := range st.inputs {
		put(name, w)
	}
	const secrets = "secrets"
	for _, h := range st.hands {
		if name, is := strings.CutPrefix(h.name, secrets+"."); is {
			c.secrets[strings.ToUpper(name)] = j.secretsIn(h.text, nil)
		}
		c.all = c.all || h.name == secrets && h.text == allHanded
	}
	return c
}

// calls follows the jobs of the workflow of the repository at text, which the job followed calls: what they start and send out it does. It returns
// the gaps that are of none of their commands.
func (j *jobRun) calls(ctx context.Context, r *model.StartRecord, in *model.Interner, st *startPart, uses startWord, text string) ([]startGap, error) {
	x := j.x
	p, _, _ := x.runner.OfRepository(text)
	p = path.Clean(p)
	jobs := x.files.jobsAt(p)
	levels, again := 2, p == j.j.path // the calling one and the called
	for c := j.call; c != nil; c = c.up {
		levels++
		again = again || p == c.by.path
	}
	unread := func(why model.Reason, read string) ([]startGap, error) {
		j.used(r, in, st, uses, model.UsedUnknown)
		return []startGap{{why, uses.at, "what the workflow " + text + " runs: " + read}}, nil
	}
	x.called++
	switch {
	case !x.tree.files[p]:
		return unread(model.ReasonConfiguration, "the repository does not hold it")
	case len(jobs) == 0 || !slices.Contains(jobs[0].file.events, x.runner.Called):
		return unread(model.ReasonConfiguration, "the file there states no jobs, or not that another workflow may call it")
	case again || levels > x.runner.Levels || x.called > scriptRuns:
		return unread(model.ReasonUnexpandedMacro, "it leads through itself, or through more workflows than are followed")
	}
	call := j.callOf(jobs[0].file)
	var gaps []startGap
	for _, job := range jobs {
		run := x.running(ctx, job)
		run.of, run.inFile, run.call = j.of, j.inFile, call
		err := run.all(func(st *startPart) error {
			more, err := run.step(ctx, r, in, st)
			gaps = append(gaps, more...)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return distinctGaps(gaps), nil
}

// jobsAt are the jobs of the workflow at p.
func (x *startFiles) jobsAt(p string) []*startJob {
	x.group()
	return x.byPath[p]
}

// group puts the jobs by what they are asked by.
func (x *startFiles) group() {
	if x.byName != nil {
		return
	}
	x.byName, x.byPath = map[[2]string]*startJob{}, map[string][]*startJob{}
	for _, j := range x.jobs {
		x.byName[[2]string{j.path, j.job.name}] = j
		x.byPath[j.path] = append(x.byPath[j.path], j)
	}
}

// startOrigin is what has a job run: an event of the workflow file, through the jobs calling the workflows down to the job's, the outermost first.
type startOrigin struct {
	event   string
	file    *startPart
	through []*startJob
	more    bool // it stands for those over startWays
}

// startWays is how many events, each by its calls, are told apart: workflows calling one another twice double them at each level.
const startWays = 1024

// String is the event, with the calls it comes through.
func (o *startOrigin) String() string {
	if len(o.through) == 0 {
		return o.event
	}
	var at []string
	for _, j := range o.through {
		w := j.job.said[model.KeyRunUses].at
		at = append(at, fmt.Sprintf("%s:%d", w.path, w.line))
	}
	return o.event + " (by " + strings.Join(at, " and ") + ")"
}

// origins are what has the job run: for the event of a workflow others call, what has each job calling it in the repository run; that event itself
// where none does. over are the workflows this one was reached from.
func (x *starter) origins(job *startJob, over []string) []startOrigin {
	var out []startOrigin
	over = append(slices.Clip(over), job.path)
	for _, event := range job.file.events {
		if event != x.runner.Called {
			out = append(out, startOrigin{event: event, file: job.file})
			continue
		}
		callers := x.callers(job.path)
		if len(callers) == 0 {
			out = append(out, startOrigin{event: event, file: job.file})
		}
		for _, c := range callers {
			if slices.Contains(over, c.path) || len(over) >= x.runner.Levels {
				continue
			}
			for _, o := range x.origins(c, over) {
				o.through = append(slices.Clip(o.through), c)
				out = append(out, o)
				if len(out) == startWays {
					return append(out, startOrigin{event: event, file: job.file, more: true})
				}
			}
		}
	}
	return out
}

// callers are the jobs of the repository calling the workflow at p.
func (x *starter) callers(p string) []*startJob {
	if x.callersOf == nil {
		x.callersOf = map[string][]*startJob{}
		for _, j := range x.files.jobs {
			if p, _, is := x.runner.OfRepository(j.job.said[model.KeyRunUses].text); is {
				at := path.Clean(p)
				x.callersOf[at] = append(x.callersOf[at], j)
			}
		}
	}
	return x.callersOf[p]
}

// handsOn reports that the calls of o give the called workflow what secret, as its file names it, holds.
func (x *starter) handsOn(o *startOrigin, secret string) bool {
	names := []string{secret}
	for _, by := range slices.Backward(o.through) {
		c := (&jobRun{x: x, j: by}).callOf(&startPart{})
		var next []string
		for _, n := range names {
			given, _ := c.secret(strings.TrimPrefix(n, secretObject))
			next = append(next, given...)
		}
		names = distinctNames(next)
	}
	return len(names) > 0
}
