package translate

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Two declarations of a build unit with one stable key are refused; declarations other code never names by key
// (parameters) may share one.
func TestCheckDeclKeys(t *testing.T) {
	t.Parallel()
	key := model.StableKey{Package: "p", Name: "n"}.Hash()
	file := func(kinds ...model.DeclKind) *model.FileFragment {
		b := model.NewFileBuilder(model.FileHeader{}, nil)
		for _, k := range kinds {
			b.AddDecl(model.DeclSpec{Kind: k, Name: b.String("n"), Key: key, Parent: model.NoDecl})
		}
		return b.Fragment()
	}
	tests := []struct {
		name  string
		files []*model.FileFragment
		dup   bool
	}{
		{"one field", []*model.FileFragment{file(model.DeclField)}, false},
		{"two parameters", []*model.FileFragment{file(model.DeclParam, model.DeclParam)}, false},
		{"two fields of one file", []*model.FileFragment{file(model.DeclField, model.DeclField)}, true},
		{"a type and a field of two files", []*model.FileFragment{file(model.DeclTypeDecl), file(model.DeclField)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			paths := make([]string, len(tt.files))
			for i := range paths {
				paths[i] = "f"
			}
			err := CheckDeclKeys(tt.files, paths)
			var de *DuplicateKeyError
			require.Equal(t, tt.dup, errors.As(err, &de), "%v", err)
			if tt.dup {
				require.Equal(t, key, de.Key)
			}
		})
	}
}
