package store

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// LinkAbsent is why unit u's link facts (links, directories, call-layer portions) are absent: its link scan or
// link unit failed alone. ReasonInvalid when they exist.
func (g *Generation) LinkAbsent(u uint32) model.Reason {
	if t := &g.Manifest.Units; int(u) < len(t.LinkAbsent) {
		return t.LinkAbsent[u]
	}
	return model.ReasonInvalid
}

// linkAbsent is the *AbsentError of a read of unit u's link facts when they are absent.
func (g *Generation) linkAbsent(u uint32) error {
	if r := g.LinkAbsent(u); r != model.ReasonInvalid {
		return &AbsentError{What: fmt.Sprintf("link facts of unit %d", u), Reason: r}
	}
	return nil
}

// CallAbsent is why unit u's call-layer portions are absent: its link or its calls unit failed alone. ReasonInvalid
// when they exist.
func (g *Generation) CallAbsent(u uint32) model.Reason {
	if t := &g.Manifest.Units; int(u) < len(t.CallAbsent) {
		return t.CallAbsent[u]
	}
	return model.ReasonInvalid
}

// CallableCount is the number of unit u's callables with bodies.
func (g *Generation) CallableCount(u uint32) int {
	if t := &g.Manifest.Units; int(u) < len(t.Callables) {
		return int(t.Callables[u])
	}
	return 0
}
