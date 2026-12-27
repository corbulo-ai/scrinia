package gql

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// wrapping are the operators whose overflow a build may decide (the others panic alike in every build, or cannot overflow).
var wrapping = []string{"Add", "Sub", "Mul", "Neg", "Shl", "Shr"}

// overflowIn answers in which builds operation n panics where its result does not fit (query.Reader OverflowBuilds).
// Null only where it is known that no build decides it; where the type that would tell is not known, a list with no row and
// the gap.
func (e *Engine) overflowIn(ctx context.Context, n *query.Node, a map[string]any) (any, error) {
	marked := slices.Contains(attrs(n, "mayPanic"), "OverflowChecked")
	operator := attr(n, "op") == "Operator" && slices.Contains(wrapping, attr(n, "opSub"))
	call, open := attr(n, "op") == "Call" || attr(n, "op") == "OpaqueCall", attr(n, "opOpen")
	if !marked && !operator && !call {
		return (*obj)(nil), nil
	}
	all, recorded, err := e.rn.rd.OverflowBuilds(ctx, n.Handle)
	if err != nil {
		return nil, fmt.Errorf("gql: the builds of %s: %w", place(n), err)
	}
	if recorded && !marked {
		// an operator whose operand's type is open, a call whose receiver's is: in a package whose builds decide overflow it
		// may be one of theirs
		undecided := operator && open != "" || call && open == "MissingType"
		if len(all) == 0 || !undecided {
			return (*obj)(nil), nil
		}
		g := buildGap(open, place(n), "the type the operation is on: whether its overflow is an integer's, which the build decides")
		return pagedList("OverflowBuildList", nil, []*obj{g}, overflowBuildRow), nil
	}
	profile := strArg(a, "profile")
	var rows []query.OverflowBuild
	gaps := []*obj{}
	for _, b := range all {
		if profile != "" && b.Profile != profile {
			continue
		}
		at := b.Workspace
		if b.Path != "" {
			at = fmt.Sprintf("%s:%d", b.Path, b.Line)
		}
		of := "whether profile " + b.Profile + " of workspace " + b.Workspace + " checks overflow here"
		if b.Elsewhere { // no build of its own: a place that changes another row's for some commands
			g := buildGap(b.Open, at, of+": the setting there may say otherwise")
			g.vals["kind"] = "not_modelled"
			gaps = append(gaps, g)
			continue
		}
		if b.Open != "" {
			gaps = append(gaps, buildGap(b.Open, at, of))
		}
		rows = append(rows, b)
	}
	if !recorded || len(all) == 0 {
		gaps = append(gaps, notRecorded("how the package of "+place(n)+" is built is not recorded"))
	}
	return pagedList("OverflowBuildList", rows, gaps, overflowBuildRow), nil
}

func overflowBuildRow(b query.OverflowBuild) *obj {
	o := newObj("OverflowBuild")
	o.vals["workspace"], o.vals["profile"], o.vals["host"] = b.Workspace, b.Profile, b.Host
	o.vals["isDefault"], o.vals["open"], o.vals["place"] = b.Default, nilIfEmpty(b.Open), nil
	if b.Path != "" {
		o.vals["place"] = fmt.Sprintf("%s:%d", b.Path, b.Line)
	}
	switch {
	case b.Open != "":
		o.vals["checks"] = "Unknown"
	case b.Checks:
		o.vals["checks"] = "On"
	default:
		o.vals["checks"] = "Off"
	}
	return o
}
