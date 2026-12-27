// Package semaphore is the catalogue of golang.org/x/sync/semaphore: acquiring and releasing weighted tokens, and how
// many there are (NewWeighted(n): semaphore.go:19-26 at v0.17.0, v0.19.0 and v0.25.0).
package semaphore

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "golang.org/x/sync/semaphore"

// Package is the semaphore catalogue package.
var Package = &c.Package{ID: 23, Name: "semaphore", Entries: entries(), Cells: []c.Cell{
	{Name: size, Source: "x/sync@v0.19.0 semaphore/semaphore.go: Weighted.size, written by NewWeighted alone"},
}}

// size is the number of tokens a semaphore was made with.
const size = "semaphore.Weighted#size"

func entries() []c.Entry {
	recv := c.Recv()
	acq := c.Entry{Events: []c.Event{{Kind: c.EventAcquire, Object: recv}}, Labels: []model.LabelKind{model.LabelAcquire}}
	return []c.Entry{
		// a new semaphore holding the number, and nothing else (the same three versions)
		c.Rule(c.Fn(pkg, "NewWeighted"), c.Entry{Roles: []c.OperandRole{{Role: model.EffectSize, At: c.Arg(0)}},
			Summary: &c.Summary{Params: 1, NResults: 1, Complete: true, PanicsOnly: "a number below zero (v0.25.0; none at v0.17.0 and v0.19.0)",
				Flows:   []c.Flow{{From: c.Arg(0), To: c.CellOf(c.Res(0), size), How: c.HowCopy}},
				Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}}),
		c.Rule(c.M(pkg, "Weighted", "Acquire"), acq),
		c.Rule(c.M(pkg, "Weighted", "TryAcquire"), acq),
		c.Rule(c.M(pkg, "Weighted", "Release"), c.Entry{Events: []c.Event{{Kind: c.EventRelease, Object: recv}}, Labels: []model.LabelKind{model.LabelRelease}}),
	}
}
