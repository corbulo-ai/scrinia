package bindings

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// Rule is a field of a document that has a word for its name: what it asks has to hold of every object that it is asked of, or of none.
type Rule struct {
	Name, Word, On, Field, Type string
	Arguments                   map[string]any
	Text                        string
}

// saying is what a word says of a field.
type saying struct {
	field, word string
	claim       string          // the argument of that name that the field has; "" for a field that has none
	Means       string          // what has to hold of a row
	Holds       string          // the answer of the graph with which it holds, whatever the values are
	Fails       string          // the answer with which the graph has a way against it
	Against     string          // what that way is
	form        model.CheckForm // what a run asks
	Meant       string          // of a word that says nothing where it stands: the rule that was probably meant
}

const (
	afterIt = "after the row "
	inAll   = "every way on comes to one of those named before control leaves the function that the rule is asked in"
	inNone  = "no way on comes to one of those named before control leaves the function that the rule is asked in"
)

// sayings are what the words say of each field that they can stand at. A field that is not here takes no word yet.
var sayings = []saying{
	{field: "then", word: "must", claim: "EveryPath", form: model.CheckEnded, Means: afterIt + inAll, Holds: holds, Fails: refuted, Against: "a way leaves the function without one of those named"},
	{field: "then", word: "never", claim: "SomePath", form: model.CheckApart, Means: afterIt + inNone, Holds: refuted, Fails: holds, Against: "a way leads to one of those named"},
	{field: "then", word: "must", claim: "SomePath", Meant: "that one way comes there says nothing of the others; probably meant is must with claim: EveryPath"},
	{field: "then", word: "never", claim: "EveryPath", Meant: "it would hold where some ways come there and others do not; probably meant is never with claim: SomePath"},
}

const aFunction = "Function"

// The answers of the graph to whether something holds.
const (
	holds   = "Holds"
	refuted = "Refuted"
)

// saysOf is what the rule says; not says why it says nothing.
func (r Rule) saysOf() (is saying, not string) {
	claim, _ := r.Arguments[argClaim].(string)
	var at []string
	for _, s := range sayings {
		if s.field == r.Field && s.word == r.Word && s.claim == claim {
			is = s
		}
		if !slices.Contains(at, s.field) {
			at = append(at, s.field)
		}
	}
	switch {
	case is.field == "":
		return is, fmt.Sprintf("the word %s says nothing of %s yet; it can stand at %s", r.Word, r.Field, strings.Join(at, ", "))
	case is.Meant != "":
		return is, is.Meant
	case r.notFollowed() != "":
		return is, "its argument " + r.notFollowed() + " is not followed yet by the model of the code: name the operation by " + strings.Join(namedAs, ", ")
	case r.Arguments[argBefore] != nil && assumes(r):
		return is, "with assume beside before a call that is taken to return may hide a way: ask it without assume"
	}
	return is, ""
}

// namedAs are the arguments by which a rule can name operations: those that naming gives on.
var namedAs = []string{argCallee, argMatch, argEffect, argOp}

// notFollowed is the first argument of the rule, or of its before, that no model has, "" for none. What the graph answers to such a rule is
// not taken either: where it leaves a row open the model would answer as if the argument were not there.
func (r Rule) notFollowed() string {
	for _, in := range []struct {
		of        string
		arguments map[string]any
		also      []string
	}{{"", r.Arguments, []string{argClaim, argSame, argBefore, argAssume}}, {argBefore + ".", asMap(r.Arguments[argBefore]), []string{argSame}}} {
		if in.arguments[argSame] == "Lock" { // it means a field, and the object of a model is one object
			return in.of + argSame + ": Lock"
		}
		for _, name := range slices.Sorted(maps.Keys(in.arguments)) {
			if in.arguments[name] != nil && !slices.Contains(namedAs, name) && !slices.Contains(in.also, name) {
				return in.of + name
			}
		}
	}
	return ""
}

func asMap(v any) map[string]any {
	of, _ := v.(map[string]any)
	return of
}

func assumes(r Rule) bool {
	all, _ := r.Arguments[argAssume].([]any)
	return len(all) > 0
}

// Asked is a rule at one row, with what the graph answers.
type Asked struct {
	Rule int // in the rules
	Row  model.Subject
	In   model.Subject // the function that it is in; of a function none
	Says saying
	Not  string // why it says nothing here
	// Settled says that the graph has decided that it holds. Else Open is what the graph leaves open, and Against what it has against it.
	Settled bool
	Against string
	Way     []string        // the places of the way that shows it
	Open    []model.Open    // what the graph could not say
	Returns []model.Subject // the calls that are taken to come back
}

