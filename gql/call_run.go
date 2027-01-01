package gql

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// outsideCalls is how each member of an address, and each call instruction of inline assembly, runs its callee.
var outsideCalls = map[string]string{"call": "Call", "send": "Call", "transfer": "Call", "staticcall": "StaticCall",
	"delegatecall": "DelegateCall", "callcode": "CallCode"}

// runsAs is how call n of a contract runs its callee (CallRun), or the reason that is not known; neither for a value that is no such call.
// It reads what the index states of the call: callForm, callFormOpen and callBuilds (memgraph call_form.go).
func runsAs(n *query.Node) (how, why string) {
	form := strings.Split(attr(n, "callForm"), "\t")
	if len(form) != 5 || form[0] != solidity {
		return "", attr(n, "callFormOpen")
	}
	name, effect := form[3], form[4]
	builtin := form[2] == "solidity:builtin" // the package of the language's builtin declarations
	switch form[1] {
	case "named":
		if builtin {
			return outsideCalls[name], "" // none for a creation
		}
		return "", attr(n, "callFormOpen")
	case "local":
		if name == "_" { // a modifier runs the rest of the function
			return "Own", ""
		}
		return "", "NotBuilt" // a function value: whether it is external is not stored
	case "creation":
		return "", ""
	case "delegated":
		return "DelegateCall", ""
	case "own":
		if builtin {
			return "", ""
		}
		return "Own", ""
	}
	switch effect {
	case "Mutating", "Payable":
		return "Call", ""
	case "View", "Pure":
		return staticByBuild(attrs(n, "callBuilds"))
	}
	return "", "MissingType" // the callee's declaration is not held
}

// staticByBuild is how a call of a view function through a contract's type runs. solc emits STATICCALL for it from 0.5.0 on, where the target
// machine has the instruction (Solidity documentation, "View Functions"; "0.5.0 Breaking Changes"): StaticCall where every build is so, Call
// where none is.
func staticByBuild(builds []string) (how, why string) {
	if len(builds) == 0 {
		return "", "Unpinned"
	}
	for _, b := range builds {
		p := strings.Split(b, "\t")
		if len(p) != 4 {
			return "", "InternalFailure"
		}
		// whole numbers that fail past their range: the file's own pragmas admit compilers from 0.8.0 on alone, whichever the build takes
		from8, version, target := p[0] == "Fails", p[1], p[2]
		one := ""
		switch {
		case p[3] != "" && p[3] != "Unpinned":
			return "", p[3]
		case beforeStaticCall[target]:
			one = "Call"
		case from8 || version != "" && fromHalf(version):
			one = "StaticCall"
		case version != "":
			one = "Call"
		default:
			return "", "Unpinned"
		}
		if how != "" && how != one {
			return "", "BuildModeDependent"
		}
		how = one
	}
	return how, ""
}

// beforeStaticCall are the machine versions without STATICCALL (EIP-214 is part of byzantium).
var beforeStaticCall = map[string]bool{"homestead": true, "tangerineWhistle": true, "spuriousDragon": true}

// fromHalf reports a compiler version from 0.5.0 on.
func fromHalf(version string) bool {
	major, rest, _ := strings.Cut(version, ".")
	minor, _, _ := strings.Cut(rest, ".")
	a, errA := strconv.Atoi(major)
	b, errB := strconv.Atoi(minor)
	return errA == nil && errB == nil && (a > 0 || b >= 5)
}

// solidity is the one language whose calls say how they run their callee.
const solidity = "Solidity"

// runningAs narrows find, the calls that ops(a) lists over a scope, to those that run their callee as a's runsAs says. How a call runs is told
// by several facts of it at once, which no find compares, so the calls are found first and the answer names those that remain. notKnown adds
// to the list a gap for each call of which it is not known.
func (e *Engine) runningAs(a map[string]any, find func(scope) (recipe, error)) (narrowed func(context.Context, scope) (recipe, error), notKnown func(context.Context, *obj, scope) error) {
	asked := listArg(a, "runsAs")
	narrowed = func(ctx context.Context, sc scope) (recipe, error) {
		r, err := find(sc)
		if err != nil {
			return nil, err
		}
		s, err := e.rn.run(ctx, r)
		if err != nil {
			return nil, err
		}
		var calls []string
		for _, n := range wrap(s).results() {
			if how, _ := runsAs(n); slices.Contains(asked, how) {
				calls = append(calls, n.Handle)
			}
		}
		if len(calls) == 0 {
			return combined(query.AskMinus, r, r), nil
		}
		those, err := queryStep(map[string]any{"ask": "follow", "direction": "forward", "rules": []any{},
			"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"value"}}}}}, calls, true)
		if err != nil {
			return nil, err
		}
		return combined(query.AskIntersect, r, recipe{those}), nil
	}
	notKnown = func(ctx context.Context, o *obj, sc scope) error {
		r, err := find(sc)
		if err != nil {
			return err
		}
		s, err := e.rn.run(ctx, r)
		if err != nil {
			return err
		}
		var gaps []*obj
		for _, n := range wrap(s).results() {
			if how, why := runsAs(n); how == "" && why != "" {
				gaps = append(gaps, buildGap(why, place(n), "how this call runs its callee is not known, so it may be one of those asked: read what it is called on"))
			}
		}
		if other, err := e.noSolidity(ctx, strArg(a, "language")); err != nil {
			return err
		} else if other != "" {
			gaps = append(gaps, notRecorded(other))
		}
		if len(gaps) > 0 {
			addGaps(o, gaps)
		}
		return nil
	}
	return narrowed, notKnown
}

// noSolidity says why no call can have a runsAs, where the calls asked are of another language or the graph has no contract; "" where they can.
func (e *Engine) noSolidity(ctx context.Context, language string) (string, error) {
	const only = "runsAs is told of calls in Solidity alone: "
	if language != "" && language != solidity {
		return only + "calls in " + language + " have none", nil
	}
	f, err := findStep([]string{"file"}, when{"language": []string{solidity}})
	if err != nil {
		return "", err
	}
	s, err := e.rn.run(ctx, recipe{f})
	if err != nil {
		return "", fmt.Errorf("gql: the contracts of the graph: %w", err)
	}
	if len(s.Result) == 0 {
		return only + "this graph has no contract", nil
	}
	return "", nil
}
