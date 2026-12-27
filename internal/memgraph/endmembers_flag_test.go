package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestOnlyCommandLine: a call defines a command-line flag only where the command line is the one source outside the
// program its rule states: flag.Int's copies its default and takes the command line. A rule stating the environment
// or a file beside it (a settings library's read by key), in either order, states no flag; nor does one stating
// another source alone, or none.
func TestOnlyCommandLine(t *testing.T) {
	t.Parallel()
	type row struct {
		pass   model.PassKind
		source model.InputSource
	}
	copied := row{model.PassValue, model.InputInvalid}
	outside := func(s model.InputSource) row { return row{model.PassExternal, s} }
	for name, tt := range map[string]struct {
		rows []row
		want bool
	}{
		"a flag and its default":       {[]row{copied, outside(model.InputArgs)}, true},
		"flag, environment or file":    {[]row{outside(model.InputArgs), outside(model.InputEnv), outside(model.InputFile)}, false},
		"the environment, then a flag": {[]row{outside(model.InputEnv), outside(model.InputArgs)}, false},
		"the environment alone":        {[]row{outside(model.InputEnv)}, false},
		"nothing from outside":         {[]row{copied}, false},
		"no row":                       {nil, false},
	} {
		// another call's rows stand on both sides: only lo to hi are read
		l := &model.AcrossLibrary{Pass: []model.PassKind{model.PassExternal}, Source: []model.InputSource{model.InputEnv}}
		for _, r := range tt.rows {
			l.Pass, l.Source = append(l.Pass, r.pass), append(l.Source, r.source)
		}
		l.Pass, l.Source = append(l.Pass, model.PassExternal), append(l.Source, model.InputArgs)
		require.Equal(t, tt.want, onlyCommandLine(l, 1, 1+len(tt.rows)), name)
	}
}
