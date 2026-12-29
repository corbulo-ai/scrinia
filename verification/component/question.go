package component

import (
	"context"
	"fmt"
	"slices"
)

// Engine finds of each case of a question whether actors can come to wait for each other in a circle, and through which locks.
type Engine interface {
	Ask(ctx context.Context, q *Question) (*Answers, error)
}

// Question is the steps of some functions as far as locks go, and what is asked of them.
type Question struct {
	Functions []Procedure
	Cases     []Case
}

// Procedure is a function: it begins at its first step.
type Procedure struct {
	Function string
	Steps    []Step
}

// Case is one question about the functions, whose places in Question.Functions it names.
type Case struct {
	// Known: one actor begins one of Begins, once; others run what is started, or one of Repeats. Two objects are one only
	// where their names say so, and where that decides something the actor stands still: what is found here happens in the program
	// if control takes the ways of it, and Question.Chosen says which of these the steps leave open. Else every actor begins any of Begins on any object, again and again, an object that is not known may be any, and
	// what may be given back may stay: what can happen in the program, with so many actors and objects, is found here.
	Known           bool
	Begins, Repeats []int
	Shares          bool  // of a Known one: one of Repeats may run on an object that is in use
	Locks           []int // a circle is asked for through each of these
	// Places are the steps of which is asked whether one may come to wait there for ever, in a circle or for one that does.
	Places            []Position
	Again             bool  // the holder of a lock may take it again
	Yields            bool  // a reader waits behind a writer that waits
	AgainAt, YieldsAt []int // the locks of which that is so, where it is not so of all
	// Doubts, of a Known one, says that the answer is cut where it has made a difference whether two objects are one: where it is not
	// cut, all that can happen in the program with so many actors was looked at.
	Doubts          bool
	Actors, Objects int
	States          int // the most that are looked at
}

// Do is what a step does.
type Do string

// What a step may do.
const (
	Take    Do = "take"    // it waits for a lock and takes it
	Give    Do = "give"    // it gives a lock back
	Call    Do = "call"    // it runs a function
	Start   Do = "start"   // another actor runs a function
	Compute Do = "compute" // a name stands for another object from here on
	Pass    Do = "pass"    // it goes on
	End     Do = "end"     // the function returns
)

// Step is one step. The steps that it names are places in the function's steps.
type Step struct {
	Do    Do
	Place string
	To    []int // the steps of which one follows
	Fails []int // those of which one follows where something fails on the way

	Lock  int  // of Take and Give, from 1; 0 of a Give: it may be any
	Of    Name // the object whose lock it is
	Read  bool
	Tries bool // of a Take: it does not wait, and one of Else follows where it cannot take the lock
	Else  []int
	Sure  bool // of a Give: it is this object's; else which it gives back is not known

	Runs  []Run // of Call and Start: the functions of which one runs
	Raise []int // of a Call: the steps of which one follows if the function raises

	Repeats bool // of Start: it is not the code that decides how often

	Name   string // of Compute
	Hidden bool   // of Pass: it may take a lock that the graph does not name
	Waits  bool   // of Pass: it waits for something else than a lock
	Raises bool   // of End
}

// Run is a function that runs, a place in Question.Functions, and the object it is called on; Function -1 is one that has to do
// with none of the locks.
type Run struct {
	Function int
	Of       Name
	Gives    []Given // where it is given more than one object to know by name, or none: these, and Of says nothing
}

// Given is what a function that runs knows an object by, and what that is where it is run.
type Given struct {
	Name string
	Of   Name
}

// Given are the objects that the function knows by name.
func (r Run) Given() []Given {
	if len(r.Of) > 0 {
		return []Given{{self, r.Of}}
	}
	return r.Gives
}

// Locks are those of the steps.
func (q *Question) Locks() []int {
	var out []int
	for _, f := range q.Functions {
		for _, s := range f.Steps {
			if s.Do == Take && !slices.Contains(out, s.Lock) {
				out = append(out, s.Lock)
			}
		}
	}
	slices.Sort(out)
	return out
}

// Name is what a function knows an object by, and the fields that lead from there to the one meant.
type Name []string

// Answers are what an engine finds of a question.
type Answers struct {
	Cases  []Answer // of Question.Cases
	States int      // how many were looked at; 0 where the engine was stopped, which then has not said it
}

