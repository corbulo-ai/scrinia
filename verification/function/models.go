package function

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// CheckedPlace is one check of a model with its result.
type CheckedPlace struct {
	Place     string          `json:"place"`
	Function  string          `json:"function"`
	By        string          `json:"by,omitempty"` // of the graph's lists the entry that says what should hold
	Form      model.CheckForm `json:"form"`
	On        *model.Subject  `json:"on,omitempty"`    // the lock, the opened thing or other state that it is about
	Alone     bool            `json:"alone"`           // the function alone settles it: who calls it was not looked at
	Runs      int             `json:"runs"`            // how many runs were examined, from the function alone to who calls it
	Questions int             `json:"questions"`       // how many the engine was asked
	Again     bool            `json:"again,omitempty"` // its share of the memory was not enough, so it was asked again with nothing beside it
	verification.Result
	Model int `json:"-"` // which of the models it is a check of
}

// Waits finds of checks of one model whether the waits end, in the order of the checks. It takes no more memory for it than Prover.Cost.
type Waits func(ctx context.Context, m *model.Model, checks []model.Check) ([][]verification.Found, error)

// waiting is what is worked on at once of the checks of the model that a wait ends: actors wait for each other, so what is found is of all.
type waiting struct {
	of     *model.Model
	checks []model.Check
	at     []int // their places in the results
}

func (w waiting) run(ctx context.Context, p Prover, out []CheckedPlace) ([]CheckedPlace, error) {
	found, err := p.Waits(ctx, w.of, w.checks)
	if err != nil {
		return nil, fmt.Errorf("the waits at %s: %w", out[w.at[0]].Place, err)
	}
	var is []CheckedPlace
	for i, at := range w.at {
		one := out[at]
		one.Result = verification.Conclude(found[i])
		is = append(is, one)
	}
	return is, nil
}

// Values tells of an operation of a function what the graph knows of its value.
type Values interface {
	// Sent is what it is of, where whoever sends something to the program may choose it; else "".
	Sent(ctx context.Context, of, in model.Subject) (string, error)
	// Failure is whether it tells of a failure.
	Failure(ctx context.Context, of, in model.Subject) (bool, error)
}

// aFailure is what a call gives that failed.
const aFailure = "a failure"

// always says of what a failure rests on what is always to be expected: what whoever sends something to the program chooses, and that a call
// which runs no code of the application fails, or does not. Everything else may turn out not to be so.
func (p Prover) always(ctx context.Context, m *model.Model, is *verification.Missing) (*verification.Value, error) {
	if is.Kind == verification.LacksFailure && is.Outside {
		return &verification.Value{Name: is.What, Is: aFailure, Places: is.Places}, nil
	}
	if p.Values == nil || is.With == nil || is.Of == "" || !is.Held && !is.Outside {
		return nil, nil //nolint:nilnil // it is not
	}
	for _, in := range m.Procedures {
		at := slices.IndexFunc(in.Values, func(v model.Value) bool { return v.Of.ID == is.Of })
		if at < 0 {
			continue
		}
		out := verification.Value{Name: is.With.Name[strings.LastIndexByte(is.With.Name, ' ')+1:], Is: is.With.Is, Places: is.Places}
		if is.Outside {
			failure, err := p.Values.Failure(ctx, in.Values[at].Of, in.Of)
			if out.Is = aFailure; is.With.Is == model.Nothing {
				out.Is = "no failure"
			}
			if err != nil || !failure {
				return nil, err
			}
			return &out, nil
		}
		if from, err := p.Values.Sent(ctx, in.Values[at].Of, in.Of); from == "" || err != nil {
			return nil, err
		}
		if v := in.Values[at]; v.Does == model.Length {
			out.Name = "the number of elements in " + in.Values[v.Args[0]].Of.Name[strings.LastIndexByte(in.Values[v.Args[0]].Of.Name, ' ')+1:]
		}
		return &out, nil
	}
	return nil, nil //nolint:nilnil // likewise
}

