package gql_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// brokenPrograms are, by language, a file with a function before a place that does not parse and one behind it, and such places. The file has a
// %s where the place goes.
var brokenPrograms = map[string]struct {
	file, text string
	more       map[string]string
	broken     map[string]string
}{
	"java": {"src/main/java/p/B.java", "package p;\npublic class B {\n  void before() {}\n%s\n  void after() {}\n}\n", nil, map[string]string{
		"header": "  void ) { before(); }", "brace": "  void broken() { if (true) { }", "class": "  class { void inside() {} }"}},
	"c": {"b.c", "void before(void) {}\n%s\nvoid after(void) {}\n", nil, map[string]string{
		"header": "void ) { before(); }", "brace": "void broken(void) { if (1) { }", "stray": "foo bar baz"}},
	"c++": {"b.cpp", "void before() {}\n%s\nvoid after() {}\n", nil, map[string]string{
		"header": "void ) { before(); }", "brace": "void broken() { if (1) { }", "class": "class { void inside() { } "}},
	"ruby": {"b.rb", "def before\nend\n%s\ndef after\nend\n", nil, map[string]string{
		"header": "def )\n  before\nend", "end": "def broken\n  if true\nend", "class": "class\n  def inside\n  end\nend"}},
	"typescript": {"b.ts", "function before() {}\n%s\nfunction after() {}\n", map[string]string{"package.json": "{}", "tsconfig.json": "{}"}, map[string]string{
		"header": "function ) { before(); }", "brace": "function broken() { if (true) { }", "member": "class K { ) { before(); } inside() {} }"}},
	"python": {"b.py", "def before():\n    pass\n\n%s\n\ndef after():\n    pass\n", nil, map[string]string{
		"header": "def ):\n    before()", "indent": "def broken():\nbefore()", "class": "class :\n    def inside(self):\n        pass"}},
	"rust": {"src/lib.rs", "pub fn before() {}\n%s\npub fn after() {}\n", map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"},
		map[string]string{"header": "fn ) { before(); }", "brace": "fn broken() { if true { }", "impl": "struct K; impl K { fn ) {} fn inside() {} }"}},
	"solidity": {"B.sol", "pragma solidity ^0.8.0;\ncontract B {\n  function before() public {}\n%s\n  function after_() public {}\n}\n", nil, map[string]string{
		"header": "  function ) public { }", "brace": "  function broken() public { if (true) { }"}},
	"go": {"b.go", "package m\n\nfunc before() {}\n\n%s\n\nfunc after() {}\n", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n"}, map[string]string{
		"header": "func ) { before() }", "brace": "func broken() { if true { }", "stray": "foo bar"}},
}

// functionsOf are the names of the functions that rd lists, and whether it says that they are all; the gaps name file where they are not.
func functionsOf(t *testing.T, rd query.Reader, file string) (names []string, complete bool) {
	t.Helper()
	var got struct {
		Functions struct {
			Complete bool
			Rows     []struct{ Name string }
			Gaps     []struct{ Place, Read string }
		}
	}
	askGQL(t.Context(), t, rd, newSession(t), `{ functions { complete rows(first: 100) { name } gaps { place read } } }`, &got)
	for _, r := range got.Functions.Rows {
		names = append(names, r.Name[strings.LastIndexAny(r.Name, "./:#")+1:])
	}
	if !got.Functions.Complete {
		require.Contains(t, got.Functions.Gaps[0].Place+" "+got.Functions.Gaps[0].Read, file)
	}
	return names, got.Functions.Complete
}

// TestFunctions_codeThatDoesNotParse: where a declaration does not parse, every function of the file is listed or the file is a gap.
func TestFunctions_codeThatDoesNotParse(t *testing.T) {
	t.Parallel()
	for language, p := range brokenPrograms {
		for kind, broken := range p.broken {
			t.Run(language+"/"+kind, func(t *testing.T) {
				t.Parallel()
				files := map[string]string{p.file: strings.Replace(p.text, "%s", broken, 1)}
				maps.Copy(files, p.more)
				names, complete := functionsOf(t, languageReader(t, language, files), p.file)
				if complete {
					require.Contains(t, names, "before")
					require.True(t, slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "after") }), "%v", names)
					require.True(t, !strings.Contains(broken, "inside") || slices.Contains(names, "inside"), "%v", names)
				}
			})
		}
	}
}

