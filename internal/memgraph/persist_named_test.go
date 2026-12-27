package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestNamedTypeImportPath: a type of a held library package is named by the package's identity, which for a copy
// read from the held directory carries that directory (model.PackageID: import path, NUL, directory); the store rules
// name the import path. namedType answers the import path, so a pgxpool.Pool converted to sqlc's DBTX is the type
// the pgx rules name — the product backend's 767 store calls were 28 while the identity reached the rules whole.
func TestNamedTypeImportPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		pkg  string
		want string
	}{
		{"a held copy's identity", model.PackageID("github.com/jackc/pgx/v5/pgxpool", "@lib/x/github.com/jackc/pgx/v5@v5.9.2/pgxpool", true),
			"github.com/jackc/pgx/v5/pgxpool"},
		{"an import path", "github.com/jackc/pgx/v5/pgxpool", "github.com/jackc/pgx/v5/pgxpool"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := &model.Body{}
			in := model.NewInterner(&b.Strings)
			b.Syms.Kind = append(b.Syms.Kind, model.SymType)
			b.Syms.Pkg = append(b.Syms.Pkg, in.Intern(tt.pkg))
			b.Syms.Name = append(b.Syms.Name, in.Intern("Pool"))
			b.Syms.Recv = append(b.Syms.Recv, model.NoStr)
			b.Types.Kind = append(b.Types.Kind, model.TypeNamed, model.TypePointer)
			b.Types.Sym = append(b.Types.Sym, 0, model.NoSym)
			b.Types.Elem = append(b.Types.Elem, model.NoType, 0)
			pkg, name, ok := namedType(b, 1)
			require.True(t, ok)
			require.Equal(t, tt.want, pkg)
			require.Equal(t, "Pool", name)
		})
	}
}
