package discover

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/scope"
)

// A default that goes by a generator's file-name form classes a file generated only where the file's header carries a
// generator's mark: a task that cleans generated files may go by that form and be written by hand. A tree the
// scope states generated and a name one generator writes need no header.
func TestApplyScope_generatedByHeaderNotName(t *testing.T) {
	t.Parallel()
	m, err := scope.Compile(scope.Scope{Repositories: []scope.Repository{{Excluded: []scope.Entry{
		{Pattern: "*.gen.*", Kind: scope.KindGenerated, Origin: scope.OriginDefault},
		{Pattern: "zz_generated*", Kind: scope.KindGenerated, Origin: scope.OriginDefault},
		{Pattern: "api/", Kind: scope.KindGenerated, Origin: scope.OriginDetection},
	}}}})
	require.NoError(t, err)
	for _, c := range []struct {
		path   string
		header bool
		class  model.CodeClass
		in     model.FileScope
	}{
		{"task/clean.gen.src", false, model.CodeClassSource, model.FileScopeNone},
		{"task/types.gen.src", true, model.CodeClassGenerated, model.FileScopeGenerated},
		{"k8s/zz_generated.deepcopy.src", false, model.CodeClassGenerated, model.FileScopeGenerated},
		{"api/types.gen.src", false, model.CodeClassGenerated, model.FileScopeGenerated},
	} {
		row := Row{Path: c.path, Class: model.CodeClassSource, Role: lang.RoleSource, Skip: SkipNone, ScopeEntry: model.NoIndex}
		require.NoError(t, applyScope(&row, nil, m, c.header))
		require.Equal(t, c.class, row.Class, c.path)
		require.Equal(t, c.in, row.Scope, c.path)
	}
}
