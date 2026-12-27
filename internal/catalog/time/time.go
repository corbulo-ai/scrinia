// Package time is the catalogue of time: a callable scheduled to run later on another goroutine.
package time

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "time"

// Package is the time catalogue package.
var Package = &c.Package{ID: 8, Name: "time", Entries: entries()}

func entries() []c.Entry {
	a1 := c.Arg(1)
	return []c.Entry{
		// src/time/sleep.go AfterFunc: f runs in its own goroutine once the duration has elapsed, after the call returns
		c.Rule(c.Fn(pkg, "AfterFunc"), c.Entry{Events: []c.Event{{Kind: c.EventSchedule, Object: a1}}, Labels: []model.LabelKind{model.LabelSchedule},
			Summary: &c.Summary{Params: 2, NResults: 1, Callbacks: []c.Callback{{Function: a1, When: c.WhenLater}}}}),
		c.Rule(c.Fn(pkg, "Sleep"), c.Entry{Labels: []model.LabelKind{model.LabelSleep}}),
	}
}
