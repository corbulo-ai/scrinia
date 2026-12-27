package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// RunnerRule is what the service that runs a workflow of steps gives each of them, by its documentation. An
// expression is named as it stands between ${{ and }}, without the spaces around it.
type RunnerRule struct {
	// Workspace is the variable and the expression for the directory the steps work in.
	Workspace RunnerPath
	// Action is the directory of the action a step is a part of.
	Action RunnerPath
	// ActionFiles are the names of the file that says what an action is, the first one found, Inputs what the expressions for
	// its inputs begin with, and Nested how many actions one inside the other are run.
	ActionFiles []string
	Inputs      string
	Own         string // what the reference to an action in the workspace, or a workflow of the repository, begins with
	Same        string // and one to either in the repository as the run has it, whatever the workspace holds
	Images      string // what a reference to an image begins with
	Nested      int
	// Main and Post are what an action that is a program names the file it runs in its step, and the one it runs after the
	// job's last step: Program runs it, in the workspace, and is the runner's own.
	Main, Post, Program string
	// Files are other paths of the runner, none of them below the workspace. What is written to Sets sets variables for the
	// steps after it, to Paths adds directories programs are looked for in.
	Files       []RunnerPath
	Sets, Paths string // each the variable of one of Files
	Prints      string // the command that prints its words: what it writes to one of Files is known
	// Plain are the expressions whose value, whoever starts the run, holds no space and nothing that ends a command or begins
	// another: letters, digits and -._/, the : of an address, the [ ] of an app's name (dependabot[bot]). The value of any other may.
	Plain []string
	// ImageInputs are the inputs that name images, one on each line or between commas, which an action builds, or has another build.
	ImageInputs []ActionImages
	// Shells are the shells the lines of a step are read as; a runner whose labels have one of Unread in them gives them to
	// another where no shell is stated, one with one of Systems to one of Shells.
	Shells, Systems, Unread []string
	// Writers are the events only somebody with the right to write to the repository can cause. A pull request from a fork causes one of Forks:
	// that run gets no secret and a token that only reads. Any other event an outsider may cause, and its run has the workflow's secrets.
	Writers, Forks []string
	// Marked are the types of a pull request's events that take the right to triage (Types is the filter that names them), of the events OfPulls:
	// one limited to them runs for an outsider's pull request, but only once somebody with that right has marked it.
	Types           string
	OfPulls, Marked []string
	// Called is the event of a workflow another one calls, Levels how many are run one through the other, the first counted. The keys of an input it
	// declares begin with Declared, then its name, then InputDefault or InputType; one neither given nor with a default is what Unsaid has for its
	// type, or empty. InputTruth is the type that is true or false. Shared are the contexts of expressions that say the same in both workflows.
	Called                                        string
	Levels                                        int
	Declared, InputDefault, InputType, InputTruth string
	Unsaid                                        map[string]string
	Shared                                        []string
	Regardless                                    []string // the functions with which a condition holds although what went before was skipped or failed
	Hosted                                        []string // what the service's own runners' labels begin with, a version after it
	Sizes                                         []string // and may end with, after the version
	// EventName, Repository and those of Heads are the expressions for the event, the repository, and the one a pull request or a run is from.
	EventName, Repository string
	Heads                 []RunnerHead
	Settled               []string // the expressions that say no more than which repository it is
	Identity              string   // the right to ask for a token that says which run it is
	Grants                []string // the values that give a right
	Source                string
}

// ActionImages is an input of the action Action naming images. AnyTag: it names them without their tags, which others decide.
type ActionImages struct {
	Action, Input string
	AnyTag        bool
}

// RunnerPath is a path of the runner: the variable and the expression ("" for none) that hold it.
type RunnerPath struct{ Variable, Expression string }

