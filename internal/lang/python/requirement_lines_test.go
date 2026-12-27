package python

import (
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A requirement's manifest line is the line its own group writes it on. Read from the source: "requests>=2" is
// written by [project] dependencies (line 4), by the extra "http" (line 7), by the dependency group "dev" (line 10)
// and, through an include, the group "all" states dev's (line 10); "click" is written twice in dev (lines 10 and 11:
// the second element is at line 11); the multi-line array of "lint" writes 'ruff' on line 14 and
// "black ; python_version > \"3.8\"" (an escaped basic string) on line 15. Every requirement row names that line.
func TestRequirementLineIsItsGroupsOwnLine(t *testing.T) {
	pp := `[project]
name = "a"
# the production requirements
dependencies = ["requests>=2"]

[project.optional-dependencies]
http = [ "requests>=2" ]

[dependency-groups]
dev = ["requests>=2", "click",
  "click"]
all = [{include-group = "dev"}]
lint = [
  'ruff',
  "black ; python_version > \"3.8\"",
]
`
	f, err := (&Language{}).Modules(map[string][]byte{pyproject: []byte(pp)})
	require.NoError(t, err)
	q := &f.Requirements
	var got []string
	for i := range q.From {
		name := ""
		if g := q.GroupName[i]; g != model.NoStr {
			name = f.Strings.At(g)
		}
		got = append(got, fmt.Sprintf("%s %s %s:%d", name, f.Strings.At(f.Modules.Name[q.To[i]]), f.Strings.At(q.SiteFile[i]), q.SiteLine[i]))
	}
	sort.Strings(got)
	require.Equal(t, []string{
		" requests pyproject.toml:4",
		"group:all click pyproject.toml:10",
		"group:all click pyproject.toml:11",
		"group:all requests pyproject.toml:10",
		"group:dev click pyproject.toml:10",
		"group:dev click pyproject.toml:11",
		"group:dev requests pyproject.toml:10",
		"group:lint black pyproject.toml:15",
		"group:lint ruff pyproject.toml:14",
		"optional:http requests pyproject.toml:7",
	}, got)
}
