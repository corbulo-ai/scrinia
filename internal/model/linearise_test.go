package model

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestLinearise: C3 over a hierarchy given as "node: base base", unread nodes (whose bases are not known) marked by a
// leading '?'. Truths from the C3 definition ("The Python 2.3 Method Resolution Order" and its examples).
func TestLinearise(t *testing.T) {
	tests := []struct {
		name      string
		hierarchy []string
		root      string
		// mayHold, when set, lists the "u x" pairs an unread u is known never to hold
		never     []string
		wantLin   string
		wantKnown int
		wantOK    bool
	}{
		{name: "one chain", hierarchy: []string{"C: B", "B: A", "A:"}, root: "C", wantLin: "C B A", wantKnown: 3, wantOK: true},
		{name: "diamond", hierarchy: []string{"D: B C", "B: A", "C: A", "A:"}, root: "D", wantLin: "D B C A", wantKnown: 4, wantOK: true},
		{name: "the 2.3 MRO paper's example", hierarchy: []string{"A: B C", "B: D E", "C: D F", "D: O", "E: O", "F: O", "O:"}, root: "A",
			wantLin: "A B C D E F O", wantKnown: 7, wantOK: true},
		{name: "inconsistent order", hierarchy: []string{"Z: X Y", "X: A B", "Y: B A", "A:", "B:"}, root: "Z", wantOK: false},
		{name: "a base listed before its own base", hierarchy: []string{"C: A B", "B: A", "A:"}, root: "C", wantOK: false},
		{name: "a cycle", hierarchy: []string{"A: B", "B: A"}, root: "A", wantOK: false},
		{name: "an unread base last", hierarchy: []string{"C: A ?U", "A:"}, root: "C", wantLin: "C A ?U", wantKnown: 1, wantOK: true},
		{name: "an unread base last, known not to hold A", hierarchy: []string{"C: A ?U", "A:"}, root: "C", never: []string{"?U A"},
			wantLin: "C A ?U", wantKnown: 2, wantOK: true},
		{name: "an unread base first", hierarchy: []string{"C: ?U A", "A:"}, root: "C", never: []string{"?U A"}, wantLin: "C ?U A",
			wantKnown: 1, wantOK: true},
		{name: "an unread base below the chain", hierarchy: []string{"C: B", "B: ?U"}, root: "C", wantLin: "C B ?U", wantKnown: 2,
			wantOK: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bases := map[string][]string{}
			for _, h := range tt.hierarchy {
				n, bs, _ := strings.Cut(h, ":")
				bases[n] = strings.Fields(bs)
			}
			never := map[string]bool{}
			for _, p := range tt.never {
				never[p] = true
			}
			lin, known, ok := Linearise(tt.root, func(n string) []string { return bases[n] },
				func(n string) bool { return !strings.HasPrefix(n, "?") },
				func(u, x string) bool { return !never[u+" "+x] })
			require.Equal(t, tt.wantOK, ok)
			require.Equal(t, tt.wantLin, strings.Join(lin, " "))
			require.Equal(t, tt.wantKnown, known)
		})
	}
}
