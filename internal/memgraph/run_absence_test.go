package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRunAbsences_nameHeldAttributesAndDeclaredFamilies: every attribute runAttrs reads from a publication record is a
// held attribute, and every family runFamilies builds from one is a declared family: a misspelt name would leave
// the record's absence off the answers that read it.
func TestRunAbsences_nameHeldAttributesAndDeclaredFamilies(t *testing.T) {
	t.Parallel()
	for run, as := range runAttrs {
		for a := range as {
			require.NotNil(t, heldAttrs[a], "%s: %s is no held attribute", run, a)
		}
	}
	for run, fs := range runFamilies {
		for f := range fs {
			require.NotEmpty(t, familyDecl(f).Pairs, "%s: family %v is not declared", run, f)
		}
	}
}

// TestQueryReads_collectsFamiliesAndAttributes: a decoded query's reads hold the families and held attributes it
// names, its sub-queries' included (the decoder's famOf and attrs).
func TestQueryReads_collectsFamiliesAndAttributes(t *testing.T) {
	t.Parallel()
	d, err := UserQuery([]byte(`{"ask": "find", "start": {"kinds": ["callable"], "when": {"reachedClosed": ["yes"]}}}`))
	require.NoError(t, err)
	require.True(t, d.reads.attrs["reachedClosed"])
	require.Empty(t, d.reads.fams)
	q, err := Query("callers")
	require.NoError(t, err)
	require.NotEmpty(t, q.reads.fams, "a written follow names its rules' families")
}

// TestQueryReads_collectsNodeKinds: a decoded query's reads hold the node kinds it names (its starts), so a find of
// the nodes only a publication record makes (a collection) carries that record's absence (runKinds).
func TestQueryReads_collectsNodeKinds(t *testing.T) {
	t.Parallel()
	d, err := UserQuery([]byte(`{"ask": "find", "start": {"kinds": ["collection"]}}`))
	require.NoError(t, err)
	require.True(t, d.reads.kinds[KindCollection])
	for run, ks := range runKinds {
		for k := range ks {
			require.NotEmpty(t, k.String(), "%s: kind %d has no name", run, k)
		}
	}
}
