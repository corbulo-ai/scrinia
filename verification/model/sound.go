package model

import (
	"errors"
	"fmt"
	"slices"
)

// Sound says what of the model points at nothing, or crosses a call without its other half: nil where nothing does. A model
// that is not sound says less than it seems to, so nobody runs it.
func (m *Model) Sound() error {
	s := &soundness{of: m}
	for i, st := range m.State {
		if st.One && st.Of.Type == "" {
			s.fault("the state %d has no object of the graph", i)
		}
		s.in(st.Others, len(m.Open), "an open part", "the state", i)
	}
	for i, p := range m.Procedures {
		s.procedure(i, p)
	}
	run := map[int]bool{}
	for _, p := range m.Procedures {
		for _, b := range p.Blocks {
			for _, st := range b.Steps {
				for _, r := range st.Runs {
					run[r.Procedure] = true
				}
			}
		}
	}
	for i, p := range m.Procedures {
		if !run[i] && len(p.Begins) == 0 && p.Callers == None {
			s.fault("nothing begins the procedure %s, and the model does not say that this is not known", p.Of.Name)
		}
	}
	for i, c := range m.Checks {
		if len(c.At) == 0 {
			s.fault("the check %d stands nowhere", i)
		}
		for _, at := range c.At {
			s.at(at, "the check", i)
		}
		s.in(c.On, len(m.State), "a state", "the check", i)
		if len(c.At) > 0 && s.isStep(c.At[0]) {
			s.in(c.If, len(m.Procedures[c.At[0].Procedure].Values), "a value", "the check", i)
		}
		for _, o := range c.Open {
			if o < 0 || o >= len(m.Open) {
				s.fault("the check %d rests on an open part that is not there: %d", i, o)
			}
		}
		if c.Form == CheckNever && c.If == None {
			s.fault("the check %d does not say what is not to hold", i)
		}
	}
	for i, o := range m.Lacks {
		s.in(o, len(m.Open), "an open part", "what is lacking", i)
	}
	for i, o := range m.Open {
		if o.Form == "" || o.Why == "" || len(o.About) == 0 {
			s.fault("the open part %d does not say what is open, of what and why", i)
		}
	}
	return errors.Join(s.faults...)
}

type soundness struct {
	of     *Model
	faults []error
}

func (s *soundness) fault(format string, args ...any) {
	s.faults = append(s.faults, fmt.Errorf(format, args...))
}

// in says that the index is None or one of the list.
func (s *soundness) in(at, length int, what, of string, number int) {
	if at < None || at >= length {
		s.fault("%s %d names %s that is not there: %d", of, number, what, at)
	}
}

func (s *soundness) isStep(at Position) bool {
	if at.Procedure < 0 || at.Procedure >= len(s.of.Procedures) {
		return false
	}
	blocks := s.of.Procedures[at.Procedure].Blocks
	return at.Block >= 0 && at.Block < len(blocks) && at.Step >= 0 && at.Step < len(blocks[at.Block].Steps)
}

func (s *soundness) at(at Position, of string, number int) {
	if !s.isStep(at) {
		s.fault("%s %d stands at a step that is not there: %v", of, number, at)
	}
}

// into counts the ways into a block.
func (p *Procedure) into(block int) int {
	n := 0
	for _, b := range p.Blocks {
		for _, w := range b.Ways {
			if w.To == block {
				n++
			}
		}
	}
	return n
}

