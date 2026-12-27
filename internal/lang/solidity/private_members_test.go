package solidity

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestVariableOfUnstatedSight: a record of an older header walk does not say that a base's variable is private. A name that
// another declaration has too is then not known (which of the two the contract sees is what the record lacks); one that only
// that variable has is the variable, for the program compiles; and a contract sees its own whatever its record says. With
// the record stating it, each name is the one solc 0.8.30 takes.
func TestVariableOfUnstatedSight(t *testing.T) {
	t.Parallel()
	const src = `pragma solidity ^0.8.20;
uint256 constant limit = 7;
abstract contract Base {
    uint256 internal tool;
    function floor() internal pure returns (uint256) { return 7; }
}
abstract contract Tools {
    uint256 private tool;
    uint256 private limit;
    uint256 private floor;
    uint256 internal only;
}
contract Job is Base, Tools { uint256 internal mine; }
contract Late is Tools, Base {}
contract Own is Tools { uint256 internal tool; }
`
	known := map[string]string{"Job.tool": "state Base", "Job.only": "state Tools", "Job.mine": "state Job", "Job.floor": "function Base",
		"Job.limit": "not a member", "Tools.tool": "state Tools", "Late.tool": "state Base", "Late.floor": "function Base",
		"Own.tool": "state Own"}
	unstated := map[string]string{"Job.tool": "unknown", "Job.only": "state Tools", "Job.mine": "state Job", "Job.floor": "unknown",
		"Job.limit": "unknown", "Tools.tool": "state Tools", "Late.tool": "unknown", "Late.floor": "function Base",
		"Own.tool": "state Own"}
	for name, c := range map[string]struct {
		stated bool
		want   map[string]string
	}{"stated": {true, known}, "unstated": {false, unstated}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, _ := planned(t, map[string]string{"src/Job.sol": src})
			p := st.plan
			f := slices.IndexFunc(p.files, func(x lang.File) bool { return x.Path == "src/Job.sol" })
			require.GreaterOrEqual(t, f, 0)
			if !c.stated {
				for _, k := range p.headers[f].Contracts {
					for i := range k.Vars {
						k.Vars[i].Sight = sightUnstated
					}
				}
			}
			got := map[string]string{}
			for q := range c.want {
				owner, member, _ := strings.Cut(q, ".")
				r, ok := (&bx{p: p, f: f}).memberRef(ckey{f, owner}, member)
				switch {
				case !ok:
					got[q] = "not a member"
				case r.kind == refState:
					got[q] = "state " + r.owner.name
				case r.kind == refFuncs:
					got[q] = "function " + r.fns[0].owner.name
				case r.kind == refUnknown:
					require.Equal(t, model.ReasonNotBuilt, r.why)
					got[q] = "unknown"
				}
			}
			require.Equal(t, c.want, got)
		})
	}
}
