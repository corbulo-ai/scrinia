package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/bindings"
)

// The rules that the program has (verification.RuleFiles): "prove rule <number>" is one of them, "prove rules" all.
const (
	oneRule  = "rule"
	allRules = "rules"
)

// notChecked stands for the result of a location that has none.
const notChecked = "not checked"

// ofRules says whether what is to be verified are rules that the program has.
func ofRules(row string) bool {
	return row == allRules || row == oneRule || strings.HasPrefix(row, oneRule+" ")
}

// ruleNamed is the rule of "rule <number>".
func ruleNamed(all []verification.RuleFile, row string) (verification.RuleFile, error) {
	number := strings.TrimSpace(strings.TrimPrefix(row, oneRule))
	n, err := strconv.Atoi(number)
	at := slices.IndexFunc(all, func(r verification.RuleFile) bool { return r.Number == n })
	if err == nil && at < 0 {
		every, err := verification.MapRules()
		if err != nil {
			return verification.RuleFile{}, err
		}
		if n >= 1 && n <= len(every) {
			return verification.RuleFile{}, fmt.Errorf("rule %d is built in and has no file: %s %s runs it", n, proveCommand, strings.Join(every[n-1].Targets, " or "))
		}
	}
	if err != nil || at < 0 {
		return verification.RuleFile{}, fmt.Errorf("rule %q: there is no such rule: there are %d with a file, with numbers from %d to %d", number, len(all), all[0].Number, all[len(all)-1].Number)
	}
	return all[at], nil
}

// rulesFit refuses a rule that does not exist, before a generation is held for it.
func rulesFit(command string) error {
	row := command
	if of, is := proves(command); is {
		row = of
	} else if of, is := models(command); is {
		row = of
	}
	if row == allRules && row != command {
		if _, is := models(command); is {
			return errors.New("model takes one rule: model rule <number>")
		}
	}
	if !ofRules(row) {
		return nil
	}
	all, err := verification.RuleFiles()
	if err == nil && row != allRules {
		_, err = ruleNamed(all, row)
	}
	return err
}

func runRules(ctx context.Context, o options, pin *held.Pin, kept *readcmd.Answers, row, scratch string, to io.Writer) int {
	all, err := verification.RuleFiles()
	if err != nil {
		program.Tell("prove:", err)
		return readcmd.ExitFault
	}
	if row == allRules {
		return runEachRule(ctx, o, all, to, func(ctx context.Context, r verification.RuleFile) ruleRun {
			start := time.Now()
			is := runInShort(ctx, o, pin, r, scratch)
			is.Seconds = max(0.1, time.Since(start).Seconds())
			return is
		})
	}
	r, err := ruleNamed(all, row)
	if err != nil {
		program.Tell(err)
		return readcmd.ExitRefused
	}
	text := fmt.Sprintf("rule %d: %s\n", r.Number, r.Text)
	if r.Names != "" && len(o.names) == 0 {
		says, err := foreign(r)
		if err != nil {
			program.Tell("prove:", err)
			return readcmd.ExitFault
		}
		text += says
	}
	if r, err = withNames(r, o.names); err != nil {
		program.Tell(err)
		return readcmd.ExitRefused
	}
	if r.Kind == verification.ByGraph {
		text += "this rule is answered by the graph, and no model is run\n"
	}
	if err := writeAs(o, to, r, text); err != nil {
		program.Tell("prove: writing it:", err)
		return readcmd.ExitFault
	}
	if r.Kind == verification.ByGraph {
		return runDocument(ctx, o, pin, kept, r.Document, to)
	}
	return runProve(ctx, o, pin, r.Document, scratch, to)
}

// runDocument answers the document as the graph does and writes the answer.
func runDocument(ctx context.Context, o options, pin *held.Pin, kept *readcmd.Answers, document string, to io.Writer) int {
	cfg, err := readcmd.Asked(pin, "", kept)
	if err != nil {
		program.Tell(err)
		return readcmd.ExitFault
	}
	cfg.Written, cfg.RefuseAbsent = true, o.typed
	form := gql.Text
	if o.JSON {
		form = gql.JSON
	}
	out, err := gql.Run(ctx, cfg, document, form)
	kept.Ended()
	return program.Answered(to, out, err)
}

// ruleRun is what came of one rule, in short.
type ruleRun struct {
	Rule int                   `json:"rule"`
	Kind verification.RuleKind `json:"kind"`
	// Results are of a proof how many locations have which result, those without one among them (notChecked).
	Results map[string]int `json:"results,omitempty"`
	Rows    int            `json:"rows"` // of a proof the locations, of the others what the graph gave
	// More says of the lists that may have more rows than were looked at why.
	More  []string `json:"more,omitempty"`
	Error string   `json:"error,omitempty"`
	// Seconds is how long the rule took, reading the code for it included; 0: not measured.
	Seconds float64 `json:"seconds,omitempty"`
}

