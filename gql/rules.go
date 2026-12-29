package gql

import (
	"fmt"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The words. A field that a document gives one of them for its name, or one with "_" and more behind it, is a rule: what it asks has
// to hold of every object that it is asked of, or of none.
const (
	Must  = "must"
	Never = "never"
)

// Rule is such a field.
type Rule struct {
	Name      string         // as the document has it
	Word      string         // Must or Never
	On        string         // the type of the object that it is asked of
	Field     string         // what is asked
	Type      string         // of the answer
	Arguments map[string]any // by their names, only those that the document gives
	Text      string         // the rule as the document has it, without what it asks of the answer
}

// IdentityRule begins the names under which an identified document says of an object which rules are asked of it: the number of the rule
// in what Rules gives follows.
const IdentityRule = "identityRule"

// The names under which an identified document asks what a rule is decided from, whatever its author asks of it.
const (
	RuleResult  = "identityResult"
	RuleWitness = "identityWitness"
	RuleGaps    = "identityGaps"
	RuleAssumed = "identityAssumed"
)

// decides is what a rule is decided from, by the type of its answer.
var decides = map[string]string{
	"Verdict": RuleResult + ": result " + RuleWitness + ": witness " + RuleGaps + ": gaps { kind reason place at read } " + RuleAssumed + ": assumed { kind place callee }",
}

// Rules are those of the document, in the order in which it has them.
func Rules(document string) ([]Rule, error) {
	_, rules, err := identified(document)
	return rules, err
}

func wordOf(name string) string {
	word, _, _ := strings.Cut(name, "_")
	if word != Must && word != Never {
		return ""
	}
	return word
}

// ruleOf is the rule that the field is, nil where it has no word for its name.
func ruleOf(f *ast.Field) (*Rule, error) {
	word := wordOf(f.Alias)
	if word == "" {
		return nil, nil
	}
	out := &Rule{Name: f.Alias, Word: word, On: f.ObjectDefinition.Name, Field: f.Name, Type: f.Definition.Type.Name(), Arguments: map[string]any{}}
	var said []string
	for _, a := range f.Arguments {
		v, err := a.Value.Value(nil)
		if err != nil {
			return nil, fmt.Errorf("the rule %s: its argument %s: %w", f.Alias, a.Name, err)
		}
		out.Arguments[a.Name] = v
		said = append(said, a.Name+": "+a.Value.String())
	}
	out.Text = out.Name + ": " + out.Field
	if len(said) > 0 {
		out.Text += "(" + strings.Join(said, ", ") + ")"
	}
	return out, nil
}

// decided is what the rule is decided from, as what is asked of its answer.
func (r *Rule) decided() (ast.SelectionSet, error) {
	what := decides[r.Type]
	if what == "" {
		return nil, nil
	}
	doc, err := parser.ParseQuery(&ast.Source{Name: r.Type, Input: "{" + what + "}"})
	if err != nil {
		return nil, fmt.Errorf("what decides a %s: %w", r.Type, err)
	}
	return doc.Operations[0].SelectionSet, nil
}