// Answer is what an engine finds of one case.
type Answer struct {
	Circles []Circle
	// Cut says why not all of the case was looked at: there may be other circles then. "" where all was, or where each lock asked
	// for has a circle.
	Cut string
}

// Circle is a circle of actors that wait for each other.
type Circle struct {
	Locks []int  // those that they wait for
	Moves []Move // the steps that lead to it, in their order
	Waits []Wait // those of the circle
	// Behind are those that wait for one of the circle, or for another that does, where the case asks for places.
	Behind []Wait
	Held   []Held // what these hold
}

// Of gives the circle through the lock, nil if none was found.
func (a *Answer) Of(lock int) *Circle {
	for i := range a.Circles {
		if slices.Contains(a.Circles[i].Locks, lock) {
			return &a.Circles[i]
		}
	}
	return nil
}

// At gives the circle for which one waits for ever at the step, nil if none was found.
func (a *Answer) At(p Position) *Circle {
	for i, c := range a.Circles {
		if slices.ContainsFunc(c.waiting(), func(w Wait) bool { return w.At == p }) {
			return &a.Circles[i]
		}
	}
	return nil
}

// waiting are those of the circle, and those behind it.
func (c *Circle) waiting() []Wait { return slices.Concat(c.Waits, c.Behind) }

// Move is a step that an actor makes, the actors counted from 1. Depth is the number of functions it is in, one called by the
// other.
type Move struct {
	Actor int
	At    Position
	Depth int
}

// Held is a lock that an actor holds, and the step that took it.
type Held struct {
	Actor int
	Lock  int
	At    Position
}

// Position is a step of a function, as places in Question.
type Position struct{ Function, Step int }

// Wait is an actor that waits, the step it waits at, and the actors of the circle that it waits for, which may be itself.
type Wait struct {
	Actor int
	At    Position
	Depth int // as of a Move
	For   []int
}

// Check says what is wrong with the question: an engine takes it as it is.
func (q *Question) Check() error {
	for i, f := range q.Functions {
		if len(f.Steps) == 0 {
			return fmt.Errorf("the function %s has no step", f.Function)
		}
		for j, s := range f.Steps {
			if err := q.check(f, s); err != nil {
				return fmt.Errorf("the step %d of %s, function %d: %w", j, f.Function, i, err)
			}
		}
	}
	for i, c := range q.Cases {
		if c.Actors < 1 || c.Objects < 1 || c.States < 1 || len(c.Begins) == 0 || len(c.Locks)+len(c.Places) == 0 || len(c.Locks) > 0 && slices.Min(c.Locks) < 1 {
			return fmt.Errorf("the case %d has no actor, object, state, beginning or lock", i)
		}
		for _, f := range slices.Concat(c.Begins, c.Repeats) {
			if f < 0 || f >= len(q.Functions) {
				return fmt.Errorf("the case %d begins with the function %d of %d", i, f, len(q.Functions))
			}
		}
	}
	return nil
}

func (q *Question) check(f Procedure, s Step) error {
	if s.Do != End && len(s.To) == 0 || s.Do == Call && len(s.Raise) == 0 || s.Tries && len(s.Else) == 0 {
		return fmt.Errorf("nothing follows %s, or what it does when it does not come through", s.Do)
	}
	for _, n := range slices.Concat(s.To, s.Fails, s.Else, s.Raise) {
		if n < 0 || n >= len(f.Steps) {
			return fmt.Errorf("the step %d follows, of %d", n, len(f.Steps))
		}
	}
	for _, r := range s.Runs {
		if r.Function >= len(q.Functions) || r.Function >= 0 && len(r.Of) == 0 && r.Gives == nil {
			return fmt.Errorf("it runs the function %d of %d on %q", r.Function, len(q.Functions), r.Of)
		}
	}
	switch s.Do {
	case Take, Give:
		if s.Lock < 1 && (s.Do == Take || s.Sure) || len(s.Of) == 0 && (s.Do == Take || s.Sure) {
			return fmt.Errorf("%s of no lock or no object", s.Do)
		}
	case Call, Start:
		if len(s.Runs) == 0 {
			return fmt.Errorf("%s of no function", s.Do)
		}
	case Compute:
		if s.Name == "" {
			return fmt.Errorf("%s of no name", s.Do)
		}
	case Pass, End:
	default:
		return fmt.Errorf("it does %q", s.Do)
	}
	return nil
}
