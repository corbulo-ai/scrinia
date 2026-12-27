package solidity

import (
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Each reading of a configuration answers any text with what it states or an error: it does not panic, and it ends.

func FuzzRemappings(f *testing.F) {
	for _, s := range []string{"a/=b/\n", "ctx:a/=b/\n\n", "=b", "a:=b", ":=", "a", "\x00=\xff"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		rs, err := readRemappingsFile(raw)
		if err != nil {
			return
		}
		for _, r := range rs {
			if r.prefix == "" {
				t.Fatalf("a remapping of the empty prefix: %+v", r)
			}
		}
	})
}

func FuzzGitmodules(f *testing.F) {
	for _, s := range []string{"[submodule \"lib/a\"]\n\tpath = lib/a\n\turl = https://x/y\n", "[", "[]", "path = a", "[submodule]\npath=\"a", "[submodule \"]\"] # c\nurl", "[submodule \"a\"]\npath = ../..\n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		subs, err := readGitmodules(raw)
		for _, s := range subs {
			if err != nil || s.path == "" || s.line == 0 {
				t.Fatalf("a submodule %+v (error %v)", s, err)
			}
		}
	})
}

func FuzzFoundryLock(f *testing.F) {
	for _, s := range []string{`{"lib/a":{"rev":"0123"}}`, `{"lib/a":{"tag":{"name":"v1","rev":"01"}},"b":{"branch":{"name":"m","rev":"02"}}}`, `{`, `{}`, `[]`, `null`, ``, `{"a":null}`, `{"a":{}}`, `{"a":{"rev":1}}`, `{"a":{"rev":"1"}} x`, `{"a":{"rev":"1"},}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		locks, err := readFoundryLock(raw)
		for k, l := range locks {
			if err == nil && (l == nil || l.rev == "" || l.line == 0) {
				t.Fatalf("library %q: %+v", k, l)
			}
		}
	})
}

func FuzzScriptConfig(f *testing.F) {
	for _, s := range []string{
		"export default { solidity: { version: '0.8.28', settings: { optimizer: { enabled: true, runs: 200 } } } };",
		"const a = { b: 1 } as const;\nmodule.exports = { ...a, solidity: a, x: `y${a}`, z: [1, 'c'] }\n",
		"const a = b, b = a; export default a", "const a = {x: a}; export default {a}", "export default {", "`${`${", "export default [[[{a:[", "'\\", "module.exports = ", "/*", "#!x", "export default",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(_ *testing.T, raw []byte) {
		v, _ := readScriptConfig(string(raw))
		readHardhat("", "hardhat.config.js", string(raw))
		_ = v
	})
}

// FuzzFoundryBuild: what a foundry.toml states is written as rows that name the compiler's settings, or as gaps.
func FuzzFoundryBuild(f *testing.F) {
	for _, s := range []string{
		"[profile.default]\nsolc = \"0.8.28\"\nvia_ir = true\noptimizer_runs = 200\nevm_version = \"paris\"\n",
		"[profile.default]\nadditional_compiler_profiles = [{ name = \"a\", via_ir = true }]\ncompilation_restrictions = [{ paths = \"src/*.sol\", via_ir = true, max_optimizer_runs = 1 }]\n[profile.ci]\nextends = \"x.toml\"\n",
		"[profile.default]\ncompilation_restrictions = [{ paths = \"{[\", version = \">=0.8\" }]\n", "[profile]\ndefault = 1\n", "profile = 1", "[profile.default]\nsrc = 1\noptimizer = \"x\"\nsolc = []\n",
		"[profile.default.optimizer_details]\nyul = 1\n[fuzz]\nruns = -1\n", "[profile.default]\ncompilation_restrictions = 3\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		facts := builtFrom(t, map[string]string{"foundry.toml": string(raw), "src/A.sol": "pragma solidity ^0.8.0;\nimport './B.sol';\ncontract A {}\n", "src/B.sol": "contract B {}\n"})
		for i, c := range facts.Compiled.Compl {
			if (c == model.CompletenessExact) != (facts.Compiled.Reason[i] == model.ReasonInvalid) {
				t.Fatalf("row %d: %v because %v", i, c, facts.Compiled.Reason[i])
			}
		}
	})
}

// builtFrom are the module facts of a project of files in memory.
func builtFrom(t *testing.T, files map[string]string) *model.ModuleFacts {
	t.Helper()
	st, _ := planned(t, files)
	facts, err := st.Modules()
	if err != nil {
		t.Fatal(err)
	}
	return facts
}

// FuzzReadTOMLLines: no text stops the reading otherwise than by its end, and a line it names is one of the text.
func FuzzReadTOMLLines(f *testing.F) {
	for _, s := range []string{
		"[profile.default]\nsolc = \"0.8.28\"\nremappings = [\"a/=b/\", 'c=d']\n[[profile.default.x]]\nn = 1\n",
		"a.\"b c\".d = { e = 1, f = [ { g = \"\"\"x\n\\\"y\"\"\" } ] } # c\n", "[a", "[[a]", "a = [", "a = {", "a = '''", "a = \"\\", "a = {b = ]}", "= 1", "a = {,}", "a=[}",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var v map[string]any
		_, err := toml.Decode(string(raw), &v)
		lines := uint32(1)
		for _, c := range raw {
			if c == '\n' {
				lines++
			}
		}
		out := lang.ReadTOMLLines(raw)
		for k, l := range out.Keys {
			if err == nil && (l < 1 || l > lines) {
				t.Fatalf("key %q is on line %d of %d", k, l, lines)
			}
		}
	})
}
