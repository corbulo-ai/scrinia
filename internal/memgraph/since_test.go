package memgraph

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var referenceColumn = regexp.MustCompile("^\\| `(\\w+)` \\| `([^`]+)` \\|")

// recordColumns are the columns of the model's records (REFERENCE.md), as "Table.Column", with the type of each.
func recordColumns(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("../model/REFERENCE.md")
	require.NoError(t, err)
	_, s, ok := strings.Cut(string(b), "\n## Records and other types\n")
	require.True(t, ok)
	out, record := map[string]string{}, ""
	for _, l := range strings.Split(s, "\n") {
		if name, rest, ok := strings.Cut(strings.TrimPrefix(l, "### "), " ("); ok && strings.HasPrefix(l, "### ") {
			record = ""
			if strings.HasPrefix(rest, "struct") {
				record = name
			}
		}
		if m := referenceColumn.FindStringSubmatch(l); m != nil && record != "" {
			out[record+"."+m[1]] = m[2]
		}
	}
	return out
}

// unversioned are the columns that neither the first list nor since tells the version of: a new table's need the table stated, a new
// column of an old table the column, or the table that is its type.
func unversioned(columns map[string]string, first map[string]bool, since map[string]int) []string {
	var out []string
	for c, typ := range columns {
		table, _, _ := strings.Cut(c, ".")
		if !first[c] && since[c] == 0 && since[table] == 0 && since[typ] == 0 {
			out = append(out, c)
		}
	}
	return out
}

// TestRecordSince: whoever reads a stored table can tell an old generation, which has no row of it, from one with none.
// testdata/columns_260.txt holds the columns of model version 260, and is not added to: a later one states its version in recordSince.
func TestRecordSince(t *testing.T) {
	b, err := os.ReadFile("testdata/columns_260.txt")
	require.NoError(t, err)
	first := map[string]bool{}
	for _, c := range strings.Fields(string(b)) {
		first[c] = true
	}
	columns := recordColumns(t)
	require.Empty(t, unversioned(columns, first, recordSince), "columns with no version in recordSince: a question over a generation made before them would answer that there is nothing")
	tables := map[string]bool{}
	for c := range columns {
		table, _, _ := strings.Cut(c, ".")
		tables[table] = true
	}
	for k, v := range recordSince {
		require.Greater(t, v, 260, k)
		_, column := columns[k]
		require.True(t, column || tables[k], "%s is no record and no column of the model", k)
	}

	columns["Late.Path"], columns["Starts.Late"], columns["StartRecord.Lates"] = "[]StrIx", "[]uint32", "Late"
	require.ElementsMatch(t, []string{"Late.Path", "Starts.Late", "StartRecord.Lates"}, unversioned(columns, first, recordSince))
	require.Empty(t, unversioned(map[string]string{"Late.Path": "[]StrIx", "StartRecord.Lates": "Late"}, first, map[string]int{"Late": 262}))
}
