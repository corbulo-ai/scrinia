package link

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// startView is a run of a workflow: the event, and whether somebody who may not write to the repository caused it.
type startView struct {
	event    string
	outsider bool
}

// startHeld is whether a job or a step runs, and the condition that decides it, or leaves it open.
type startHeld struct {
	truth shellline.Truth
	by    startWord
}

// names gives the names of a condition their values in the run v; c is the condition of a step.
func (j *jobRun) names(v startView, c *startCondition) func(string) (shellline.Known, bool) {
	rule := j.x.runner
	return func(name string) (shellline.Known, bool) {
		at := strings.ToLower(name)
		switch at {
		case rule.EventName:
			return shellline.Known{Text: v.event}, true
		case rule.Repository:
			return shellline.Known{Text: "own", Named: true}, true
		}
		if catalog.OfMatrix(name) && c != nil && c.call == j.call { // else it is that of the job calling this one's workflow
			text, known := j.varied(name)
			if text == "true" || text == "false" || text == "0" { // in quotes it is a text, and counts as true
				return shellline.Known{}, false
			}
			return shellline.Known{Text: text}, known
		}
		for _, h := range rule.Heads {
			if at != h.Name && at != h.Fork {
				continue
			}
			switch {
			case !slices.Contains(h.Events, v.event):
				return shellline.Known{}, true
			case !v.outsider:
				return shellline.Known{}, false
			case at == h.Fork:
				return shellline.Known{Text: "true", Bool: true}, true
			}
			return shellline.Known{Text: "another", Named: true}, true
		}
		if c == nil {
			return shellline.Known{}, false
		}
		text, is := "", false
		input, of := strings.CutPrefix(name, rule.Inputs)
		if of && c.in == nil && c.call != nil {
			return j.handed(v, c.call, input)
		}
		if of && c.in != nil {
			text, is = c.in.inputs[strings.ToLower(input)], true
		} else if variable, of := strings.CutPrefix(name, "env."); of {
			text, is = c.env[variable]
		}
		return shellline.Known{Text: text}, is && !shellline.Varies(text)
	}
}

// handed is what input name of the workflow call calls is in the run v, where the files say it.
func (j *jobRun) handed(v startView, call *startCall, name string) (shellline.Known, bool) {
	in := call.inputs[strings.ToLower(name)]
	if !in.open && !shellline.Varies(in.text) {
		return shellline.Known{Text: in.text, Bool: in.truth}, true
	}
	if !in.truth {
		return shellline.Known{}, false
	}
	switch j.decide(in.said, v, &startCondition{call: call.up}).truth {
	case shellline.True:
		return shellline.Known{Text: "true", Bool: true}, true
	case shellline.False:
		return shellline.Known{Text: "false", Bool: true}, true
	case shellline.Undecided:
	}
	return shellline.Known{}, false
}

// decide is whether condition w holds in the run v.
func (j *jobRun) decide(w startWord, v startView, c *startCondition) startHeld {
	return startHeld{shellline.Decide(w.text, j.names(v, c)), w}
}

// both is whether two things hold together, by the condition that decides it.
func both(a, b startHeld) startHeld {
	if a.truth == shellline.False || a.truth == shellline.Undecided && b.truth != shellline.False || b.truth == shellline.True {
		return a
	}
	return b
}

// runs is whether job of the workflow, reached by call, runs in the run v: by its own condition, and those of the jobs it needs, for a job whose need was
// skipped is skipped too, unless its condition asks how that ended.
func (j *jobRun) runs(job *startJob, call *startCall, v startView) startHeld {
	k := startJobRun{job, call, v}
	if h, known := j.x.jobRuns[k]; known {
		return h
	}
	j.x.jobRuns[k] = startHeld{} // what needs itself never runs: nothing is said of it
	h := startHeld{truth: shellline.True}
	w, has := job.job.said[model.KeyRunCondition]
	if has {
		h = j.decide(w, v, &startCondition{call: call})
	}
	if !has || !shellline.AsksStatus(w.text, j.x.runner.Regardless) {
		for _, name := range job.job.after {
			need := startHeld{}
			if of := j.x.files.jobNamed(job.path, name); of != nil {
				need = j.runs(of, call, v)
			}
			h = both(h, need)
		}
	}
	j.x.jobRuns[k] = h
	return h
}

// startJobRun is a job in one kind of run.
type startJobRun struct {
	job  *startJob
	call *startCall
	in   startView
}

// jobNamed is the job name of the workflow at p, nil for none.
func (x *startFiles) jobNamed(p, name string) *startJob {
	x.group()
	return x.byName[[2]string{p, name}]
}

// holds is whether all of the conditions when hold in the run v.
func (j *jobRun) holds(when []startCondition, v startView) startHeld {
	h := startHeld{truth: shellline.True}
	for i := range when {
		h = both(h, j.decide(when[i].word, v, &when[i]))
	}
	return h
}

