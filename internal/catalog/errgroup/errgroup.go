// Package errgroup is the catalogue of golang.org/x/sync/errgroup: Go spawns its argument on the group, Wait joins
// every function the group spawned.
package errgroup

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "golang.org/x/sync/errgroup"

// Package is the errgroup catalogue package.
var Package = &c.Package{ID: 22, Name: "errgroup", Entries: entries()}

func entries() []c.Entry {
	recv, a0 := c.Recv(), c.Arg(0)
	return []c.Entry{
		c.Rule(c.M(pkg, "Group", "Go"), c.Entry{Events: []c.Event{{Kind: c.EventSpawn, Object: recv}}, Labels: []model.LabelKind{model.LabelJoin, model.LabelSpawn},
			Summary: &c.Summary{Params: 1, Callbacks: []c.Callback{{Function: a0, When: c.WhenLater}}}}),
		c.Rule(c.M(pkg, "Group", "TryGo"), c.Entry{Events: []c.Event{{Kind: c.EventSpawn, Object: recv}}, Labels: []model.LabelKind{model.LabelJoin, model.LabelSpawn},
			Summary: &c.Summary{Params: 1, NResults: 1, Callbacks: []c.Callback{{Function: a0, When: c.WhenLater}}}}),
		// SetLimit(n): at most n of the group's functions run at once, a number below zero is no limit, zero lets none
		// start (errgroup.go:134-151 at v0.17.0, v0.19.0 and v0.25.0); a group has no limit until then (sem is nil)
		c.Rule(c.M(pkg, "Group", "SetLimit"), c.Entry{Roles: []c.OperandRole{{Role: model.EffectSize, At: a0}, {Role: model.EffectSizeNegativeUnlimited, At: a0}}}),
		c.Rule(c.Fn(pkg, "WithContext"), c.Entry{Roles: []c.OperandRole{{Role: model.EffectSizeUnlimited}},
			// errgroup.go at v0.17.0, v0.19.0 and v0.25.0: ctx, cancel := context.WithCancelCause(ctx) (withCancelCause at
			// v0.17.0, the same); return &Group{cancel: cancel}, ctx. The group is new and has no limit; the context is a
			// child of the one given, made as context.WithCancelCause makes it. The cancel function stays in the group:
			// what Go and Wait do with it is theirs to state.
			Summary: &c.Summary{Params: 1, NResults: 2, Complete: true, Panics: true, Flows: c.ContextFromParent(c.Res(1)),
				Callbacks: c.ContextParentMethods(c.Res(1), false), Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}, {Slot: 1, Fresh: true, Nil: c.NilNever}}}}),
		c.Rule(c.M(pkg, "Group", "Wait"), c.Entry{Events: []c.Event{{Kind: c.EventJoin, Object: recv}}, Labels: []model.LabelKind{model.LabelJoin}}),
	}
}
