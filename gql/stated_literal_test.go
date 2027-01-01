package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// A function kept in an object literal is found through the object, whether or not the code states a type for the literal: the call
// reads the member by its name alone, as it reaches the object through a property whose type is not known, and the literal
// is the one the program put there. Another object that has a member of the same name gives nothing.
func TestStatedLiteral(t *testing.T) {
	t.Parallel()
	const typ = "export type TSecret = { getSecret: (id: string) => Promise<string> };\n"
	const fn = "  const getSecret = async (id: string) => dep + id;\n"
	const other = `
export const otherFactory = (dep: string): TSecret => {
  const getSecret = async (id: string) => "other" + dep + id;
  return { getSecret };
};
`
	for name, secret := range map[string]string{
		"no type stated":           typ + "export const secretFactory = (dep: string) => {\n" + fn + "  return { getSecret };\n};\n",
		"a type literal":           typ + "export const secretFactory = (dep: string): TSecret => {\n" + fn + "  return { getSecret };\n};\n",
		"an interface":             "export interface TSecret { getSecret(id: string): Promise<string> }\nexport const secretFactory = (dep: string): TSecret => {\n" + fn + "  return { getSecret };\n};\n",
		"the function typed":       typ + "export const secretFactory: (dep: string) => TSecret = (dep) => {\n" + fn + "  return { getSecret };\n};\n",
		"a variable of the type":   typ + "export const secretFactory = (dep: string) => {\n" + fn + "  const out: TSecret = { getSecret };\n  return out;\n};\n",
		"a variable of no type":    typ + "export const secretFactory = (dep: string) => {\n" + fn + "  const out = { getSecret };\n  return out;\n};\n",
		"as the type":              typ + "export const secretFactory = (dep: string) => {\n" + fn + "  return { getSecret } as TSecret;\n};\n",
		"satisfies the type":       typ + "export const secretFactory = (dep: string) => {\n" + fn + "  return { getSecret } satisfies TSecret;\n};\n",
		"a variable that suffices": typ + "export const secretFactory = (dep: string) => {\n" + fn + "  const out = { getSecret } satisfies TSecret;\n  return out;\n};\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files, libraries := decoratedProgram(`server.decorate("services", { secret: secretService, other: otherFactory("o") });`)
			files["secret.ts"] = secret + other
			files["app.ts"] = `import { otherFactory } from "./secret";
` + files["app.ts"]
			files["types.d.ts"] = `import "fastify";
import { TSecret } from "./secret";
declare module "fastify" {
  interface FastifyInstance { services: { secret: TSecret; other: TSecret } }
  interface FastifyRequest { who: { secret: TSecret } }
}
`
			files["route.ts"] += `export const second = async (server: Server) => {
  server.services.other.getSecret("z");
};
`
			h := heldfixture.HoldLibraries(t, files, libraries)
			require.Empty(t, h.Failed)
			type rows struct {
				Rows []struct{ Callee []struct{ Name string } }
			}
			var got struct{ Own, Other rows }
			askHeld(t, h, `{ own: at(place: "route.ts:3", op: [Call]) { rows { callee { name } } } other: at(place: "route.ts:7", op: [Call]) { rows { callee { name } } } }`, &got)
			names := func(r rows) (out []string) {
				for _, x := range r.Rows {
					for _, c := range x.Callee {
						out = append(out, c.Name)
					}
				}
				return out
			}
			require.Equal(t, []string{"secret.ts.secretFactory.getSecret"}, names(got.Own))
			require.Equal(t, []string{"secret.ts.otherFactory.getSecret"}, names(got.Other))
		})
	}
}

// A getter's function is no value of the property: a call through the property runs what the getter gives, not the getter.
func TestStatedLiteral_getter(t *testing.T) {
	t.Parallel()
	for name, secret := range map[string]string{
		"a type literal": "export type TSecret = { readonly getSecret: (id: string) => string };\n",
		"an interface":   "export interface TSecret { get getSecret(): (id: string) => string; other(): void }\n",
	} {
		files, libraries := decoratedProgram(`server.decorate("services", { secret: secretService });`)
		files["secret.ts"] = secret + `export const secretFactory = (dep: string): TSecret => {
  const real = (id: string) => dep + id;
  return { get getSecret() { return real; }, other() {} };
};
`
		h := heldfixture.HoldLibraries(t, files, libraries)
		require.Empty(t, h.Failed)
		var got struct {
			At struct {
				Rows []struct{ Callee []struct{ Name string } }
			}
		}
		askHeld(t, h, `{ at(place: "route.ts:3", op: [Call]) { rows { callee { name } } } }`, &got)
		for _, r := range got.At.Rows {
			for _, c := range r.Callee {
				require.NotContains(t, c.Name, "getSecret", name)
			}
		}
	}
}