// outsiders is whether somebody who may not write to the repository can have p run with its credential, and why; runsFor are the events by which
// they can without it. ever is false where no event has it run.
func (j *jobRun) outsiders(p *startPublish) (use model.OutsiderUse, why string, runsFor []string, ever bool) {
	rule := j.x.runner
	var may, open, writers, forks, held []string
	says := func(h startHeld) string { return fmt.Sprintf("if: %s (%s:%d)", h.by.text, h.by.at.path, h.by.at.line) }
	used := map[int]bool{} // the logins some run of it has
	secret := false        // it has a credential, or may have
	first := j.j           // whose events have it run
	for c := j.call; c != nil; c = c.up {
		first = c.by
	}
	origins := j.x.origins(first, nil)
	for i := range origins {
		o := &origins[i]
		event, as := o.event, o.String()
		runs := func(outsider bool) startHeld {
			v := startView{event, outsider}
			h := both(j.holds(p.when, v), j.runs(j.j, j.call, v))
			for c := j.call; c != nil; c = c.up {
				h = both(h, j.runs(c.by, c.up, v))
			}
			for _, by := range o.through {
				h = both(h, j.runs(by, nil, v))
			}
			return h
		}
		all := runs(false)
		if all.truth == shellline.False {
			if !slices.Contains(rule.Writers, event) && !slices.Contains(rule.Forks, event) {
				held = append(held, as+" is held back by "+says(all))
			}
			continue
		}
		ever = true
		with, empty := false, false // in a run by this event an outsider causes
		some := false               // a login that is known may have been made
		for i, l := range p.with {
			// a fork's run holds no secret: a step that is not followed has none to log in with in the place of a login held back
			if l.other && (some || len(p.with) > 1 && slices.Contains(rule.Forks, event)) || j.holds(l.when, startView{event, false}).truth == shellline.False {
				continue
			}
			some = true
			if used[i] = true; !l.some() {
				continue
			}
			secret = true
			if j.holds(l.when, startView{event, true}).truth == shellline.False {
				continue
			}
			if len(l.gaps) > 0 || slices.ContainsFunc(l.with, func(w startCredential) bool { return w.kind != model.CredentialSecret || j.x.handsOn(o, w.name) }) {
				with = true
			} else {
				empty = true
			}
		}
		if event == rule.Called {
			why := ": no workflow of the repository calls it"
			if o.more {
				why = ": more jobs lead to it than are followed"
			}
			open = append(open, as+why)
			continue
		}
		if slices.Contains(rule.Writers, event) {
			writers = append(writers, as)
			continue
		}
		theirs := runs(true)
		fork := slices.Contains(rule.Forks, event)
		switch {
		case theirs.truth == shellline.False:
			held = append(held, as+" is held back by "+says(theirs))
		case fork || !with:
			runsFor = distinctNames(append(runsFor, event))
			switch {
			case fork && with:
				forks = append(forks, as)
			case fork:
			case empty:
				held = append(held, as+": that job hands the workflow no such secret")
			default:
				held = append(held, as+": such a run is given no credential, by the condition of the step that logs in")
			}
		default:
			why := as
			if types := rule.Awaits(event, o.file.filters[event]); len(types) > 0 {
				why += ", for a pull request of anybody once somebody who may (triage) has it " + strings.Join(types, " or ")
			}
			if theirs.truth == shellline.Undecided && theirs.by.text != "" {
				why += ", " + says(theirs)
			}
			may = append(may, why)
		}
	}
	if len(origins) == 0 {
		ever = true
		open = append(open, "no event of the workflow is known")
	}
	var with []startLogin
	for _, i := range slices.Sorted(maps.Keys(used)) {
		with = append(with, p.with[i])
	}
	if len(origins) == 0 {
		with = slices.Clone(p.with)
		if len(with) > 1 {
			with = slices.DeleteFunc(with, func(l startLogin) bool { return l.other })
		}
		secret = slices.ContainsFunc(with, func(l startLogin) bool { return l.some() })
	}
	p.with = with
	if !secret {
		return model.OutsiderNone, "", runsFor, ever
	}
	if len(may) > 0 {
		return model.OutsiderMay, strings.Join(may, "; "), runsFor, ever
	}
	for _, l := range with {
		for _, w := range l.with {
			if w.kind == model.CredentialText {
				open = append(open, fmt.Sprintf("a credential is a text of the file (%s:%d)", w.at.path, w.at.line))
			}
		}
		if len(l.gaps) > 0 {
			open = append(open, "with what it identifies itself is not known")
		}
	}
	if label, own := j.hosted(); !own {
		open = append(open, "the runner "+label+" is not known to be one of the service's own, and may keep what an earlier run left")
	}
	if len(open) > 0 {
		return model.OutsiderUnknown, strings.Join(distinctNames(open), "; "), runsFor, ever
	}
	var no []string
	if len(writers) > 0 {
		no = append(no, strings.Join(writers, ", ")+": only by somebody who may write")
	}
	if len(forks) > 0 {
		no = append(no, strings.Join(forks, ", ")+": a run for a fork is given no secret")
	}
	return model.OutsiderNo, strings.Join(append(no, held...), "; "), runsFor, ever
}