// runInShort runs the rule as "prove rule" does, and keeps of it what fits a line.
func runInShort(ctx context.Context, o options, pin *held.Pin, r verification.RuleFile, scratch string) ruleRun {
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(-1)) // a proof leaves room for its engines, which the next rule may not have
	out := ruleRun{Rule: r.Number, Kind: r.Kind}
	failed := func(err error) ruleRun {
		toldPanic(err)
		out.Error = strings.Join(strings.Fields(err.Error()), " ") // it has one line
		return out
	}
	if r.Kind == verification.ByGraph {
		ask, err := asker(proveCommand, pin, readcmd.NewRoom(pin.ClaimLeft), time.Now)(fmt.Sprintf("rule %d", r.Number))
		if err != nil {
			return failed(err)
		}
		if out.Rows, out.More, err = bindings.CountRows(ctx, bindings.Ask(ask), r.Document); err != nil {
			return failed(err)
		}
		return out
	}
	lim, prover, err := proverOf(o, pin, r.Document, scratch, &slowest{now: time.Now})
	if err != nil {
		return failed(err)
	}
	p, err := proveModels(ctx, lim, prover, pin.Generation().Generation, r.Document, func(u unchecked) {
		for _, w := range u.Without {
			if w.Row.Type == bindings.ListType {
				out.More = append(out.More, w.Row.Name+": "+w.Why)
			}
		}
	}, nil)
	if err != nil {
		return failed(err)
	}
	out.Rows, out.Results = len(p.Rules), map[string]int{}
	for _, j := range p.Rules {
		out.Results[cmp.Or(string(j.Status), notChecked)]++
	}
	if p.failed > 0 {
		return failed(fmt.Errorf("%d rows were not checked because making their model failed", p.failed))
	}
	return out
}

// resultsShown are the results that a line has even where no location has them.
var resultsShown = []string{string(verification.Safe), string(verification.SafeIf), string(verification.Broken), string(verification.NotFinished)}

func (r ruleRun) text() string {
	var says []string
	switch {
	case r.Rows > 0 && r.Kind == verification.ByGraph:
		says = append(says, fmt.Sprintf("%d rows", r.Rows))
	case r.Rows > 0:
		for _, is := range resultsShown {
			says = append(says, fmt.Sprintf("%d %s", r.Results[is], is))
		}
		for _, is := range slices.Sorted(maps.Keys(r.Results)) {
			if !slices.Contains(resultsShown, is) {
				says = append(says, fmt.Sprintf("%d %s", r.Results[is], is))
			}
		}
	case r.Error != "":
	case r.Kind == verification.ByGraph:
		says = append(says, "no rows")
	default:
		says = append(says, "no locations")
	}
	if len(r.More) > 0 {
		var lists []string
		for _, m := range r.More {
			if list, _, _ := strings.Cut(m, ":"); !slices.Contains(lists, list) {
				lists = append(lists, list)
			}
		}
		says = append(says, "there may be more of "+strings.Join(lists, " and "))
	}
	if r.Error != "" {
		says = append(says, "failed: "+r.Error)
	}
	if r.Seconds > 0 {
		says = append(says, fmt.Sprintf("%.1f s", r.Seconds))
	}
	return fmt.Sprintf("%d %s: %s\n", r.Rule, r.Kind, strings.Join(says, ", "))
}

// rulesSum is what came of all rules: each is counted once.
type rulesSum struct {
	Rules       int `json:"rules"`
	WithResult  int `json:"withResult"`
	NoLocations int `json:"noLocations"`
	NotChecked  int `json:"notChecked,omitempty"` // they have locations, and none of these has a result
	Failed      int `json:"failed"`
	// NeedNames and NeedCallRoles are how many rules were not run, since they need the repository's own names or the table of call roles; one
	// that needs both counts for the names.
	NeedNames     int `json:"needNames,omitempty"`
	NeedCallRoles int `json:"needCallRoles,omitempty"`
}

func (s *rulesSum) add(r ruleRun) {
	s.Rules++
	switch {
	case r.Error != "":
		s.Failed++
	case r.Rows == 0:
		s.NoLocations++
	case r.Results[notChecked] == r.Rows:
		s.NotChecked++
	default:
		s.WithResult++
	}
}

func (s *rulesSum) text() string {
	text := fmt.Sprintf("%d rules: %d gave at least one result, %d had no locations, %d failed", s.Rules, s.WithResult, s.NoLocations, s.Failed)
	if s.NotChecked > 0 {
		text += fmt.Sprintf(", %d had locations of which none was checked", s.NotChecked)
	}
	if s.NeedNames > 0 {
		text += fmt.Sprintf("; %d not run, as they need names of this repository (prove rule <number> says which)", s.NeedNames)
	}
	if s.NeedCallRoles > 0 {
		text += fmt.Sprintf("; %d not run, as they need the table of call roles", s.NeedCallRoles)
	}
	return text + "\n"
}

// runEachRule writes a line for each rule as soon as it was run, one after the other, since each takes the whole width, and the sum at
// the end. One that fails does not stop the others. A rule that cannot run as it is, is only counted.
func runEachRule(ctx context.Context, o options, all []verification.RuleFile, to io.Writer, run func(context.Context, verification.RuleFile) ruleRun) int {
	sum := &rulesSum{}
	for _, r := range all {
		switch {
		case r.Names != "":
			sum.NeedNames++
			continue
		case r.CallRoles:
			sum.NeedCallRoles++
			continue
		}
		is := run(ctx, r)
		if ctx.Err() != nil {
			program.Tell(fmt.Sprintf("prove: stopped at rule %d, after %d of %d rules: %v", r.Number, sum.Rules, len(all), context.Cause(ctx)))
			return readcmd.ExitFault
		}
		sum.add(is)
		if err := writeAs(o, to, is, is.text()); err != nil {
			program.Tell("prove: writing it:", err)
			return readcmd.ExitFault
		}
	}
	if err := writeAs(o, to, sum, sum.text()); err != nil {
		program.Tell("prove: writing it:", err)
		return readcmd.ExitFault
	}
	if sum.Failed > 0 {
		return readcmd.ExitFault
	}
	return readcmd.ExitAnswered
}
