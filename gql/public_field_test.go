package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestPublicField: a field that code outside the repository can name is written by code nobody sees, so its list of
// writers and the callees of a function it holds are not complete; one that only the repository can name has all of them,
// and so has a final field its writers.
func TestPublicField(t *testing.T) {
	t.Parallel()
	java := func(class, field, use string) map[string]string {
		return map[string]string{"src/m/Hooks.java": `package m;
import java.util.function.Function;
` + class + ` Hooks {
  ` + field + ` Function<String, String> before;
  static String one(String id) { return id; }
  static Hooks first() { Hooks h = new Hooks(); h.before = Hooks::one; return h; }
  ` + use + ` void use(Hooks h) { h.before.apply("given"); }
}
`}
	}
	cpp := func(access string) map[string]string {
		return map[string]string{"hooks.h": "class Hooks {\n" + access + ":\n  int (*before)(int);\npublic:\n  Hooks();\n  int use();\n};\n",
			"hooks.cpp": "#include \"hooks.h\"\nstatic int one(int x) { return x; }\nHooks::Hooks() { before = one; }\nint Hooks::use() { return before(1); }\n"}
	}
	final := map[string]string{"src/m/Hooks.java": "package m;\npublic class Hooks {\n  public final String before;\n  public Hooks() { before = \"a\"; }\n  public String use() { return before; }\n}\n"}
	plain := func(at string) map[string]string {
		files := map[string]string{"hooks.cpp": "#include \"hooks.h\"\n" + "static int one(int x) { return x; }\nHooks first() { Hooks h; h.before = one; return h; }\nint use(Hooks *h) { return h->before(1); }\n", "hooks.h": ""}
		const hooks = "struct Hooks { int (*before)(int); };\n"
		if at == "hooks.h" {
			files[at] = hooks
		} else {
			files["hooks.cpp"] = strings.NewReplacer("Hooks first", hooks+"static Hooks first", "int use", "static int use").Replace(files["hooks.cpp"]) + "int main() { Hooks h = first(); return use(&h); }\n"
		}
		return files
	}
	// program is plain with a program's main beside the header, and more files
	program := func(more map[string]string) map[string]string {
		files := plain("hooks.h")
		files["main.cpp"] = "#include \"hooks.h\"\nHooks first();\nint use(Hooks *h);\nint main() { Hooks h = first(); return use(&h); }\n"
		for name, text := range more {
			files[name] = text
		}
		return files
	}
	example := program(nil)
	example["example.cpp"] = example["main.cpp"]
	delete(example, "main.cpp")
	under := program(nil)
	under["include/hooks.h"] = under["hooks.h"]
	delete(under, "hooks.h")
	below := java("class", "public", "static")
	below["src/m/Below.java"] = "package m;\npublic class Below extends Hooks {}\n"
	for name, c := range map[string]struct {
		files            map[string]string
		java             bool
		writers, readers bool
	}{
		"java public":                               {java("public class", "public", "public static"), true, false, false},
		"java protected":                            {java("public class", "protected", "public static"), true, false, false},
		"java package":                              {java("class", "", "static"), true, true, true},
		"java package field of a public class":      {java("public class", "", "static"), true, true, true},
		"java public field of a package class":      {java("class", "public", "static"), true, true, true},
		"java public through a subclass":            {below, true, false, false},
		"java final":                                {final, true, true, false},
		"c++ public":                                {cpp("public"), false, false, false},
		"c++ struct of a header":                    {plain("hooks.h"), false, false, false},
		"c++ struct of a source file":               {plain("hooks.cpp"), false, true, true},
		"c++ struct of a program's own header":      {program(nil), false, true, true},
		"c++ struct of a header an example uses":    {example, false, false, false},
		"c++ struct of a header under include":      {under, false, false, false},
		"c++ struct of a header make installs":      {program(map[string]string{"Makefile": "H = hooks.h\ninstall:\n\tcp $(H) $(includedir)\n"}), false, false, false},
		"c++ struct of a header cmake doesn't name": {program(map[string]string{"CMakeLists.txt": "install(FILES other.h DESTINATION include)\n"}), false, true, true},
		"c++ struct of a header cmake globs":        {program(map[string]string{"CMakeLists.txt": "install(DIRECTORY . DESTINATION x\n  FILES_MATCHING PATTERN \"*.h\")\ninstall(FILES a DESTINATION include)\n"}), false, false, false},
		"c++ private":                               {cpp("private"), false, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hold := heldfixture.Hold
			if c.java {
				hold = heldfixture.HoldJava
			}
			h := hold(t, c.files)
			require.Empty(t, h.Failed)
			var got struct {
				Fields gqlRows[struct {
					Writers, Readers struct{ Complete bool }
				}]
				Ops gqlRows[struct{ CalleeComplete bool }]
			}
			askGQL(t.Context(), t, h.Reader, newSession(t), `{ fields(named: "before", match: EndsWith) { total rows { writers { complete } readers { complete } } }
				ops(op: [Call], owner: "use", match: EndsWith) { total rows { calleeComplete } } }`, &got)
			require.Len(t, got.Fields.Rows, 1)
			require.Equal(t, c.writers, got.Fields.Rows[0].Writers.Complete, "writers")
			require.Equal(t, c.readers, got.Fields.Rows[0].Readers.Complete, "readers")
			for _, o := range got.Ops.Rows {
				require.Equal(t, c.writers, o.CalleeComplete, "callees")
			}
		})
	}
}

// TestPublicField_knownBesideGap: that code outside may write a field takes nothing away that is known: what the call through
// it gives to the function the repository stores there is followed, both ways, and the answer has a gap beside it.
func TestPublicField_knownBesideGap(t *testing.T) {
	t.Parallel()
	for access, complete := range map[string]bool{"public": false, "": true} {
		t.Run("java "+access, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, "java", map[string]string{"m/Hooks.java": `package m;
import java.util.function.Function;
public class Hooks {
  ` + access + ` Function<String, String> before;
  static void sink(String id) {}
  static String one(String id) { sink(id); return id; }
  static Hooks first() { Hooks h = new Hooks(); h.before = Hooks::one; return h; }
  static void use() { Hooks h = first(); h.before.apply("given"); }
}
`})
			var res struct {
				Sink gqlRows[struct {
					Origins gqlRows[struct {
						Kind string
						At   *struct{ Place string }
					}]
				}]
				Given gqlRows[struct {
					Reach gqlRows[struct{ Place string }]
				}]
			}
			askGQL(t.Context(), t, rd, newSession(t), `{ sink: ops(op: [Call], callee: ["sink"]) { rows { origins(argument: 0) { complete rows { kind at { place } } } } }
				given: ops(literal: "given") { rows { reach { complete rows { place } } } } }`, &res)
			require.Len(t, res.Sink.Rows, 1)
			origins := res.Sink.Rows[0].Origins
			require.Len(t, origins.Rows, 1)
			require.Equal(t, "Literal", origins.Rows[0].Kind)
			require.Equal(t, "m/Hooks.java:8", origins.Rows[0].At.Place)
			require.Equal(t, complete, origins.Complete, "origins")
			require.Len(t, res.Given.Rows, 1)
			reach := res.Given.Rows[0].Reach
			require.Contains(t, reach.Rows, struct{ Place string }{"m/Hooks.java:5"}, "the parameter of sink")
			if !complete {
				require.False(t, reach.Complete, "reach")
			}
		})
	}
}