// TestFunctions_textThatIsNoUTF8: a file in another encoding is read, or is a gap.
func TestFunctions_textThatIsNoUTF8(t *testing.T) {
	t.Parallel()
	for language, p := range brokenPrograms {
		comment := map[string]string{"python": "# ", "ruby": "# "}[language]
		if comment == "" {
			comment = "// "
		}
		text := strings.Replace(p.text, "%s", "", 1)
		wide := "\xff\xfe"
		for _, u := range utf16.Encode([]rune(text)) {
			wide += string([]byte{byte(u), byte(u >> 8)})
		}
		for kind, text := range map[string]string{"one byte first": comment + "caf\xe9\n" + text, "one byte": strings.Replace(p.text, "%s", comment+"caf\xe9", 1), "utf-16": wide, "zero byte": strings.Replace(p.text, "%s", "\x00", 1)} {
			if language == "ruby" && kind == "zero byte" {
				continue // Ruby ends a program there: what follows is none of it
			}
			t.Run(language+"/"+kind, func(t *testing.T) {
				t.Parallel()
				files := map[string]string{p.file: text, "other/A.sol": "pragma solidity ^0.8.0;\ncontract A {}\n"}
				maps.Copy(files, p.more)
				names, complete := functionsOf(t, languageReader(t, language, files), p.file)
				if complete {
					require.Contains(t, names, "before")
					require.True(t, slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "after") }), "%v", names)
				}
			})
		}
	}
}

// TestFunctions_filesThatAreNotRead: a code file that is there and is not read is a gap: one that may not be opened, a link that leads out of the
// checkout, and one that belongs to no program. What a rule leaves out is none, and is one where the question is about that place alone.
func TestFunctions_filesThatAreNotRead(t *testing.T) {
	t.Parallel()
	const lost = "package m\n\nfunc Lost() {}\n"
	goFiles := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "a.go": "package m\n\nfunc Good() {}\n"}
	for name, c := range map[string]struct {
		files map[string]string
		do    func(checkout string) error
		file  string
		gap   bool // of the whole program too
	}{
		"may not be opened": {map[string]string{"b.go": lost}, func(co string) error { return os.Chmod(filepath.Join(co, "b.go"), 0) }, "b.go", true},
		"link out": {nil, func(co string) error {
			out := filepath.Join(filepath.Dir(co), "out.go")
			if err := os.WriteFile(out, []byte(lost), 0o600); err != nil {
				return err
			}
			return os.Symlink(out, filepath.Join(co, "b.go"))
		}, "b.go", true},
		"no target": {map[string]string{"r/Cargo.toml": brokenPrograms["rust"].more["Cargo.toml"], "r/src/lib.rs": "pub fn good() {}\n",
			"r/src/lost.rs": "pub fn lost() {}\n"}, nil, "r/src/lost.rs", true},
		"no code":        {map[string]string{"b.txt": lost}, nil, "b.txt", false},
		"link inside":    {map[string]string{"x/b.txt": lost}, func(co string) error { return os.Symlink("x/b.txt", filepath.Join(co, "b.go")) }, "b.go", false},
		"other language": {map[string]string{"web/b.vue": "<script>\nfunction lost() {}\n</script>\n"}, nil, "web/", false},
		"test data":      {map[string]string{"testdata/b.go": lost}, nil, "testdata/", false},
		"left out by _":  {map[string]string{"_b.go": lost}, nil, "_b.go", false},
		"minified":       {map[string]string{"b.min.js": "function lost(){return 1}" + strings.Repeat("var a=1,b=2,c=a+b;", 900)}, nil, "b.min.js", false},
		"dependency's":   {map[string]string{"node_modules/l/index.js": "function lost() {}\n"}, nil, "node_modules/", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := maps.Clone(goFiles)
			maps.Copy(files, c.files)
			rd := pinnedWith(t, files, func(cfg *indexer.Config) {
				if c.do != nil {
					require.NoError(t, c.do(cfg.Checkout))
				}
			}).Internal().Reader
			names, complete := functionsOf(t, rd, c.file)
			require.Equal(t, !c.gap, complete)
			require.Contains(t, names, "Good")
			var got struct {
				Functions struct {
					Total    int
					Complete bool
					Gaps     []struct{ Read string }
				}
				Good, Types, Ops struct{ Complete bool }
			}
			askGQL(t.Context(), t, rd, newSession(t), `{ functions(in: "`+c.file+`") { total complete gaps { read } } good: functions(in: "a.go") { complete }
				types { complete } ops(op: [Call]) { complete } }`, &got)
			require.Equal(t, !c.gap, got.Types.Complete)
			require.Equal(t, !c.gap, got.Ops.Complete)
			require.Zero(t, got.Functions.Total)
			require.False(t, got.Functions.Complete, "asked of a place that is not read")
			require.True(t, got.Good.Complete, "asked of another place")
		})
	}
}
