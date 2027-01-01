package component

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/verification"
)

// rowsFile has the rows (verification/proofs) whose places are locks, verified by what the locks have to do with each other.
//
//go:embed rows.json
var rowsFile []byte

var rows = func() []string {
	var out []string
	if err := json.Unmarshal(rowsFile, &out); err != nil {
		panic(fmt.Sprintf("rows.json: %v", err))
	}
	return out
}()

// Proves says whether the places of the row are verified by the order of the locks.
func Proves(row string) bool { return slices.Contains(rows, row) }

// Prover is what Prove works with.
type Prover struct {
	Engine Engine
	Cost   int64 // the most memory the engine takes for one component, in bytes
	States int   // the most states of one case that are looked at
	// Watch is told when the engine is asked of a component, by the locks of it, and gives what is told of its answer.
	Watch func(locks string) func(functions, steps, states int)
}

// Prove gives each place of the row that the map lists to verify, a lock, its result. It asks nothing of the graph: the order
// has all of it. Only a component that has one of the places is asked of the engine, each in one question, as many at once as
// the run's width and the memory of the engines allow: the proof is the same at any width. One with more steps than states may be
// looked at is not asked: with one state for each step it could not be looked at whole.
func (p Prover) Prove(ctx context.Context, lim *capacity.Limits, row *verification.RowMap, o *Order) (*verification.Proof, error) {
	if !Proves(row.Number) {
		return nil, fmt.Errorf("the order of the locks does not verify the row %s", row.Number)
	}
	if p.States < 1 {
		return nil, fmt.Errorf("the most states that are looked at are %d", p.States)
	}
	lockOf := map[string]int{}
	for i, l := range o.Locks {
		for _, ob := range l.Objects {
			lockOf[ob.ID] = i
		}
	}
	places := row.ToVerify()
	of := map[int]*asked{} // by the lock
	var all []*asked
	for _, place := range places {
		for _, id := range place.IDs {
			lock, ok := lockOf[id]
			if !ok || of[lock] != nil {
				continue
			}
			i := slices.IndexFunc(o.Components, func(c *Component) bool { return slices.Contains(c.Locks, lock) })
			if i < 0 {
				continue
			}
			a := &asked{of: o.Components[i], question: o.Components[i].Question(p.States)}
			for _, l := range a.of.Locks {
				of[l] = a
			}
			all = append(all, a)
		}
	}
	if err := p.ask(ctx, lim, o, slices.DeleteFunc(slices.Clone(all), func(a *asked) bool { return a.question.steps() > p.States })); err != nil {
		return nil, err
	}
	out := make([]verification.Proved, len(places))
	for i, place := range places {
		var found []verification.Found
		questions := map[*asked]bool{}
		for _, id := range place.IDs {
			lock, ok := lockOf[id]
			if !ok {
				found = append(found, verification.NotFound())
				continue
			}
			if a := of[lock]; a != nil && a.answers != nil {
				questions[a] = true
			}
			for _, f := range o.found(lock, place.RestsOn, of[lock]) {
				f.Of = id
				found = append(found, f)
			}
		}
		out[i] = verification.Proved{Place: place.Place.Place, Functions: place.Functions, Questions: len(questions), Result: verification.Decide(place.Verdict, found)}
	}
	return row.Proof(out)
}

// ask puts each component to the engine. One that has no case has no function that may begin: its answer has none either.
func (p Prover) ask(ctx context.Context, lim *capacity.Limits, o *Order, all []*asked) error {
	units := make([]capacity.Unit, len(all))
	for i, a := range all {
		units[i] = capacity.Unit{Name: o.names(a.of.Locks), Cost: p.Cost}
	}
	return capacity.Ordered(ctx, lim, capacity.QuestionMemory, "verification of circles", units, nil,
		func(ctx context.Context, i int) (*Answers, error) {
			q := all[i].question
			if len(q.Cases) == 0 {
				return &Answers{}, nil
			}
			done := p.Watch(units[i].Name)
			answers, err := p.Engine.Ask(ctx, q)
			if err != nil {
				return nil, fmt.Errorf("the locks %s: %w", units[i].Name, err)
			}
			done(len(q.Functions), q.steps(), answers.States)
			return answers, nil
		},
		func(i int, answers *Answers) error {
			if len(answers.Cases) != len(all[i].question.Cases) {
				return fmt.Errorf("the locks %s: %d answers to %d cases", units[i].Name, len(answers.Cases), len(all[i].question.Cases))
			}
			all[i].answers = answers
			return nil
		})
}
