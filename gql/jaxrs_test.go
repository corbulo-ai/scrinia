package gql_test

import (
	"cmp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// jaxrsProgram has each way a route of JAX-RS comes about.
var jaxrsProgram = map[string]string{
	"src/main/java/m/Root.java": `package m;

import jakarta.ws.rs.*;
import jakarta.ws.rs.core.Context;
import jakarta.ws.rs.core.UriInfo;

@Path("/realms")
@Produces("application/json")
public class Root {
    Loader loader;

    @GET
    public String all() { return ""; }

    @GET
    @Path("{realm}/info")
    public String info(@PathParam("realm") String name, @QueryParam("full") boolean full, @Context UriInfo uri) { return name; }

    // gives an object made there
    @Path("{realm}/users")
    public Users users(@PathParam("realm") String name) {
        if (name.isEmpty()) throw new NotFoundException();
        return new Users(name);
    }

    // its type says nothing: what it returns does
    @Path("{realm}/account")
    public Object account(@PathParam("realm") String name) { return new Account(); }

    // through an interface of the program, whose classes give the object
    @Path("{realm}/{extension}")
    public Object extension(@PathParam("extension") String extension) {
        Extension e = loader.load(extension);
        if (e != null) {
            Object resource = e.resource();
            return resource;
        }
        throw new NotFoundException();
    }

    // nobody knows what it gives
    @Path("other")
    public Object other() { return loader.any(); }
}
`,
	"src/main/java/m/Users.java": `package m;

import jakarta.ws.rs.*;

public class Users {
    Users(String realm) {}

    @POST
    @Consumes("application/json")
    public void create(User user) {}

    @Path("{id}")
    public One one(@PathParam("id") String id) { return new One(); }

    // not reached by any annotation
    public void helper() {}
}

class User { public String name; }

class One implements OneApi {
    public String get() { return ""; }

    @DELETE
    @Admin
    public void delete() {}

    @Path("again")
    public One self() { return this; }
}

interface OneApi {
    @GET
    @Path("profile")
    String get();
}
`,
	"src/main/java/m/Rest.java": `package m;

import jakarta.ws.rs.*;
import jakarta.ws.rs.container.*;
import jakarta.ws.rs.ext.Provider;

class Account {
    @PUT
    @Path("/password")
    public void password(@FormParam("new") String next) {}
}

interface Loader { Extension load(String name); Object any(); }

interface Extension { Object resource(); }

class Metrics implements Extension {
    public Object resource() { return this; }

    @GET
    @Path("metrics")
    public String metrics() { return ""; }
}

@NameBinding @interface Admin {}

@Admin @Provider
class AdminFilter implements ContainerRequestFilter {
    public void filter(ContainerRequestContext c) { if (c == null) c.abortWith(null); }
}

// has a method of that name, and is no extension
class Parcel {
    public Object resource() { return new Nowhere(); }
}

// only a locator could give it, and none does
class Nowhere {
    @GET
    public String never() { return ""; }
}
`,
}

// TestJAXRS_routes: every route has its whole path, through the methods that give the object that serves the rest, and these stand in front
// of it, as does a filter that is bound to it by name.
func TestJAXRS_routes(t *testing.T) {
	for _, edition := range []string{"jakarta", "javax"} {
		t.Run(edition, func(t *testing.T) {
			files := map[string]string{}
			for name, text := range jaxrsProgram {
				files[name] = strings.ReplaceAll(text, "jakarta.", edition+".")
			}
			var got struct {
				Routes struct {
					Rows []struct {
						Method, Path string
						Handler      *struct{ Name string }
						Front        []struct{ Function *struct{ Name string } }
						Inputs       []struct {
							Position     int
							Source, Name string
						}
					}
				}
			}
			askGQL(t.Context(), t, languageReader(t, "java", files), newSession(t),
				`{ routes { rows(first: 100) { method path handler { name } front { function { name } } inputs { position source name } } } }`, &got)
			own := func(name string) string { return strings.TrimPrefix(name, "java/program.m.") }
			var rows []string
			for _, r := range got.Routes.Rows {
				row := r.Method + " " + r.Path + " -> "
				if r.Handler != nil {
					row += own(r.Handler.Name)
				} else {
					row += "?"
				}
				for _, f := range r.Front {
					if f.Function != nil {
						row += " < " + own(f.Function.Name)
					}
				}
				for _, i := range r.Inputs {
					row += " " + cmp.Or(i.Name, "*") + ":" + i.Source
				}
				rows = append(rows, row)
			}
			slices.Sort(rows)
			require.Equal(t, []string{
				"Any /realms/other/{rest} -> ? < Root.other",
				"Delete /realms/{realm}/users/{id} -> One.delete < Root.users < Users.one < AdminFilter.filter",
				"Delete /realms/{realm}/users/{id}/again -> One.delete < Root.users < Users.one < One.self < AdminFilter.filter",
				"Get /realms -> Root.all",
				"Get /realms/{realm}/info -> Root.info realm:Path full:Query",
				"Get /realms/{realm}/users/{id}/again/profile -> One.get < Root.users < Users.one < One.self",
				"Get /realms/{realm}/users/{id}/profile -> One.get < Root.users < Users.one",
				"Get /realms/{realm}/{extension}/metrics -> Metrics.metrics < Root.extension",
				"Post /realms/{realm}/users -> Users.create < Root.users *:Body",
				"Put /realms/{realm}/account/password -> Account.password < Root.account new:Body",
			}, rows)
		})
	}
}