func (s *soundness) procedure(i int, p *Procedure) {
	const of = "the procedure"
	values := len(p.Values)
	s.in(p.Callers, len(s.of.Open), "an open part", of, i)
	for _, b := range p.Begins {
		s.in(b.Open, len(s.of.Open), "an open part", of, i)
		if b.At == nil {
			continue
		}
		s.at(*b.At, "the beginning of the procedure", i)
		if s.isStep(*b.At) {
			for _, v := range b.Passes {
				s.in(v, len(s.of.Procedures[b.At.Procedure].Values), "a value", of, i)
			}
		}
	}
	for _, v := range p.Takes {
		s.in(v, values, "a value", of, i)
		if v >= 0 && v < values && p.Values[v].Does != Parameter {
			s.fault("the procedure %d takes the value %d, which is no parameter", i, v)
		}
	}
	for n, v := range p.Values {
		for _, a := range v.Args {
			s.in(a, values, "a value", of, i)
		}
		switch {
		case v.Does == Meet && (v.Block < 0 || v.Block >= len(p.Blocks) || p.into(v.Block) != len(v.Args)):
			s.fault("the value %d of the procedure %d has not one value for each way into its block", n, i)
		case v.Does == Unknown && (v.Open < 0 || v.Open >= len(s.of.Open)):
			s.fault("the value %d of the procedure %d is not known, and nothing says why", n, i)
		case v.Does == OfStep && (v.By == nil || v.By.Procedure != i || !s.isStep(*v.By)):
			s.fault("the value %d of the procedure %d is given by no step of it", n, i)
		}
	}
	for n := range p.reached() {
		if b := p.Blocks[n]; b.Ends == "" && !slices.ContainsFunc(b.Ways, func(w Way) bool { return w.At == None }) {
			s.fault("control goes nowhere from the block %d of the procedure %d, and nothing says that it ends there", n, i)
		}
	}
	for _, b := range p.Blocks {
		for n, st := range b.Steps {
			s.in(st.On, len(s.of.State), "a state", of, i)
			s.in(st.Object, values, "a value", of, i)
			s.in(st.Open, len(s.of.Open), "an open part", of, i)
			s.in(st.Value, values, "a value", of, i)
			if (st.Does == Enter || st.Does == Start) && len(st.Runs) == 0 {
				s.fault("the procedure %d makes a call, and nothing says what runs", i)
			}
			for _, r := range st.Runs {
				s.run(i, p, r, st.Does == Start, func(kind WayKind) bool {
					return kind == Quit && r.Message || slices.ContainsFunc(b.Ways, func(w Way) bool { return w.Kind == kind && w.At == n })
				})
			}
		}
		for _, w := range b.Ways {
			s.in(w.To, len(p.Blocks), "a block", of, i)
			s.in(w.When, values, "a value", of, i)
			s.in(w.At, len(b.Steps), "a step", of, i)
			for _, v := range w.Gives {
				s.in(v, values, "a value", of, i)
			}
			if w.To != None && (w.Kind == Leave || len(w.Gives) > 0) {
				s.fault("a way of the procedure %d both stays in it and leaves it", i)
			}
		}
	}
}

// run holds a call to what the procedure it runs takes and gives; handled says that what leaves it in that way without coming
// back has a way on. Of an actor that is started it does not come back to the step, so no way leads on from there; the model
// has to say what it does to the others.
func (s *soundness) run(i int, p *Procedure, r Run, started bool, handled func(WayKind) bool) {
	for _, v := range append(append([]int{r.Raises}, r.Passes...), r.Gives...) {
		s.in(v, len(p.Values), "a value", "the procedure", i)
	}
	s.in(r.Open, len(s.of.Open), "an open part", "the procedure", i)
	s.in(r.Fails, len(s.of.Open), "an open part", "the procedure", i)
	s.in(r.Procedure, len(s.of.Procedures), "a procedure", "the procedure", i)
	for _, state := range r.Changes {
		s.in(state, len(s.of.State), "a state", "the procedure", i)
	}
	if r.Procedure == None {
		if r.Open == None {
			s.fault("the procedure %d does not follow a call, and nothing says why", i)
		}
		return
	}
	if r.Procedure < 0 || r.Procedure >= len(s.of.Procedures) {
		return
	}
	to := s.of.Procedures[r.Procedure]
	if len(r.Passes) != len(to.Takes) {
		s.fault("the procedure %d passes %d values to one that takes %d", i, len(r.Passes), len(to.Takes))
	}
	raises, quits := false, false
	for _, b := range to.Blocks {
		for _, w := range b.Ways {
			if w.To == None && w.Kind == Leave && len(w.Gives) != len(r.Gives) {
				s.fault("the procedure %d asks %d results of one that gives %d", i, len(r.Gives), len(w.Gives))
			}
			raises = raises || w.To == None && w.Kind == Raise
			quits = quits || w.To == None && w.Kind == Quit
		}
	}
	if started {
		if raises && r.Fails == None {
			s.fault("the procedure %d starts an actor that may fail, and nothing says what that does to the others", i)
		}
		return
	}
	if raises && !handled(Raise) {
		s.fault("the procedure %d (%s) runs one that may fail, and has no way for the failure: %s", i, s.of.Procedures[i].Of.Name, to.Of.Name)
	}
	if quits && !handled(Quit) {
		s.fault("the procedure %d (%s) runs one in which the actor may end, and has no way for that: %s", i, s.of.Procedures[i].Of.Name, to.Of.Name)
	}
}
