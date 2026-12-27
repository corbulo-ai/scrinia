package rust

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Modules that glob-import each other resolve each name once per cycle, not once per path through it. vaultwarden's
// models modules each `use super::*` while their parent does `pub use self::m::*` for every one of them. A name
// was looked up again on every path through that cycle, because an answer cut by a cycle was never kept, and the
// binary's resolution ran for hours. The cases count resolutions instead of timing them, so a blow-up fails the count.
func TestGlobCycleResolvesOnce(t *testing.T) {
	t.Parallel()
	const mods = 14
	table := func() *crateTable {
		ct := &crateTable{unitID: "app", edition: "2021", containers: map[string]*container{}, memo: map[lookupKey][]entry{},
			busy: map[lookupKey]int{}, useMemo: map[*scopedUse][]entry{}, useBusy: map[*scopedUse]int{},
			provisional: map[lookupKey]provisional{}, useProvisional: map[*scopedUse]provisional{}}
		root := ct.container("")
		for i := range mods {
			m := fmt.Sprintf("m%d", i)
			ct.add("", m, entry{kind: eMod, ns: nsType, crate: "app", path: m, vis: visPrivate})
			root.globs = append(root.globs, &scopedUse{f: useFact{Path: []string{"self", m}, Glob: true, Vis: visPub}, scope: ""})
			ct.add(m, "S"+m, entry{kind: eStruct, ns: nsType | nsValue, crate: "app", path: m + "::S" + m, vis: visPub})
			c := ct.container(m)
			c.globs = append(c.globs, &scopedUse{f: useFact{Path: []string{"super"}, Glob: true, Vis: visPrivate}, scope: m})
		}
		// a module importing several crates' contents by glob: each crate's name is first looked up in the module,
		// through its other globs (`use diesel::prelude::*;` beside `use rocket::serde::*;` …)
		many := ct.container("many")
		ct.add("", "many", entry{kind: eMod, ns: nsType, crate: "app", path: "many", vis: visPrivate})
		for i := range mods {
			many.globs = append(many.globs, &scopedUse{f: useFact{Path: []string{fmt.Sprintf("dep%d", i), "prelude"}, Glob: true,
				Vis: visPrivate}, scope: "many"})
		}
		return ct
	}
	tests := []struct {
		name  string
		scope string
		look  string
		want  string // the entry's path; "" none
	}{
		{name: "a sibling's struct through the parent's glob", scope: "m0", look: "Sm13", want: "m13::Sm13"},
		{name: "a module's own struct", scope: "m7", look: "Sm7", want: "m7::Sm7"},
		{name: "a name no module declares", scope: "m3", look: "Missing"},
		{name: "a name from the root", scope: "", look: "Sm5", want: "m5::Sm5"},
		{name: "a name no crate glob brings", scope: "many", look: "Missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ct := table()
			got := ct.lookup(tt.scope, tt.look, nsType)
			if tt.want == "" {
				assert.Empty(t, got)
			} else {
				require.NotEmpty(t, got)
				assert.Equal(t, tt.want, got[0].path)
			}
			// each (module, name) lookup and each glob leaf is resolved at most a few times: once provisionally inside the
			// cycle, again once the cycle's root is answered
			assert.LessOrEqual(t, ct.serial, 8*mods*mods, "resolutions")
		})
	}
}
