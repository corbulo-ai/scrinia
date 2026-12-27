package gql

import (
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
	if len(form) != 5 || form[0] != "Solidity" {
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