// Checks runs the checks of the models that say that something never holds, that what is begun is ended, that a value comes from
// nothing outside the program, or that a wait ends, in their order. NotRun are the others by their form. The models are as whole as the
// Grower makes them; without one they are what there is. Decided is told each result as soon as it is there, in whatever order: a place
// that takes long holds back none after it.
func (p Prover) Checks(ctx context.Context, lim *capacity.Limits, models []*model.Model, by Grower) (out []CheckedPlace, notRun map[model.CheckForm]int, err error) {
	type check struct {
		of *model.Model
		is model.Check
	}
	var checks []check
	var units, together []capacity.Unit
	var at []int // of each unit, its place in out
	var waits []waiting
	notRun = map[model.CheckForm]int{}
	for n, m := range models {
		of := waiting{of: m}
		for _, c := range m.Checks {
			if c.Form == model.CheckWaits && p.Waits != nil {
				in := m.Procedures[c.At[0].Procedure]
				of.checks, of.at = append(of.checks, c), append(of.at, len(out))
				out = append(out, CheckedPlace{Place: in.Blocks[c.At[0].Block].Steps[c.At[0].Step].Of.Place, Function: in.Of.Name, By: c.By, Form: c.Form, On: stateOf(m, c), Model: n})
				continue
			}
			if !slices.Contains([]model.CheckForm{model.CheckNever, model.CheckEnded, model.CheckApart, model.CheckNotFrom}, c.Form) {
				notRun[c.Form]++
				continue
			}
			stands := c.At[0]
			if c.Form == model.CheckNotFrom {
				stands = c.At[len(c.At)-1]
			}
			in := m.Procedures[stands.Procedure]
			at = append(at, len(out))
			checks = append(checks, check{m, c})
			units = append(units, capacity.Unit{Name: in.Blocks[stands.Block].Steps[stands.Step].Of.Place, Cost: p.Cost})
			out = append(out, CheckedPlace{Place: units[len(units)-1].Name, Function: in.Of.Name, By: c.By, Form: c.Form, On: stateOf(m, c), Model: n})
		}
		if len(of.checks) > 0 {
			waits = append(waits, of)
			together = append(together, capacity.Unit{Name: out[of.at[0]].Place, Cost: p.Cost})
		}
	}
	examine := func(ctx context.Context, i int, engine Engine, room int64) (is CheckedPlace, short bool, err error) {
		done, counts, is := p.Watch(units[i].Name), &counting{Engine: engine}, out[at[i]]
		if checks[i].is.Form == model.CheckNotFrom {
			found, err := p.From.Check(ctx, checks[i].of, checks[i].is)
			if err != nil {
				return is, false, fmt.Errorf("%s at %s: %w", is.By, is.Place, err)
			}
			is.Result = verification.Conclude(found)
			done(is.Place, 0)
			return is, false, nil
		}
		of, err := Checking{Engine: counts, Room: room, Full: p.Full, Grower: by, Time: p.Time, Always: p.always}.Check(ctx, checks[i].of, checks[i].is)
		if err != nil {
			return is, false, fmt.Errorf("%s at %s: %w", is.By, is.Place, err)
		}
		is.Alone, is.Runs, is.Questions = of.Alone, of.Runs, counts.asked
		is.Result = verification.Conclude(of.Found)
		done(is.Place, is.Questions)
		short = of.Grew != "" || counts.short
		if checks[i].of, checks[i].is = of.Of, of.Check; !short {
			checks[i].of = nil
		}
		return is, short, nil
	}
	var telling sync.Mutex
	decided := func(is CheckedPlace) {
		if p.Decided != nil {
			telling.Lock()
			defer telling.Unlock()
			p.Decided(is)
		}
	}
	alone := make([]bool, len(units))
	err = capacity.DAG(ctx, lim, capacity.QuestionMemory, "checks of models", units, make([][]int, len(units)), nil,
		func(ctx context.Context, i int, _ capacity.Memory) (err error) {
			var is CheckedPlace
			var short bool
			err = capacity.Recover(func() (err error) {
				is, short, err = examine(ctx, i, p.Engine, p.Room)
				return err
			})
			if err != nil && ctx.Err() == nil {
				is, short, err = stopped(out[at[i]], err), false, nil
			}
			if out[at[i]], alone[i] = is, short; err == nil && !short {
				decided(is)
			}
			return err
		})
	if err == nil {
		err = capacity.DAG(ctx, lim, capacity.QuestionMemory, "waits of models", together, make([][]int, len(together)), nil,
			func(ctx context.Context, i int, _ capacity.Memory) error {
				is, err := waits[i].run(ctx, p, out)
				for n, one := range is {
					out[waits[i].at[n]] = one
					decided(one)
				}
				return err
			})
	}
	for i, short := range alone { // now that nothing runs beside it, it has the room of all
		if !short || err != nil {
			continue
		}
		large := p.Large
		if large == nil {
			large = p.Engine
		}
		room := p.Alone()
		var is CheckedPlace
		failed := capacity.Recover(func() (err error) {
			is, _, err = examine(ctx, i, large, room)
			return err
		})
		if failed != nil && ctx.Err() == nil {
			is, failed = stopped(out[at[i]], failed), nil
		}
		if out[at[i]], err = is, failed; err == nil {
			out[at[i]].Again = true
			decided(out[at[i]])
		}
	}
	return out, notRun, err
}

// stopped is the place whose check ended in a failure of its own (a model that cannot be put as a question, a panic): it is not finished, and
// says why, so that the other places of the kind are answered all the same.
func stopped(is CheckedPlace, err error) CheckedPlace {
	is.Result = verification.Conclude([]verification.Found{{Lacks: []verification.Missing{{Kind: verification.LacksModel, What: "the check of it stopped: " + err.Error()}}}})
	return is
}

func stateOf(m *model.Model, c model.Check) *model.Subject {
	if c.Form != model.CheckEnded && c.Form != model.CheckWaits || c.On == model.None {
		return nil
	}
	return &m.State[c.On].Of
}

// Text is the result as a line, and what it rests on or lacks below it.
func (c CheckedPlace) Text() string {
	by := c.By
	if c.Form == model.CheckWaits { // the same entry asks whether the lock is given back
		by += ", the wait"
	}
	text := verification.Proved{Place: c.Place, Functions: []string{c.Function + " (" + by + ")"}, Result: c.Result}.Text()
	if c.Again {
		text += "    asked again with nothing beside it: its share of the memory was not enough\n"
	}
	if c.Alone {
		text += "    whoever calls the function: that was not looked at\n"
	}
	return text
}
