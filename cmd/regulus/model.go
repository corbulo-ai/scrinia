package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/bindings"
	"github.com/corbulo-ai/scrinia/verification/function"
	codemodel "github.com/corbulo-ai/scrinia/verification/model"
)

// modelCommand makes models of code from rows of the graph (package bindings): "model <kind>" of every candidate of a kind of
// the map, "model <kind> <name or place>" of one, and "model <document>" of the rows of any GraphQL document. It runs none.
const modelCommand = "model"

var identity = bindings.Identity{Type: gql.IdentityType, ID: gql.IdentityID, Name: gql.IdentityName, Place: gql.IdentityPlace, Key: gql.IdentityKey, In: gql.IdentityIn}

// models is what the command asks models of.
func models(command string) (of string, is bool) {
	of, is = strings.CutPrefix(command, modelCommand+" ")
	return strings.TrimSpace(of), is && strings.TrimSpace(of) != ""
}

// modelsAsked is models, for where that is the name of something else.
func modelsAsked(command string) (string, bool) { return models(command) }

// made is what the command writes.
type made struct {
	Rows int `json:"rows"`
	*bindings.Made
	// NotRead are the parts of the document that say whether something holds, with no word that says that it should: no model has them.
	NotRead []string `json:"notRead,omitempty"`
	// Judged is what the graph's answer says of each rule at each of its rows, and Unused which rules have none.
	Judged []function.Judged `json:"judged,omitempty"`
	Unused []string          `json:"unused,omitempty"`
	// ruled is of each of the last of Models, those of the rules, the place of its row in Judged.
	ruled []int
	rules []bindings.Rule
	asked []bindings.Asked
	// from tells where a value comes from, with what is already known of the code that the models are of.
	from   function.From
	values function.Values
}

// values tells what the graph knows of a value, with what is already known of the code.
type values struct {
	code *bindings.Code
	ask  func() (bindings.Ask, error)
}

func (v values) Sent(ctx context.Context, of, in codemodel.Subject) (string, error) {
	ask, err := v.ask()
	if err != nil {
		return "", err
	}
	return v.code.Sent(ctx, ask, of, in)
}

func (v values) Failure(ctx context.Context, of, in codemodel.Subject) (bool, error) {
	ask, err := v.ask()
	if err != nil {
		return false, err
	}
	return v.code.Failure(ctx, ask, of, in)
}

func runModel(ctx context.Context, o options, pin *held.Pin, of string) int {
	lim, err := capacity.Effective(o.Claim, o.Width)
	if err != nil {
		program.Tell("-claim and -width:", err)
		return readcmd.ExitRefused
	}
	if of, err = o.documentOf(of); err != nil {
		program.Tell("model:", err)
		return readcmd.ExitRefused
	}
	return writeModels(ctx, lim, o, o.asker(modelCommand, pin), pin.Generation().Generation, of, os.Stdout)
}

// writeModels makes the models and writes them: as text each when it is made, for one may take much longer than another, and as JSON all
// at the end, in the order of their rows.
func writeModels(ctx context.Context, lim *capacity.Limits, o options, asker func(part string) (verification.Ask, error), generation int, of string, to io.Writer) int {
	written := map[*codemodel.Model]bool{}
	var wrong error
	write := func(models []*codemodel.Model) {
		for _, is := range models {
			if !o.JSON && !written[is] && wrong == nil {
				written[is] = true
				_, wrong = fmt.Fprintf(to, "model %d\n%s\n", len(written), is.Text())
			}
		}
	}
	m, err := beginModels(ctx, lim, asker, generation, of, false, time.Now, bindings.Making{RowTime: o.placeTime, Ready: write})
	if err != nil {
		program.Tell("model:", err)
		return readcmd.ExitFault
	}
	write(m.Models) // those of rules, which come after the others
	if o.JSON {
		wrong = json.NewEncoder(to).Encode(m)
	} else if wrong == nil {
		_, wrong = fmt.Fprint(to, m.rest())
	}
	if wrong != nil {
		program.Tell("model: writing it:", wrong)
		return readcmd.ExitFault
	}
	if len(m.Unfinished) > 0 {
		program.Tell(fmt.Sprintf("model: %d rows have no model because there was not enough time", len(m.Unfinished)))
		return readcmd.ExitFault
	}
	if len(m.Failed) > 0 {
		program.Tell(fmt.Sprintf("model: %d rows have no model because making it failed", len(m.Failed)))
		return readcmd.ExitFault
	}
	return readcmd.ExitAnswered
}

