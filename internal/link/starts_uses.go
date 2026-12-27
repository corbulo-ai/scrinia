package link

import (
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// The secrets a text of a workflow holds are the names its expressions give, as model.UseSecrets.Name states them, with openSecret
// for what the files do not say.
const (
	secretObject = "secrets/"
	anySecret    = secretObject + "*"            // all of them, or one an expression chooses
	runToken     = secretObject + "GITHUB_TOKEN" // the token of the run, which is github.token too
	openSecret   = "?"                           // the output of an earlier step or job
	allHanded    = "inherit"                     // of a job calling a workflow: every secret it has
)

// secretsIn are the secrets text holds, once each: those its expressions name, or get by a variable, whose secrets held gives, or
// by an input of the action of the repository it stands in.
func (j *jobRun) secretsIn(text string, held map[string][]string) []string {
	var out []string
	for {
		e, _, closed := shellline.NextExpression(text)
		if !closed {
			break
		}
		text = text[e.To:]
		names, _ := shellline.ExpressionNames(e.Text)
		for _, n := range names {
			if n.Asked {
				continue
			}
			switch n.Context {
			case "secrets":
				if n.Name == "" {
					n.Name = "*"
				}
				if j.call != nil {
					names, _ := j.call.secret(n.Name)
					out = append(out, names...)
					continue
				}
				out = append(out, secretObject+n.Name)
			case "github":
				if n.Name == "" || n.Name == "token" {
					out = append(out, runToken)
				}
			case "env":
				if n.Name != "" {
					out = append(out, held[n.Name]...)
					continue
				}
				for _, v := range slices.Sorted(maps.Keys(held)) {
					out = append(out, held[v]...)
				}
			case "inputs":
				if j.in == nil && j.call == nil {
					continue // what a person or a caller gives, which no secret can be
				}
				hands := map[string][]string{}
				if j.in != nil {
					hands = j.in.hands
				} else {
					for name, in := range j.call.inputs {
						hands[name] = in.holds
					}
				}
				if n.Name != "" {
					out = append(out, hands[strings.ToLower(n.Name)]...)
					continue
				}
				for _, v := range slices.Sorted(maps.Keys(hands)) {
					out = append(out, hands[v]...)
				}
			case "steps", "needs":
				if len(n.After) == 0 || n.After[0] == "outputs" { // else how it ended
					out = append(out, openSecret)
				}
			}
		}
	}
	return distinctNames(out)
}

func distinctNames(names []string) []string {
	var out []string
	for _, n := range names {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// holding adds to held what the variables part p sets hold.
func (j *jobRun) holding(held map[string][]string, p *startPart) {
	outer := maps.Clone(held)
	for _, v := range p.env {
		held[v.name] = j.secretsIn(v.text, outer)
	}
}

// secretsOf are the secrets each variable step st runs with holds, the inner parts' over the outer ones', as environment has them. handed are
// the variables st itself, and the steps using the actions around it, give what it uses.
func (j *jobRun) secretsOf(st *startPart) (held map[string][]string, handed []string) {
	held = map[string][]string{}
	j.holding(held, j.j.file)
	if st != j.j.job {
		j.holding(held, j.j.job)
	}
	for name, value := range j.set {
		held[name] = nil
		if value == unsaid {
			held[name] = []string{openSecret}
		}
	}
	if j.in != nil {
		maps.Copy(held, j.in.holds)
		handed = slices.Sorted(maps.Keys(j.in.holds))
	}
	if st != j.j.job {
		j.holding(held, st)
		for _, v := range st.env {
			if !slices.Contains(handed, v.name) {
				handed = append(handed, v.name)
			}
		}
	}
	return held, handed
}

// handing is what step st gives the steps of the action of the repository it uses, whose file is act: the secrets of the variables, and of the inputs
// by name in lower case, those with a default included.
func (j *jobRun) handing(act, st *startPart) (vars, inputs map[string][]string) {
	held, handed := j.secretsOf(st)
	vars, inputs = map[string][]string{}, map[string][]string{}
	for _, v := range handed {
		vars[v] = held[v]
	}
	for name, v := range act.inputs {
		inputs[name] = j.secretsIn(v.text, held)
	}
	for name, v := range st.inputs {
		inputs[name] = j.secretsIn(v.text, held)
	}
	return vars, inputs
}

// used adds to r that the step being followed runs what the reference uses of step st names by by, and the secrets it hands it.
func (j *jobRun) used(r *model.StartRecord, in *model.Interner, st *startPart, uses startWord, by model.UsedBy) {
	u, h := &r.Uses, &r.Handed
	row := uint32(len(u.In))
	u.In, u.Scope = append(u.In, in.Intern(j.inFile)), append(u.Scope, j.of.row)
	u.Path, u.Line = append(u.Path, in.Intern(uses.at.path)), append(u.Line, uses.at.line)
	u.Reference, u.By = append(u.Reference, in.Intern(withheld.Text(uses.text))), append(u.By, by)
	held, handed := j.secretsOf(st)
	add := func(key string, names []string) {
		for _, n := range names {
			h.Use, h.Name, h.Key = append(h.Use, row), append(h.Name, secretName(in, n)), append(h.Key, in.Intern(key))
		}
	}
	for _, v := range st.hands {
		names := j.secretsIn(v.text, held)
		if st == j.j.job && v.text == allHanded && v.name == strings.TrimSuffix(secretObject, "/") {
			names = []string{anySecret}
		}
		add(v.name, names)
	}
	around := map[string]bool{}
	for _, p := range []*startPart{j.j.file, j.j.job} {
		for _, v := range p.env {
			around[v.name] = true
		}
	}
	if j.call != nil { // the parts around it are not those of the job whose answer this is
		handed = slices.Sorted(maps.Keys(held))
	}
	for _, v := range handed {
		names := held[v]
		if len(names) == 0 && around[v] {
			names = []string{""} // it takes the place of theirs, and holds none
		}
		add("env."+v, names)
	}
}

// secretName is the stored name of secret n of a text.
func secretName(in *model.Interner, n string) model.StrIx {
	if n == openSecret {
		return model.NoStr
	}
	return in.Intern(n)
}

// held adds to r the secrets the variables of job j's workflow and of the job itself hold; those of the workflow with its first job.
func (x *starter) held(r *model.StartRecord, in *model.Interner, j *jobRun) {
	h := &r.Held
	outer := map[string][]string{}
	add := func(p *startPart, write bool) {
		j.holding(outer, p)
		for _, v := range p.env {
			for _, n := range outer[v.name] {
				if write {
					h.Path, h.Line = append(h.Path, in.Intern(v.at.path)), append(h.Line, v.at.line)
					h.Key, h.Name = append(h.Key, in.Intern("env."+v.name)), append(h.Name, secretName(in, n))
				}
			}
		}
	}
	add(j.j.file, x.heldOf != j.j.file)
	x.heldOf = j.j.file
	add(j.j.job, true)
}