// ActionRule is what an action that is no part of the repository does to the steps after it, by its sources in the versions
// Versions. A step that names another version of it, or a branch, is not read by the rule.
type ActionRule struct {
	Name     string            // owner/repository, a directory of it after that
	Versions []string          // what a tag it holds for is, or begins with before a point ("v4" for v4.2.1)
	Releases map[string]string // the tag of each commit that is a release of the action
	Checkout *CheckoutForm
	// Outside says that the action runs nothing of the repository and writes no file of the workspace, but below the directories
	// Writes. A step that gives one of the inputs Elsewhere has it write to others too, and is not read by the rule.
	Outside           bool
	Writes, Elsewhere []string
	Sets              []string // the variables it sets for the steps after it
	// SetsGiven are those it sets where the input SetsWith is given. A directory it adds to those programs are looked for in
	// lies outside the workspace: it takes nothing from what a directory of the workspace, added before, leaves open.
	SetsGiven []ActionSet
	SetsWith  string
	Source    string
}

// ActionSet is a variable an action sets: File is the file it names, below a directory a variable of the runner holds
// ("RUNNER_TEMP/x"), "" where the sources do not say the value.
type ActionSet struct{ Name, File string }

// CheckoutForm is an action that puts the files of a repository into the workspace, in place of what stood there.
type CheckoutForm struct {
	Path, Repository, Version string   // the inputs: the directory below the workspace, another repository, a version of it
	Keeps                     string   // the input that, set to false, leaves what stood there
	Own                       []string // the expressions for the repository the workflow is of
	Same                      []string // those for the version the run is for
}

// Reads reports whether the rule holds for the version ref of its action; known is false for a commit that is of no release
// listed, for which the rule is taken to hold.
func (a *ActionRule) Reads(ref string) (reads, known bool) {
	if tag, is := a.Releases[ref]; is {
		ref = tag
	} else if hexadecimal(ref, commitLength) {
		return true, false
	}
	return slices.ContainsFunc(a.Versions, func(v string) bool { return ref == v || strings.HasPrefix(ref, v+".") }), true
}

// commitLength is how long the name of a commit is, in hexadecimal digits.
const commitLength = 40

func hexadecimal(text string, digits int) bool {
	return len(text) == digits && strings.Trim(text, "0123456789abcdef") == ""
}

// NamedBy is what reference, one to code from outside the repository, names that code by. A shortened commit is a name: the runner
// looks for a tag or a branch of it.
func (r *RunnerRule) NamedBy(reference string) model.UsedBy {
	at := strings.LastIndexByte(reference, '@')
	if at < 0 {
		return model.UsedName
	}
	ref := reference[at+1:]
	if strings.HasPrefix(reference, r.Images) {
		if digest, is := strings.CutPrefix(ref, "sha256:"); is && hexadecimal(digest, 64) {
			return model.UsedDigest
		}
		return model.UsedName
	}
	if hexadecimal(ref, commitLength) {
		return model.UsedCommit
	}
	return model.UsedName
}

func (a *ActionRule) validate() error {
	if strings.Count(a.Name, "/") < 1 || a.Name != strings.ToLower(a.Name) || a.Source == "" {
		return fmt.Errorf("action rule %q: a name owner/repository in lower case, and its source", a.Name)
	}
	if len(a.Versions) == 0 || (a.SetsWith == "") != (len(a.SetsGiven) == 0) {
		return fmt.Errorf("action rule %q: the versions it holds for, and the input that has it set variables", a.Name)
	}
	if a.Checkout == nil && !a.Outside {
		return fmt.Errorf("action rule %q says nothing the action does", a.Name)
	}
	return nil
}