// documentOf is what models are made of: of "rule <number>" its document, with the names that -name gives, of anything else itself.
func (o options) documentOf(of string) (string, error) {
	if !ofRules(of) {
		return of, nil
	}
	all, err := verification.RuleFiles()
	if err != nil {
		return "", err
	}
	r, err := ruleNamed(all, of)
	if err != nil {
		return "", err
	}
	if r.Kind == verification.ByGraph {
		return "", fmt.Errorf("rule %d is answered by the graph and has no model: %s rule %d", r.Number, proveCommand, r.Number)
	}
	r, err = withNames(r, o.names)
	return r.Document, err
}

func makeModels(ctx context.Context, lim *capacity.Limits, asker func(part string) (verification.Ask, error), generation int, what string, now func() time.Time) (*made, error) {
	return beginModels(ctx, lim, asker, generation, what, false, now)
}

// beginModels makes them, or where they grow what each check begins with (bindings.Made.Grow).
func beginModels(ctx context.Context, lim *capacity.Limits, asker func(part string) (verification.Ask, error), generation int, what string, grows bool, now func() time.Time, making ...bindings.Making) (*made, error) {
	ask := func() (bindings.Ask, error) {
		a, err := asker("code")
		return bindings.Ask(a), err
	}
	first, err := ask()
	if err != nil {
		return nil, err
	}
	start := now()
	out := &made{Made: &bindings.Made{}}
	var rows []bindings.Row
	if strings.ContainsRune(what, '{') {
		rows, err = out.ofDocument(ctx, first, what)
	} else {
		kind, name, _ := strings.Cut(what, " ")
		rows, err = out.ofKind(ctx, lim, asker, kind, strings.TrimSpace(name))
	}
	if err != nil {
		return nil, err
	}
	out.Rows = len(rows)
	fmt.Fprintf(events, "event model read %d rows in %d ms\n", len(rows), now().Sub(start).Milliseconds())
	start = now()
	code, err := bindings.ReadCode(ctx, first, generation)
	if err != nil {
		return nil, err
	}
	for _, is := range making {
		code.Making = is
	}
	goesOn, err := code.GoesOn(ctx, first, out.asked)
	if err != nil {
		return nil, err
	}
	for _, i := range goesOn {
		out.asked[i] = out.asked[i].Unsettled()
		out.Judged[i] = function.Judge(out.rules[out.asked[i].Rule], out.asked[i])
	}
	begun := func(row string) func(int) {
		start := now()
		return func(functions int) {
			fmt.Fprintf(events, "event model of %s: %d functions in %d ms\n", row, functions, now().Sub(start).Milliseconds())
		}
	}
	of, err := code.Models(ctx, lim, rows, identity, grows, ask, begun)
	if err != nil {
		return nil, err
	}
	ofRules, ruled, without, err := code.OfRules(ctx, lim, out.rules, out.asked, ask, begun)
	if err != nil {
		return nil, err
	}
	of.Add(ofRules)
	out.ruled = ruled
	for i, why := range without {
		out.Judged[i].NoModel(why)
	}
	out.from = func(ctx context.Context, step, in codemodel.Subject, argument int) (*codemodel.Origins, error) {
		one, err := ask()
		if err != nil {
			return nil, err
		}
		return code.Origins(ctx, one, step, in, argument)
	}
	out.values = values{code, ask}
	// That the table asks nothing of a row says nothing where a rule of the document asks something of it.
	of.Without = slices.DeleteFunc(of.Without, func(w bindings.Without) bool {
		return slices.ContainsFunc(out.Judged, func(j function.Judged) bool { return j.Row == w.Row })
	})
	of.Without = append(out.Without, of.Without...)
	out.Made = of
	fmt.Fprintf(events, "event model made %d models in %d ms, %d at once\n", len(out.Models), now().Sub(start).Milliseconds(), lim.Value(capacity.UnitWidth))
	return out, nil
}

