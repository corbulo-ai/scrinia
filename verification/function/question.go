package function

import (
	"context"
	"slices"
)

// Question is one question about a place that may fail.
type Question struct {
	Of    *Function
	Place Failure
	// Bits is the width of the platform, for the values that have one there and another elsewhere.
	Bits int
	// Always asks whether control may come from the entry and not fail at the place, instead of whether it may fail there.
	// It takes for granted that no operation before the place fails in a way that a handler catches, and does not count
	// what comes from Nowhere.
	Always bool
	// Left is, of a block that control came through in an answer, the block it went on to: where that is a handler, an operation did
	// fail, and Always does not take for granted that it does not.
	Left map[int]int
	// Given are values the question holds for, as an Answer has them.
	Given map[int]string
	// Sure takes every assignment to a name as one to the variable read (WhichOne).
	Sure bool
	// Open are truths of the function taken as not known.
	Open []int
}

// Passed are the truths that a division before did not hold: those by which one fails that control came past in the block,
// or in the place's own block before the place. Of a value of any kind it is not known whether a division by its 0 fails,
// but where the place itself divides it, for the place fails only if it is a number of which that is so.
func (q Question) Passed(block int) []int {
	fails := func(v int) bool {
		kind := q.Of.Values[v].Of.Kind
		return kind == Whole || kind == Truth || slices.Contains(q.Place.Numbers, v)
	}
	var out []int
	for _, p := range q.Of.Places {
		if p.Block != block {
			continue
		}
		if p.ID == q.Place.ID {
			return out
		}
		if len(p.Numbers) > 0 && !p.ByNoNumber && !slices.ContainsFunc(p.Numbers, func(v int) bool { return !fails(v) }) {
			out = append(out, p.If)
		}
	}
	if block == q.Place.Block {
		return nil // the place is none of the function's, and what comes before it is not known
	}
	return out
}

// Verdict is what an engine finds.
type Verdict string

// The verdicts. Only Impossible says that there is none: an engine that does not find one has not decided.
const (
	Possible   Verdict = "Possible"
	Impossible Verdict = "Impossible"
	Undecided  Verdict = "Undecided"
)

// Answer is what an engine finds, and for Possible one way it is so.
type Answer struct {
	Verdict Verdict
	Why     string // of Undecided
	Room    bool   // of Undecided: the engine's memory was used up
	// Values are of the values nothing is computed for, and of those whose operation may give more than one result: a
	// number, "true", "false", NotANumber, model.Nothing or, for any other value, NoNumberAtAll.
	Values map[int]string
	// RestsOn are, of Impossible, those of Question.Given without which it need not be so: with them alone, and any others,
	// it is impossible too. Nil: the engine does not say.
	RestsOn []int
	Ways    map[int]int // of a block several ways lead into: the one taken, as its place in Block.In
}

// What a value is that is no number: a floating one that is none, and a value of another kind that is not nothing.
const (
	NotANumber    = "not a number"
	NoNumberAtAll = "no number"
)

// Engine answers questions. An error is the engine's own failure, which is no answer.
type Engine interface {
	Ask(ctx context.Context, q Question) (Answer, error)
}

// Keeper is an engine that can be kept for the questions of one that asks one after another; what it gives beside it ends that.
type Keeper interface {
	Keep() (Engine, func() error)
}

// keep is the engine kept, if it can be.
func keep(e Engine) (kept Engine, end func() error) {
	if k, can := e.(Keeper); can {
		return k.Keep()
	}
	return e, func() error { return nil }
}
