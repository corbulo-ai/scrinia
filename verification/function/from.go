package function

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// From tells where the value comes from that the step of the function in is passed at a position. No model has to hold the program
// for it, and no engine is asked: the graph follows a value itself.
type From func(ctx context.Context, step, in model.Subject, argument int) (*model.Origins, error)

// notKnownFrom is what a place lacks for which the graph names nothing that its value may come from.
const notKnownFrom = "where the value comes from: nothing is known that it may come from"

// Check is what is found of a check that a value comes from nothing that is chosen outside the program: that it is so, what else has
// to be known for it, or an origin outside from which it comes as it was.
func (f From) Check(ctx context.Context, m *model.Model, c model.Check) ([]verification.Found, error) {
	if f == nil {
		return nil, errors.New("nobody tells where a value comes from")
	}
	at := c.At[len(c.At)-1]
	in := m.Procedures[at.Procedure]
	step := in.Blocks[at.Block].Steps[at.Step].Of
	var lacks lacking
	for _, o := range c.Open {
		lacks.add(m.Open[o])
	}
	if len(c.Arguments) == 0 && len(c.Open) == 0 {
		return nil, fmt.Errorf("the check does not say which value it is of")
	}
	out := []verification.Found{}
	safe := verification.Found{Of: step.Name, Never: true}
	for _, argument := range c.Arguments {
		of, err := f(ctx, step, in.Of, argument)
		if err != nil {
			return nil, err
		}
		for _, o := range of.Open {
			lacks.add(o)
		}
		if len(of.Of) == 0 && len(of.Open) == 0 {
			lacks.missing = append(lacks.missing, verification.Missing{Kind: verification.Lack(model.WhichValue), What: notKnownFrom, Places: placesOf(step.Place)})
		}
		for _, o := range of.Of {
			for _, open := range o.Open {
				lacks.add(open)
			}
			switch {
			case o.Outside && len(o.Open) == 0:
				out = append(out, comesFrom(step, o))
			case !o.Outside && len(o.Open) == 0:
				safe.RestsOn = restsOn(safe.RestsOn, o.Is, o.Of.Place)
			}
		}
	}
	if len(lacks.missing) > 0 {
		safe = verification.Found{Of: step.Name, Lacks: lacks.missing}
	}
	return append(out, safe), nil
}

// comesFrom is what is found of an origin outside from which the value comes as it was.
func comesFrom(step model.Subject, o model.Origin) verification.Found {
	out := verification.Found{Of: step.Name, As: o.Of.Name, ReachNotKnown: o.ReachNotKnown,
		RestsOn: []verification.Assumption{{Text: o.Is, Places: placesOf(o.Of.Place)}}}
	for _, p := range o.Way {
		out.Through = append(out.Through, verification.Step{Function: p.In.Name, Place: p.Of.Place, Does: p.Of.Name})
	}
	if o.ReachNotKnown {
		out.Needs = []verification.Missing{{Kind: verification.LacksReach, What: "whether an entry reaches the functions on its way", Places: placesOf(o.Of.Place)}}
	}
	return out
}

// lacking are what is missing, one for all places that lack the same.
type lacking struct{ missing []verification.Missing }

func (l *lacking) add(o model.Open) {
	at := o.About[0].Place
	kind := verification.Lack(o.Reason)
	i := slices.IndexFunc(l.missing, func(m verification.Missing) bool { return m.Kind == kind && m.What == o.Why })
	if i < 0 {
		l.missing = append(l.missing, verification.Missing{Kind: kind, What: o.Why, Places: placesOf(at), Ours: !o.Reason.Blank()})
	} else if at != "" && !slices.Contains(l.missing[i].Places, at) {
		l.missing[i].Places = append(l.missing[i].Places, at)
	}
}

func restsOn(all []verification.Assumption, text, place string) []verification.Assumption {
	i := slices.IndexFunc(all, func(a verification.Assumption) bool { return a.Text == text })
	if i < 0 {
		return append(all, verification.Assumption{Text: text, Places: placesOf(place)})
	}
	if place != "" && !slices.Contains(all[i].Places, place) {
		all[i].Places = append(all[i].Places, place)
	}
	return all
}