func (m *made) ofDocument(ctx context.Context, ask bindings.Ask, document string) ([]bindings.Row, error) {
	identified, err := gql.Identified(document)
	if err != nil {
		return nil, err
	}
	if m.NotRead, err = gql.Claims(document); err != nil {
		return nil, err
	}
	rules := bindings.Rules{Mark: gql.IdentityRule, Result: gql.RuleResult, Witness: gql.RuleWitness, Gaps: gql.RuleGaps, Assumed: gql.RuleAssumed}
	of, err := gql.Rules(document)
	if err != nil {
		return nil, err
	}
	for _, r := range of {
		rules.Of = append(rules.Of, bindings.Rule(r))
	}
	rows, without, asked, err := bindings.RowsOf(ctx, ask, identified, "document", identity, rules)
	m.Without, m.rules, m.asked = without, rules.Of, asked
	used := map[int]bool{}
	for _, a := range asked {
		used[a.Rule] = true
		m.Judged = append(m.Judged, function.Judge(rules.Of[a.Rule], a))
	}
	for i, r := range rules.Of {
		if !used[i] {
			m.Unused = append(m.Unused, r.Text)
		}
	}
	return rows, err
}

func (m *made) ofKind(ctx context.Context, lim *capacity.Limits, asker func(part string) (verification.Ask, error), kind, name string) ([]bindings.Row, error) {
	found, leftOut, err := verification.ReadRows(ctx, lim, kind, name, gql.Identified, asker)
	if err != nil {
		return nil, err
	}
	for _, c := range leftOut {
		m.Without = append(m.Without, bindings.Without{Row: codemodel.Subject{Type: bindings.ListType, Name: fmt.Sprintf("%d rows", c.Count)}, Why: "no candidate of the map: " + c.Name})
	}
	var rows []bindings.Row
	for _, c := range found {
		for _, r := range c.Rows {
			rows = append(rows, bindings.Row{Query: kind + "." + r.List, Variables: r.Variables, Object: r.Object})
		}
	}
	return rows, nil
}

// text is the models one after the other, and what has none.
func (m *made) text() string {
	var b strings.Builder
	for i, is := range m.Models {
		fmt.Fprintf(&b, "model %d of %d\n%s\n", i+1, len(m.Models), is.Text())
	}
	return b.String() + m.rest()
}

// rest is what is said after the models: how many there are, and what has none.
func (m *made) rest() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d rows, %d models\n", m.Rows, len(m.Models))
	for _, no := range []struct {
		what string
		rows []bindings.Without
	}{{"without a model", m.Without}, {"failed", m.Failed}, {"not finished", m.Unfinished}} {
		why := map[string]int{}
		example := map[string]codemodel.Subject{}
		for _, w := range no.rows {
			why[w.Why]++
			if why[w.Why] == 1 {
				example[w.Why] = w.Row
			}
		}
		if no.what == "not finished" { // which they are is what has to be asked again
			for _, w := range no.rows {
				fmt.Fprintf(&b, "not finished: %s %s %s: %s\n", w.Row.Type, w.Row.Name, w.Row.Place, w.Why)
			}
			continue
		}
		for _, w := range slices.Sorted(maps.Keys(why)) {
			fmt.Fprintf(&b, "%s: %d, %s (%s %s %s)\n", no.what, why[w], w, example[w].Type, example[w].Name, example[w].Place)
		}
	}
	b.WriteString(notRead(m.NotRead))
	return b.String()
}

// notRead says of the claims of a document that no word stands at them, and how one is made a rule.
func notRead(claims []string) string {
	if len(claims) == 0 {
		return ""
	}
	return fmt.Sprintf("not read: whether something holds, asked as %s: no word says that it should. Is a rule meant, call it %s where it has to hold at every row, or %s where it may hold at none; of several %s_a, %s_b\n",
		strings.Join(claims, ", "), gql.Must, gql.Never, gql.Must, gql.Must)
}
