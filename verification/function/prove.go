package function

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/verification"
)

// rowsFile has the rows (verification/proofs) that a model of one function verifies, each with the graph's names of the ways
// its places fail.
//
//go:embed rows.json
var rowsFile []byte

var rows = func() map[string][]string {
	out := map[string][]string{}
	if err := json.Unmarshal(rowsFile, &out); err != nil {
		panic(fmt.Sprintf("rows.json: %v", err))
	}
	return out
}()

// Proves says whether the places of the row are verified by the model of one function.
func Proves(row string) bool { return len(rows[row]) > 0 }

// Prover is what Prove works with.
type Prover struct {
	Asker  func(place string) (verification.Ask, error) // an Ask for one place, "" for what they share
	Engine Engine
	From   From          // where values come from
	Values Values        // what else is known of values; nil: nobody says it
	Waits  Waits         // whether waits end; nil: these checks are not run
	Large  Engine        // for what is asked again once nothing else runs, with more memory; nil: Engine
	Cost   int64         // the most memory that is taken for one question, in bytes
	Room   int64         // of it, what a run of a model may take
	Time   time.Duration // what one check of a model may take; 0: as long as it takes
	// Alone is asked once nothing else runs, and gives what a run may take then: all but what the engine needs.
	Alone func() int64
	// Full says that the memory of the program is used up. What a run counts is a part of what it takes, so this alone keeps the program within
	// its limit: a run of a model that meets it is asked again once nothing else runs, and is not finished where that does not help.
	Full func() bool
	// Watch is told when the work on a line begins, and gives what is told of each of its places when that is done.
	Watch func(line string) func(place string, questions int)
	// Decided, where it is given, is told the result of a check of a model once it is decided.
	Decided func(CheckedPlace)
}

// Prove gives each place of the row that the map lists to verify its result. The lines of the places are independent, so
// they are worked on at once, as many as the run's width and the memory of the engines allow: the proof is the same at any
// width. The questions of one line are asked one after another.
func (p Prover) Prove(ctx context.Context, lim *capacity.Limits, row *verification.RowMap) (*verification.Proof, error) {
	if !Proves(row.Number) {
		return nil, fmt.Errorf("the model of one function does not verify the row %s", row.Number)
	}
	places := row.ToVerify()
	lines, of := []capacity.Unit{}, [][]int{}
	for i, place := range places {
		at := slices.IndexFunc(lines, func(u capacity.Unit) bool { return u.Name == place.Place.Place })
		if at < 0 {
			at, lines, of = len(lines), append(lines, capacity.Unit{Name: place.Place.Place, Cost: p.Cost}), append(of, nil)
		}
		of[at] = append(of[at], i)
	}
	if len(lines) == 0 {
		return row.Proof(nil)
	}
	ask, err := p.Asker("")
	if err != nil {
		return nil, err
	}
	says, err := ReadLanguages(ctx, Ask(ask))
	if err != nil {
		return nil, err
	}
	out := make([]verification.Proved, len(places))
	err = capacity.Ordered(ctx, lim, capacity.QuestionMemory, "verification proof", lines, nil,
		func(ctx context.Context, i int) ([]verification.Proved, error) {
			var at []verification.PlaceToVerify
			for _, place := range of[i] {
				at = append(at, places[place])
			}
			proved, err := p.line(ctx, says, rows[row.Number], at)
			if err != nil {
				return nil, fmt.Errorf("the place %s: %w", lines[i].Name, err)
			}
			return proved, nil
		},
		func(i int, proved []verification.Proved) error {
			for j, place := range of[i] {
				out[place] = proved[j]
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	return row.Proof(out)
}

// line verifies the places of one line. An operation of a place that is in no flow is one the place has no result for.
func (p Prover) line(ctx context.Context, says Languages, panics []string, places []verification.PlaceToVerify) ([]verification.Proved, error) {
	line := places[0].Place.Place
	done := p.Watch(line)
	ask, err := p.Asker(line)
	if err != nil {
		return nil, err
	}
	functions, err := says.At(ctx, Ask(ask), line, panics)
	if err != nil {
		return nil, err
	}
	out := make([]verification.Proved, len(places))
	for i, place := range places {
		counts := &counting{Engine: p.Engine}
		var found []verification.Found
		var work verification.Work
		for _, id := range place.IDs {
			c := chase{languages: says, ask: Ask(ask), engine: counts, panics: panics, place: id}
			of, err := c.examine(ctx, functions, !place.ReachNotKnown)
			if err != nil {
				return nil, err
			}
			found, work = append(found, of...), work.With(c.work)
		}
		out[i] = verification.Proved{Place: line, Functions: place.Functions, Questions: counts.asked, Work: work, Result: verification.Decide(place.Verdict, found)}
		done(line, counts.asked)
	}
	return out, nil
}

// examine is what is found of the operation in the function that has it, and where what a caller passes may decide it, as
// each caller calls that. Reached says that an entry is known to reach the function.
func (c *chase) examine(ctx context.Context, functions []*Function, reached bool) ([]verification.Found, error) {
	for _, f := range functions {
		for _, place := range f.Places {
			if place.ID != c.place {
				continue
			}
			out, err := Examine(ctx, c.engine, f, place)
			if err != nil {
				return nil, err
			}
			asks := slices.ContainsFunc(out, func(f verification.Found) bool { return f.Asks })
			broken := reached && slices.ContainsFunc(out, verification.Found.Broken)
			if asks && !broken {
				if out, err = c.follow(ctx, f, out); err != nil {
					return nil, err
				}
			}
			for i := range out {
				out[i].Of = c.place
			}
			return out, nil
		}
	}
	return []verification.Found{verification.NotFound()}, nil
}

// counting is an engine that counts what it is asked.
type counting struct {
	Engine
	asked int
	short bool // an answer did not come because the engine's memory was used up
}

// Keep counts on, with the engine kept.
func (c *counting) Keep() (kept Engine, end func() error) {
	c.Engine, end = keep(c.Engine)
	return c, end
}

func (c *counting) Ask(ctx context.Context, q Question) (Answer, error) {
	c.asked++
	a, err := c.Engine.Ask(ctx, q)
	c.short = c.short || a.Room
	return a, err
}
