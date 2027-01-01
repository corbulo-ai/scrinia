package bindings

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// startsRow are the operations that make another actor run something, or make it run later, and the functions that these are in.
type startsRow struct {
	ops, in map[string]bool
	all     bool
}

func (c *Code) whereStarts(ctx context.Context, ask Ask) (*startsRow, error) {
	return made(ctx, c, c.startsAt, "", func(ctx context.Context) (*startsRow, error) {
		var effects []string
		for _, b := range Table() {
			if b.List == Effects && b.Acts == model.Start {
				effects = append(effects, b.Entry)
			}
		}
		var data struct {
			Ops list[touch] `json:"ops"`
		}
		if err := read(ctx, ask, "waiting", map[string]any{"effects": effects}, &data); err != nil {
			return nil, fmt.Errorf("where the application starts something: %w", err)
		}
		out := &startsRow{ops: map[string]bool{}, in: map[string]bool{}, all: data.Ops.Complete}
		for _, o := range data.Ops.Rows {
			out.ops[o.ID], out.in[o.Owner.key()] = true, true
		}
		return out, nil
	})
}

// startedBy is what the operation may start that goes on when it is over: whether it, or a function of the application that its call
// comes to, starts anything, and all functions that it then may be. all is false where the call comes to more than these.
func (c *Code) startedBy(ctx context.Context, ask Ask, id string, runs []named) (starts bool, of []named, all bool, err error) {
	where, err := c.whereStarts(ctx, ask)
	if err != nil {
		return false, nil, false, err
	}
	starts, all = where.ops[id], where.all
	for _, f := range runs {
		if f.Place == "" {
			continue
		}
		below, err := c.belowOf(ctx, ask, f)
		if err != nil {
			return false, nil, false, err
		}
		of, all = append(append(of, f), below.Callees.Rows...), all && below.Callees.Complete
	}
	return starts || slices.ContainsFunc(of, func(f named) bool { return where.in[f.key()] }), of, all, nil
}

// GoesOn are those of asked, by their numbers, that the graph has settled and whose row starts something that goes on when the row is
// over: what the graph follows behind the row is without that, so where a rule may hold at no place it is to be run.
func (c *Code) GoesOn(ctx context.Context, ask Ask, asked []Asked) (out []int, err error) {
	for i, a := range asked {
		if !a.Settled || a.Says.form != model.CheckApart || a.Row.Type == aFunction {
			continue
		}
		var data struct {
			At list[struct {
				ID        string  `json:"id"`
				Callee    []named `json:"callee"`
				Callbacks []struct {
					Function named `json:"function"`
				} `json:"callbacks"`
			}] `json:"at"`
		}
		if err := read(ctx, ask, "runs", callsAt{a.Row.Place, calls()}, &data); err != nil {
			return nil, fmt.Errorf("what the row at %s runs: %w", a.Row.Place, err)
		}
		for _, o := range data.At.Rows {
			if o.ID != a.Row.ID {
				continue
			}
			runs := slices.Clone(o.Callee)
			for _, by := range o.Callbacks {
				runs = append(runs, by.Function)
			}
			starts, _, _, err := c.startedBy(ctx, ask, o.ID, runs)
			if err != nil {
				return nil, err
			}
			if starts {
				out = append(out, i)
			}
		}
	}
	return out, nil
}

// Unsettled is what is asked where the graph's answer is without what the row leaves running.
func (a Asked) Unsettled() Asked {
	a.Settled, a.Open = false, []model.Open{leavesBehind.open(model.ACall, a.Row)}
	return a
}

// goesOn finds whether what the call of the row starts may come to what the rule names.
func (c *chain) goesOn(ctx context.Context, m *mark) error {
	if m.begunBy == nil || m.form != model.CheckApart {
		return nil
	}
	runs := slices.Concat(m.begunBy.callees, m.begunBy.of.hands)
	starts, of, all, err := c.code.startedBy(ctx, c.ask, m.of.ID, runs)
	if err != nil || !starts {
		return err
	}
	at := slices.IndexFunc(of, c.mayDo)
	switch {
	case at >= 0:
		o := goesOnTo.open(model.Together, m.of)
		o.Read = of[at].Name
		m.open = append(m.open, o)
	case !all:
		m.open = append(m.open, goesOnTo.open(model.Together, m.of))
	}
	return nil
}
