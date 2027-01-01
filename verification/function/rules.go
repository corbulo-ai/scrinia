package function

import (
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/bindings"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// Judged is what is known of a rule at one row.
type Judged struct {
	Rule     string        `json:"rule"` // its name in the document
	Asks     string        `json:"asks"` // the rule as the document has it
	Row      model.Subject `json:"row"`
	Function string        `json:"function"`
	verification.Result
	// NotChecked is why nothing is said of the row; the result is then empty.
	NotChecked string `json:"notChecked,omitempty"`
	// ButWhere are the calls that would have to fail for the rule not to hold, where it holds on every other way: such a row is Broken if one does.
	ButWhere []string `json:"butWhere,omitempty"`
}

const (
	byGraph  = "the graph has every way, and that holds on each: no values were needed"
	comeBack = "the calls come back that the way goes on after"
	notTaken = "whether control can take that way with the values there: that was not looked at"
)

// Judge is what the answer of the graph says of the rule at the row, without a run.
func Judge(r bindings.Rule, a bindings.Asked) Judged {
	out := Judged{Rule: r.Name, Asks: r.Text, Row: a.Row, Function: a.In.Name, NotChecked: a.Not}
	switch {
	case a.Not != "":
		return out
	case a.Settled:
		out.Status, out.Reason = verification.Safe, byGraph
		out.RestsOn = []verification.Assumption{{Text: bindings.OnlyRaised}}
		for _, c := range a.Returns {
			out.RestsOn = append(out.RestsOn, verification.Assumption{Text: comeBack + ": " + c.Name, Places: placesOf(c.Place)})
		}
		return out
	}
	out.Status, out.Way = verification.NotFinished, a.Way
	if a.Against != "" {
		out.Missing = append(out.Missing, verification.Missing{Kind: verification.LacksWay, What: a.Against + ", as the graph has it; " + notTaken, Places: a.Way})
	}
	for _, o := range a.Open {
		what := o.Why
		if o.Read != "" {
			what += " (" + o.Read + ")"
		}
		at := slices.IndexFunc(out.Missing, func(m verification.Missing) bool { return m.What == what })
		if at < 0 {
			at, out.Missing = len(out.Missing), append(out.Missing, verification.Missing{Kind: verification.Lack(o.Reason), What: what, Ours: !o.Reason.Blank()})
		}
		if place := o.About[0].Place; place != "" && !slices.Contains(out.Missing[at].Places, place) {
			out.Missing[at].Places = append(out.Missing[at].Places, place)
		}
	}
	// What only the graph has judged fails if the blanks that it names are so, unless something of it is for the model to say.
	if a.Against == "" && len(out.Missing) > 0 && !slices.ContainsFunc(out.Missing, func(m verification.Missing) bool { return m.Ours }) {
		out.Status, out.If, out.Missing = verification.BrokenIf, []verification.If{{All: out.Missing}}, nil
		return out
	}
	if len(out.Missing) == 0 {
		out.Missing = []verification.Missing{{Kind: verification.LacksDecision, What: "the graph says neither that it holds nor why it does not know"}}
	}
	return out
}

// Run is what the run of the rule says of the row, in place of what the graph left open.
func (j *Judged) Run(c CheckedPlace) {
	j.Result = c.Result
	if j.Status != verification.BrokenIf {
		return
	}
	var calls []string
	for _, is := range j.If {
		for _, m := range is.All {
			if m.Kind != verification.LacksFailure {
				return
			}
			if !slices.Contains(calls, m.What) {
				calls = append(calls, m.What)
			}
		}
	}
	j.ButWhere = calls
}

// NoModel says that the rule could not be run at the row, so that what the graph left open stays so. That is not for anybody to find out: the
// row is not finished.
func (j *Judged) NoModel(why string) {
	if j.NotChecked != "" {
		return
	}
	for _, is := range j.If {
		j.Missing = append(j.Missing, is.All...)
	}
	j.Status, j.If = verification.NotFinished, nil
	j.Missing = append(j.Missing, verification.Missing{Kind: verification.LacksModel, What: why})
}

// Text is the row as a line, and what its result rests on or lacks below it.
func (j Judged) Text() string {
	if j.NotChecked != "" {
		return fmt.Sprintf("%s  not checked  %s (%s): %s\n", j.Row.Place, j.Function, j.Rule, j.NotChecked)
	}
	if len(j.ButWhere) > 0 {
		return fmt.Sprintf("%s  %s  %s (%s): holds, but where one of these fails: %s\n", j.Row.Place, j.Status, j.Function, j.Rule, strings.Join(j.ButWhere, ", "))
	}
	return verification.Proved{Place: j.Row.Place, Functions: []string{strings.TrimSpace(j.Function + " (" + j.Rule + ")")}, Result: j.Result}.Text()
}
