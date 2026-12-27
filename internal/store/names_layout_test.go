package store

import (
	"context"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// fewerValueNames is the names text an earlier code stated when the enum or bit set on the line starting with prefix
// had one value name fewer (its last): the same plans, only the value names differ, as when a release adds a flag.
func fewerValueNames(t *testing.T, text []byte, prefix string) []byte {
	t.Helper()
	lines := strings.Split(string(text), "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, prefix) {
			continue
		}
		f := strings.Fields(l)
		require.Greater(t, len(f), 3, "%q has a value name to drop", l)
		lines[i] = strings.Join(f[:len(f)-1], " ")
		return []byte(strings.Join(lines, "\n"))
	}
	require.FailNow(t, "no names line starts with "+prefix)
	return nil
}

// layoutWith is the layout an earlier code whose names text was names (and whose plans are this code's) stamped.
func layoutWith(t *testing.T, names []byte) [32]byte {
	t.Helper()
	h, err := layoutOf(names, storedSets...)
	require.NoError(t, err)
	b, err := hex.DecodeString(h)
	require.NoError(t, err)
	var out [32]byte
	copy(out[:], b)
	return out
}

// TestNamesChangeIsANewLayout: a store holding a generation written by a code whose names text differs from this
// code's only in an enum's value names (a release that adds a flag, model.LocalFlags gaining LocalConfined) keeps
// that generation's names and publishes this code's beside them; each generation is read by its own names. Before,
// the layout hash covered only the plans, so both codes stamped one layout and publishing was refused as corrupt
// ("the store keeps other names for layout … than a generation of it states").
func TestNamesChangeIsANewLayout(t *testing.T) {
	ctx := context.Background()
	d := otherStore(t)
	oldNames := fewerValueNames(t, ownNames, "bits LocalFlags ")
	oldLayout := layoutWith(t, oldNames)

	// the earlier code published generation 1: its names kept under its layout, its manifest stating them
	require.NoError(t, d.PutNames("p", oldLayout, oldNames))
	publishLayout(t, d, "c1", oldLayout, string(oldNames))
	// this code publishes generation 2 beside it
	publishGen(t, d, "c2")

	require.NotEqual(t, mustHex(LayoutHash), oldLayout, "a names change is a new layout")
	got, err := d.Names(oldLayout)
	require.NoError(t, err)
	require.Equal(t, oldNames, got, "the earlier generation's names stay kept")
	got, err = d.Names(mustHex(LayoutHash))
	require.NoError(t, err)
	require.Equal(t, ownNames, got)

	for gen, want := range map[int]struct {
		commit string
		other  bool
	}{1: {"c1", true}, 2: {"c2", false}} {
		g, err := d.OpenReader(ctx, "p", "r", gen)
		require.NoError(t, err)
		require.Equal(t, want.commit, g.Manifest.Strings.At(g.Manifest.Head.Commit))
		require.Equal(t, want.other, g.OtherNames(), "generation %d is read by its own names", gen)
		require.NoError(t, g.Close())
	}
	res, err := d.StoreNames(ctx, "p")
	require.NoError(t, err, "the backfill keeps both")
	require.Equal(t, 2, res.Layouts)
}

// TestLayoutHashCoversNames: whatever the names text states, enum and bit value names included, changing it changes
// the layout, so one layout has one names text (Dir.PutNames). Each kind of names line is changed in turn.
func TestLayoutHashCoversNames(t *testing.T) {
	own := mustHex(LayoutHash)
	require.Equal(t, own, layoutWith(t, ownNames))
	text := string(ownNames)
	changed := map[string][]byte{
		"a bit set's value names": fewerValueNames(t, ownNames, "bits "),
		"an enum's value names":   fewerValueNames(t, ownNames, "enum "),
		"an enum's type name":     []byte(strings.Replace(text, "enum ", "enum X", 1)),
		"a leaf renamed":          []byte(renamedAddr(t)(text)),
		"a set's name":            []byte(strings.Replace(text, "\nset ", "\nset X", 1)),
	}
	seen := map[[32]byte]string{own: "this code's"}
	for name, n := range changed {
		require.NotEqual(t, text, string(n), name)
		l := layoutWith(t, n)
		prev, dup := seen[l]
		require.False(t, dup, "%s gives the layout of %s", name, prev)
		seen[l] = name
	}
}
