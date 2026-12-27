package solidity

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestCompiledWith_asForge holds the rows against what forge 1.8.5 (commit 51a52c59) did with the same files:
// `forge build --offline --build-info`, the set, compiler and evmVersion of each file's artifact in its cache and
// build-info. Where forge refuses the files or stops, no row is certain of what stopped it.
func TestCompiledWith_asForge(t *testing.T) {
	const any8, plain = "pragma solidity ^0.8.0;\n", "contract A {}\n"
	two := func(toml string) map[string]string {
		return map[string]string{"foundry.toml": toml, "src/A.sol": any8 + "import {L} from \"./L.sol\";\ncontract A is L {}\n", "src/B.sol": any8 + "contract B {}\n",
			"src/L.sol": any8 + "contract L {}\n"}
	}
	for name, c := range map[string]struct {
		files map[string]string
		want  []string // "file further compiler target reason", the default profile's
	}{
		"a restricted file takes what it imports with it": {two(`[profile.default]
solc = "0.8.28"
evm_version = "cancun"
additional_compiler_profiles = [{ name = "ir", via_ir = true, evm_version = "paris" }]
compilation_restrictions = [{ paths = "src/A.sol", via_ir = true }]
`), []string{"src/A.sol ir 0.8.28 paris", "src/B.sol  0.8.28 cancun", "src/L.sol  0.8.28 cancun", "src/L.sol ir 0.8.28 paris"}},
		// forge config prints prague for osaka here, and the build still says: Missing profile satisfying settings restrictions
		"a restriction is held against the machine version stated, not the one the compiler has": {two(`[profile.default]
solc = "0.8.28"
evm_version = "osaka"
compilation_restrictions = [{ paths = "src/B.sol", evm_version = "prague" }]
`), []string{"src/A.sol  0.8.28 prague", "src/B.sol  0.8.28 prague Configuration", "src/L.sol  0.8.28 prague"}},
		// specified both exact and relative restrictions for optimizer_runs: nothing is compiled
		"a restriction that contradicts itself stops the build where it matches a file": {two(`[profile.default]
solc = "0.8.28"
compilation_restrictions = [{ paths = "src/B.sol", optimizer_runs = 200, max_optimizer_runs = 200 }]
`), []string{"src/A.sol    Configuration", "src/B.sol    Configuration", "src/L.sol    Configuration"}},
		"and does nothing where it matches none": {two(`[profile.default]
solc = "0.8.28"
evm_version = "paris"
compilation_restrictions = [{ paths = "src/C.sol", optimizer_runs = 200, max_optimizer_runs = 200 }]
`), []string{"src/A.sol  0.8.28 paris", "src/B.sol  0.8.28 paris", "src/L.sol  0.8.28 paris"}},
		// unknown variant: found `none`, expected `one of `Ipfs`, `None`, `Bzzr1``
		"a further set names the metadata hash as forge's type does": {two(`[profile.default]
solc = "0.8.28"
additional_compiler_profiles = [{ name = "x", bytecode_hash = "none" }]
`), []string{"src/A.sol    Configuration", "src/B.sol    Configuration", "src/L.sol    Configuration"}},
		"the main set names it in any case": {two(`[profile.default]
solc = "0.8.28"
evm_version = "Paris"
bytecode_hash = "NONE"
additional_compiler_profiles = [{ name = "x", bytecode_hash = "Ipfs" }]
compilation_restrictions = [{ paths = "src/B.sol", bytecode_hash = "Ipfs" }]
`), []string{"src/A.sol  0.8.28 paris", "src/B.sol x 0.8.28 paris", "src/L.sol  0.8.28 paris"}},
		"one version all files admit compiles every file": {map[string]string{"foundry.toml": "[profile.default]\nevm_version = \"paris\"\n",
			"src/A.sol": any8 + plain, "src/B.sol": "pragma solidity 0.8.24;\ncontract B {}\n"},
			[]string{"src/A.sol  0.8.24 paris", "src/B.sol  0.8.24 paris"}},
		"with none, a file its pragma leaves open is": {map[string]string{"foundry.toml": "[profile.default]\nevm_version = \"paris\"\n",
			"src/A.sol": any8 + plain, "src/B.sol": "pragma solidity 0.8.24;\ncontract B {}\n", "src/C.sol": "pragma solidity 0.8.26;\ncontract C {}\n"},
			[]string{"src/A.sol   paris Unpinned", "src/B.sol  0.8.24 paris", "src/C.sol  0.8.26 paris"}},
		// forge read >=0.8.16, took 0.8.35, and the compiler refused the file for 0.8.24
		"of two version pragmas forge reads one": {map[string]string{"foundry.toml": "[profile.default]\nevm_version = \"paris\"\n",
			"src/A.sol": "pragma solidity 0.8.24;\npragma solidity >=0.8.16;\n" + plain}, []string{"src/A.sol   paris HostDependent"}},
		"a file skipped is not compiled, and does not choose the version": {map[string]string{"foundry.toml": "[profile.default]\nevm_version = \"paris\"\nskip = [\"src/B.sol\"]\n",
			"src/A.sol": any8 + plain, "src/B.sol": "pragma solidity 0.8.24;\ncontract B {}\n"}, []string{"src/A.sol   paris Unpinned"}},
		"unless a file that is not skipped imports it": {two(`[profile.default]
solc = "0.8.28"
evm_version = "paris"
skip = ["B", "**/L.sol"]
`), []string{"src/A.sol  0.8.28 paris", "src/L.sol  0.8.28 paris"}},
		// forge took 0.8.35, and the compiler refused the file
		"a range forge does not read": {map[string]string{"foundry.toml": "[profile.default]\nevm_version = \"paris\"\n",
			"src/A.sol": "pragma solidity 0.8.28 - 0.8.28;\n" + plain}, []string{"src/A.sol   paris HostDependent"}},
		"a text that is no release is the path of a compiler": {map[string]string{"foundry.toml": "[profile.default]\nsolc = \"0.08.28\"\nevm_version = \"paris\"\n",
			"src/A.sol": any8 + plain}, []string{"src/A.sol   paris HostDependent"}},
		"a release with its build is the release": {map[string]string{"foundry.toml": "[profile.default]\nsolc = \"0.8.28+commit.7893614a\"\nevm_version = \"paris\"\n",
			"src/A.sol": any8 + plain}, []string{"src/A.sol  0.8.28 paris"}},
		// No files changed, compilation skipped: its own list leaves B out, the one of the file extended A
		"the files skipped are those of the file extended too": {map[string]string{
			"foundry.toml": "[profile.default]\nextends = \"base.toml\"\nsolc = \"0.8.28\"\nskip = [\"src/B.sol\"]\n",
			"base.toml":    "[profile.default]\nevm_version = \"paris\"\nskip = [\"src/A.sol\"]\n",
			"src/A.sol":    any8 + plain, "src/B.sol": any8 + "contract B {}\n"}, nil},
		"unless the list replaces it": {map[string]string{
			"foundry.toml": "[profile.default]\nextends = { path = \"base.toml\", strategy = \"replace-arrays\" }\nsolc = \"0.8.28\"\nskip = [\"src/B.sol\"]\n",
			"base.toml":    "[profile.default]\nevm_version = \"paris\"\nskip = [\"src/A.sol\"]\n",
			"src/A.sol":    any8 + plain, "src/B.sol": any8 + "contract B {}\n"}, []string{"src/A.sol  0.8.28 paris"}},
		// the compiler found inc/L.sol and compiled it into src/A.sol's output; forge lists it nowhere
		"a file the compiler finds in an include path is not one the rows have": {map[string]string{
			"foundry.toml": "[profile.default]\nsolc = \"0.8.28\"\nevm_version = \"paris\"\ninclude_paths = [\"inc\"]\n",
			"src/A.sol":    any8 + "import \"L.sol\";\ncontract A is L {}\n", "src/B.sol": any8 + "contract B {}\n", "inc/L.sol": any8 + "contract L {}\n"},
			[]string{"src/A.sol  0.8.28 paris Configuration", "src/B.sol  0.8.28 paris"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := builtFrom(t, c.files)
			text := func(x model.StrIx) string {
				if x == model.NoStr {
					return ""
				}
				return f.Strings.At(x)
			}
			var got []string
			for i := range f.Compiled.File {
				row := text(f.Compiled.File[i]) + " " + text(f.Compiled.Additional[i]) + " " + text(f.Compiled.Version[i]) + " " + text(f.Compiled.Target[i])
				if r := f.Compiled.Reason[i]; r != model.ReasonInvalid {
					row += " " + r.String()
				}
				got = append(got, row)
			}
			sort.Strings(got)
			require.Equal(t, c.want, got)
			for _, x := range f.Build.Additional {
				require.Contains(t, []string{"", "ir", "x"}, text(x), "a row names a further set the files do not have")
			}
		})
	}
}

// TestScriptConfig_sharedConstants: a constant is read once however often it is named: thirty that each name the one
// before twice would be a billion readings.
func TestScriptConfig_sharedConstants(t *testing.T) {
	text := "const c" + itoa(0) + " = '0.8.28';\n"
	for i := 1; i <= 30; i++ {
		text += "const c" + itoa(i) + " = { a: c" + itoa(i-1) + ", b: c" + itoa(i-1) + " };\n"
	}
	v, _ := readScriptConfig(text + "export default c" + itoa(30) + ";\n")
	for range 30 {
		require.Equal(t, litObject, v.kind)
		v = v.fields["b"]
	}
	require.Equal(t, "0.8.28", v.text)
}

func itoa(i int) string { return string(rune('a'+i/26)) + string(rune('a'+i%26)) }
