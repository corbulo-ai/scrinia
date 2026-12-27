package nextjs

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A typed request of a pages API route or a route handler holds what the client sent in its members; a member of the
// same name on another type holds nothing.
func TestRequestMembers(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	for _, tt := range []struct {
		pkg, typ, name string
		src            model.InputSource
	}{
		{pkg, "NextApiRequest", "body", model.InputBody}, {pkg, "NextApiRequest", "query", model.InputQuery},
		{pkg, "NextApiRequest", "cookies", model.InputCookie}, {server, "NextRequest", "nextUrl", model.InputRequest},
		{server, "NextRequest", "cookies", model.InputCookie},
	} {
		r := cat.Member(c.Member{Pkg: tt.pkg, Type: tt.typ, Name: tt.name})
		require.NotNil(t, r, tt.name)
		require.Equal(t, tt.src, r.Input, tt.name)
	}
	require.Nil(t, cat.Member(c.Member{Pkg: pkg, Type: "NextApiRequest", Name: "method"}))
	require.Nil(t, cat.Member(c.Member{Pkg: "src/types.ts", Type: "NextApiRequest", Name: "body"}))
}

// The file conventions need next as a dependency (Requires) and read only their roots: an app router route file
// is a route of its exported methods, a page of its default export, a pages/api file of its default export; a
// component file, a private folder and a file outside the roots are not routes.
func TestFileRoutes(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	rules := cat.Files()
	require.Len(t, rules, 3)
	for _, r := range rules {
		require.Equal(t, pkg, r.Requires)
		require.Equal(t, model.EntryHTTPRoute, r.Entry)
	}
	tests := []struct {
		rule      int
		rel, want string
		ok        bool
	}{
		{0, "app/api/users/[id]/route.ts", "/api/users/:id", true},
		{0, "src/app/(shop)/cart/route.js", "/cart", true},
		{0, "app/api/users/page.tsx", "", false},
		{0, "app/_internal/route.ts", "", false},
		{1, "app/dashboard/[team]/page.tsx", "/dashboard/:team", true},
		{1, "app/dashboard/layout.tsx", "", false},
		{2, "pages/api/proposals/[...slug].ts", "/api/proposals/*slug", true},
		{2, "src/pages/api/index.ts", "/api", true},
		{2, "pages/index.tsx", "", false},
		{2, "components/api/users.ts", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.rel, func(t *testing.T) {
			got, ok := rules[tt.rule].Route(tt.rel)
			require.Equal(t, tt.ok, ok)
			require.Equal(t, tt.want, got)
		})
	}
	require.Equal(t, []c.FileExport{{Name: "default", Method: model.MethodAny}}, rules[2].Exports)
	require.Equal(t, model.LeavePanic, cat.Lookup(c.Fn(navigation, "redirect"))[0].Exit)
	require.Empty(t, cat.Lookup(c.Fn("npm:react-router-dom", "redirect")))
}