// Rules are those of a document, and the names under which its answer says which of them are asked of an object, and what decides one.
type Rules struct {
	Of                                   []Rule
	Mark, Result, Witness, Gaps, Assumed string
}

type judging struct {
	Rules
	of    Identity
	out   []Asked
	parts map[[2]string]int // of the lists inside of rows with a rule in them that are not whole: how many, by name and reason
}

// below gathers the rules of what is below, and at is the name of that: row is the last object with an identity on the way to it.
func (j *judging) below(at string, row map[string]any, v any) {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			j.below(at, row, e)
		}
	case map[string]any:
		if is, _ := j.of.of(v); is.Type != "" {
			row = v
		}
		before := len(j.out)
		for i, r := range j.Of {
			if _, is := v[j.Mark+strconv.Itoa(i)]; is {
				j.out = append(j.out, j.asked(i, r, row, v[r.Name]))
			}
		}
		for _, name := range slices.Sorted(maps.Keys(v)) {
			if name != j.of.In {
				j.below(name, row, v[name])
			}
		}
		if row != nil && len(j.out) > before {
			for _, why := range partOf(v) {
				j.parts[[2]string{at, why}]++
			}
		}
	}
}

// readAgain reads a part of an answer that was read without its form.
func readAgain(part, into any) error {
	text, err := json.Marshal(part)
	if err != nil {
		return err
	}
	return json.Unmarshal(text, into)
}

func (j *judging) asked(i int, r Rule, row map[string]any, answer any) Asked {
	out := Asked{Rule: i}
	out.Row, out.In = j.of.of(row)
	if out.In.Type != aFunction {
		out.In = j.of.function(row)
	}
	if out.Says, out.Not = r.saysOf(); out.Not != "" {
		return out
	}
	is, ok := answer.(map[string]any)
	if !ok {
		out.Not = "the graph has no answer to it here"
		return out
	}
	if out.Row.Type != "Op" && out.Row.Type != aFunction {
		out.Not = "it stands at no operation and at no function: put it into the rows of a list"
		return out
	}
	result, _ := is[j.Result].(string)
	out.Way = texts(is[j.Witness])
	taken := false
	var assumed []struct {
		Kind   string   `json:"kind"`
		Place  string   `json:"place"`
		Callee []string `json:"callee"`
	}
	var gaps []gap
	if err := errors.Join(readAgain(is[j.Assumed], &assumed), readAgain(is[j.Gaps], &gaps)); err != nil {
		out.Not = "the answer of the graph cannot be read: " + err.Error()
		return out
	}
	for _, a := range assumed {
		taken = taken || a.Kind != "Start"
		out.Returns = append(out.Returns, model.Subject{Type: "Op", Name: strings.Join(a.Callee, ", "), Place: a.Place})
	}
	for _, g := range gaps {
		why, read := whyOf(g)
		o := why.open(model.ACall, model.Subject{Type: "Op", Name: g.At, Place: g.Place})
		o.Read = read
		out.Open = append(out.Open, o)
	}
	switch {
	case taken: // what holds only if other calls come back is decided by a run
	case result == out.Says.Holds && len(gaps) == 0:
		out.Settled = true
	case result == out.Says.Holds:
		// the graph decides so only where all that it lists is what the call of the row does itself: that is over when the way begins
		out.Open = []model.Open{leavesBehind.open(model.ACall, out.Row)}
	case result == out.Says.Fails:
		out.Against = out.Says.Against
	}
	return out
}

// notWhole are the lists that may have more rows for the rules than the answer has.
func (j *judging) notWhole() (out []Without) {
	for _, is := range slices.SortedFunc(maps.Keys(j.parts), func(a, b [2]string) int { return slices.Compare(a[:], b[:]) }) {
		out = append(out, Without{Row: model.Subject{Type: ListType, Name: is[0]}, Why: fmt.Sprintf("at %d rows %s", j.parts[is], is[1])})
	}
	return out
}

// texts are the texts of a list, and objects its objects.
func texts(v any) (out []string) {
	all, _ := v.([]any)
	for _, e := range all {
		if s, is := e.(string); is {
			out = append(out, s)
		}
	}
	return out
}
