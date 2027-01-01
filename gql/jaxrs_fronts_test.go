package gql_test

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestJAXRS_whatStandsInFront: nothing else stands in front of a route of JAX-RS where the program has nothing that may: it has no chain of
// rules as Spring does. What a servlet filter or a DynamicFeature of the program puts there is not read, and is named. A locator that gives
// an object of a class or of one that derives from it leads to a method of both once.
func TestJAXRS_whatStandsInFront(t *testing.T) {
	type route struct {
		Path               string
		Handler            struct{ Name string }
		MiddlewareComplete bool
		MiddlewareOpen     []string
	}
	files := map[string]string{"src/main/java/m/Root.java": `package m;
import jakarta.ws.rs.*;
@Path("/")
public class Root {
  @Path("users")
  public Users users(boolean asked) { if (asked) return new Asked(); return new Users(); }
}
class Users {
  @GET public String all() { return ""; }
  @POST public void add() {}
}
class Asked extends Users {
  @Override @GET public String all() { return "asked"; }
}
`}
	routes := func(files map[string]string) map[string]route {
		var got struct{ Routes struct{ Rows []route } }
		askGQL(t.Context(), t, languageReader(t, "java", files), newSession(t),
			`{ routes { rows(first: 100) { path handler { name } middlewareComplete middlewareOpen } } }`, &got)
		out := map[string]route{}
		for _, r := range got.Routes.Rows {
			require.NotContains(t, out, r.Handler.Name)
			out[r.Handler.Name] = r
		}
		require.Len(t, out, 3)
		return out
	}
	for name, r := range routes(files) {
		require.True(t, r.MiddlewareComplete, "%s: %v", name, r.MiddlewareOpen)
	}
	for name, text := range map[string]string{
		"DynamicFeature": "import jakarta.ws.rs.container.*;\n@jakarta.ws.rs.ext.Provider\nclass F implements DynamicFeature { public void configure(ResourceInfo i, jakarta.ws.rs.core.FeatureContext c) {} }",
		"Filter":         "import jakarta.servlet.*;\nclass F implements Filter { public void doFilter(ServletRequest q, ServletResponse s, FilterChain c) {} }",
	} {
		more := maps.Clone(files)
		more["src/main/java/m/F.java"] = "package m;\n" + text
		for _, r := range routes(more) {
			require.False(t, r.MiddlewareComplete, name)
			require.Len(t, r.MiddlewareOpen, 1)
			require.Contains(t, r.MiddlewareOpen[0], ": a "+name+"; whether it runs in front of this route is not read")
		}
	}
}