func (r *RunnerRule) validate() error {
	of := func(name string) bool {
		return slices.ContainsFunc(r.Files, func(f RunnerPath) bool { return f.Variable == name })
	}
	if r.Source == "" || r.Workspace.Variable == "" || !of(r.Sets) || !of(r.Paths) || r.Prints == "" || len(r.Shells) == 0 || len(r.ActionFiles) == 0 || r.Own == "" || r.Same == "" || r.Images == "" || r.Nested == 0 || r.Main == "" || r.Post == "" || r.Program == "" ||
		len(r.Writers) == 0 || len(r.Forks) == 0 || r.Types == "" || len(r.OfPulls) == 0 || len(r.Marked) == 0 || r.Called == "" || r.Levels == 0 || r.Declared == "" || r.InputDefault == "" || r.InputType == "" || r.InputTruth == "" || len(r.Shared) == 0 || len(r.Regardless) == 0 || len(r.Hosted) == 0 || r.EventName == "" || r.Repository == "" || len(r.Heads) == 0 || r.Identity == "" {
		return errors.New("a runner rule names its workspace, files, shells, the file of an action and its programs, its events and runners, and source")
	}
	return nil
}

// RunnerHead are the expressions for the repository the change or the run of an event of Events comes from: its Name, and whether it is a
// Fork. They are empty for any other event.
type RunnerHead struct {
	Events     []string
	Name, Fork string
}

// OfRepository reports that ref names an action or a workflow of the repository itself, and at which path of it, as it is written.
func (r *RunnerRule) OfRepository(ref string) (p string, same, is bool) {
	if p, is = strings.CutPrefix(ref, r.Same); is {
		return p, true, true
	}
	p, is = strings.CutPrefix(ref, r.Own)
	return p, false, is
}

// Declares reads key, of an entry of a workflow, as a field of an input it declares for those calling it; name is in lower case.
func (r *RunnerRule) Declares(key string) (name, field string, is bool) {
	rest, is := strings.CutPrefix(key, r.Declared)
	if !is {
		return "", "", false
	}
	name, field, is = strings.Cut(rest, ".")
	return strings.ToLower(name), field, is
}

// Awaits are the types by which event, limited by filters, starts a run for a pull request, where somebody who may triage has to cause each; none
// where the pull request alone starts one.
func (r *RunnerRule) Awaits(event string, filters []string) []string {
	if !slices.Contains(r.OfPulls, event) {
		return nil
	}
	var types []string
	for _, f := range filters {
		name, value, _ := strings.Cut(f, ": ")
		if name != r.Types {
			continue
		}
		if !slices.Contains(r.Marked, value) {
			return nil
		}
		types = append(types, value)
	}
	return types
}

// Identifies reports that the right key (permissions.id-token, or permissions for all of them), with value, lets a run ask for a token that says which run it is.
func (r *RunnerRule) Identifies(key, value string) bool {
	_, right, one := strings.Cut(key, ".")
	return slices.Contains(r.Grants, value) && (!one || right == r.Identity)
}

// Hosts reports that the label names a runner of the service itself.
func (r *RunnerRule) Hosts(label string) bool {
	for _, system := range r.Hosted {
		rest, is := strings.CutPrefix(strings.ToLower(label), system)
		if !is {
			continue
		}
		size, latest := strings.CutPrefix(rest, "latest")
		if !latest {
			size = strings.TrimLeft(rest, "0123456789.")
		}
		return (latest || size != rest) && (size == "" || slices.Contains(r.Sizes, size))
	}
	return false
}

// StartRules are the rules by which what the programs of configuration files start is followed.
type StartRules struct {
	Commands []CommandRule
	Runner   *RunnerRule // nil: no workflow is followed
	Actions  []ActionRule
	// Publishes: nil where no rule says what a workflow sends out
	Publishes *PublishRules
	Secrets   withheld.Options // the options a command gives a secret by: what is stored of a command names none
}

// StartRules are those of the catalogue, in its order.
func (c *Catalog) StartRules() StartRules {
	out := StartRules{Commands: c.CommandRules(), Secrets: c.CommandOptions()}
	for _, p := range c.pkgs {
		if p.Runner != nil {
			out.Runner = p.Runner
		}
		out.Actions = append(out.Actions, p.Actions...)
		if p.Publishes != nil {
			out.Publishes = p.Publishes
		}
	}
	return out
}
