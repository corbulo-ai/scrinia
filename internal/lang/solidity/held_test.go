package solidity

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	ozUp    = "1111111111111111111111111111111111111111"
	oz      = "2222222222222222222222222222222222222222"
	std     = "3333333333333333333333333333333333333333"
	unused  = "4444444444444444444444444444444444444444"
	ofTests = "5555555555555555555555555555555555555555"
)

// heldLibrary writes a version of a git library as a fetch leaves it (libfetch): its files, and VERIFIED with the hash and
// the submodules of its commit.
func heldLibrary(t *testing.T, held, module, commit string, files, submodules map[string]string) {
	t.Helper()
	dir, err := lang.HeldDir(held, lang.GitEcosystem, module, commit)
	require.NoError(t, err)
	hash, ok := lang.GitHash(commit)
	require.True(t, ok)
	verified := hash + "\n"
	for p, c := range submodules {
		verified += "submodule \"" + p + "\" " + c + "\n"
	}
	files[lang.HeldVerified] = verified
	for p, text := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, p), []byte(text), 0o644))
	}
}

func resolvedWith(t *testing.T, libs *lang.Libraries, files, beside map[string]string) *steps {
	t.Helper()
	return resolvedAt(t, limits(t, 2), libs, files, beside)
}

// resolvedAt is resolvedWith under the limits lim.
func resolvedAt(t *testing.T, lim *capacity.Limits, libs *lang.Libraries, files, beside map[string]string) *steps {
	t.Helper()
	l := sharedLanguage(t).WithLibraries(libs)
	src := langtest.Src{}
	var lf []lang.File
	for p, text := range beside {
		src[p] = []byte(text)
	}
	for p, text := range files {
		src[p] = []byte(text)
	}
	for _, p := range sortedText(files) {
		b := []byte(files[p])
		class := model.CodeClassSource
		role := lang.RoleSource
		if filepath.Ext(p) != ".sol" {
			role = lang.RoleManifest
		}
		lf = append(lf, lang.File{Path: p, Size: int64(len(b)), Content: sha256.Sum256(b), Class: class, Role: role})
	}
	st := l.Steps().(*steps)
	_, err := st.Resolve(context.Background(), lf, parsedAll(t, st.Parse(lf, src, lim)), src, lim)
	require.NoError(t, err)
	return st
}

// The checkout of these tests is composed: the repository is at app/, its .gitmodules beside its foundry.toml. The
// libraries' layouts are OpenZeppelin's of version 5: OwnableUpgradeable is in the upgradeable repository and takes
// Initializable from the other, its own submodule, by the project's remapping. solmate is imported by no file.
var (
	heldSubs = map[string]string{"app/lib/openzeppelin-contracts-upgradeable": ozUp, "app/lib/forge-std": std,
		"app/lib/solmate": unused, "app/lib/ds-test": ofTests}
	heldBeside = map[string]string{"app/.gitmodules": `[submodule "up"]
	path = lib/openzeppelin-contracts-upgradeable
	url = https://github.com/OpenZeppelin/openzeppelin-contracts-upgradeable
[submodule "std"]
	path = lib/forge-std
	url = https://github.com/foundry-rs/forge-std.git
[submodule "solmate"]
	path = lib/solmate
	url = https://github.com/transmissions11/solmate
[submodule "dst"]
	path = lib/ds-test
	url = git@github.com:dapphub/ds-test.git
`}
	heldFiles = map[string]string{
		"app/foundry.toml": "[profile.default]\n",
		"app/remappings.txt": "@openzeppelin/contracts-upgradeable/=lib/openzeppelin-contracts-upgradeable/contracts/\n" +
			"@openzeppelin/contracts/=lib/openzeppelin-contracts-upgradeable/lib/openzeppelin-contracts/contracts/\n",
		"app/src/Vault.sol": `pragma solidity ^0.8.20;
import {OwnableUpgradeable} from "@openzeppelin/contracts-upgradeable/access/OwnableUpgradeable.sol";
contract Vault is OwnableUpgradeable { function pay() external onlyOwner {} }
`,
		"app/test/Vault.t.sol": "pragma solidity ^0.8.20;\nimport {Test} from \"forge-std/Test.sol\";\nimport \"ds-test/test.sol\";\ncontract VaultTest is Test {}\n",
	}
	up      = "github.com/OpenZeppelin/openzeppelin-contracts-upgradeable"
	upFiles = func() map[string]string {
		return map[string]string{
			".gitmodules": "[submodule \"oz\"]\n\tpath = lib/openzeppelin-contracts\n\turl = https://github.com/OpenZeppelin/openzeppelin-contracts\n",
			"contracts/access/OwnableUpgradeable.sol": `pragma solidity ^0.8.20;
import {Initializable} from "@openzeppelin/contracts/proxy/utils/Initializable.sol";
import {Strings} from "@openzeppelin/contracts/utils/Strings.sol";
abstract contract OwnableUpgradeable is Initializable {
    modifier onlyOwner() { _; }
    function transferOwnership(address to) public virtual onlyOwner {}
}
`}
	}
)

func plannedOf(t *testing.T, st *steps) map[string]string {
	t.Helper()
	ls, err := st.PlannedLibraries(context.Background())
	require.NoError(t, err)
	out := map[string]string{}
	for _, l := range ls {
		require.Equal(t, lang.GitEcosystem, l.Ecosystem)
		state := "to fetch"
		switch {
		case l.NotFetchable != "":
			state = l.NotFetchable
		case l.Held:
			state = "held"
		}
		if l.NotFetchable == "" {
			require.Equal(t, "git-commit:"+l.Version, l.Hash)
		}
		out[l.Module+"@"+l.Version] = state
	}
	return out
}

// TestPlannedLibraries_git: a repository file's import plans the submodule it leads to, at the commit git records; one no
// file imports is not planned; one whose URL is no http(s) one is, with why. The library a held one takes a base of the
// repository's contract from is planned in the next round, whose import alone would not (Strings is in the same
// library here, and imported by no contract's base).
func TestPlannedLibraries_git(t *testing.T) {
	held := t.TempDir()
	libs := &lang.Libraries{Held: held, Submodules: heldSubs}
	const upgradeable, dstest = "github.com/OpenZeppelin/openzeppelin-contracts-upgradeable@" + ozUp, "app/lib/ds-test@" + ofTests
	ssh := `its repository is no URL`
	first := map[string]string{upgradeable: "to fetch", "github.com/foundry-rs/forge-std@" + std: "to fetch", dstest: ssh}
	require.Equal(t, first, plannedOf(t, resolvedWith(t, libs, heldFiles, heldBeside)))

	heldLibrary(t, held, up, ozUp, upFiles(), map[string]string{"lib/openzeppelin-contracts": oz})
	first[upgradeable], first["github.com/OpenZeppelin/openzeppelin-contracts@"+oz] = "held", "to fetch"
	require.Equal(t, first, plannedOf(t, resolvedWith(t, libs, heldFiles, heldBeside)))

	require.Empty(t, plannedOf(t, resolvedWith(t, &lang.Libraries{Submodules: heldSubs}, map[string]string{"app/foundry.toml": "",
		"app/src/A.sol": "contract A {}"}, heldBeside)), "nothing is imported")
}

// TestPlannedLibraries_forTheLibraryItself: what a held library imports and the repository's contracts do not inherit from is
// not planned.
func TestPlannedLibraries_forTheLibraryItself(t *testing.T) {
	held := t.TempDir()
	heldLibrary(t, held, "example.com/a", ozUp, map[string]string{
		".gitmodules": "[submodule \"b\"]\n\tpath = lib/b\n\turl = https://example.com/b\n",
		"src/A.sol":   "import {B} from \"../lib/b/src/B.sol\";\ncontract A { B b; }\n"}, map[string]string{"lib/b": oz})
	files := map[string]string{"foundry.toml": "", "src/V.sol": "import {A} from \"a/A.sol\";\ncontract V is A {}\n"}
	st := resolvedWith(t, &lang.Libraries{Held: held, Submodules: map[string]string{"lib/a": ozUp}}, files,
		map[string]string{".gitmodules": "[submodule \"a\"]\n\tpath = lib/a\n\turl = https://example.com/a\n"})
	require.Equal(t, map[string]string{"example.com/a@" + ozUp: "held"}, plannedOf(t, st))
}

// TestHeldSource: an import leads to the held file as it would to one checked out: under the project's remappings, one Foundry
// derives (forge-std/ to its src/), and a held library's own submodule. The file has the identity its package's stub
// has, is no unit, and its contract's functions are the heir's, their bodies in the library.
func TestHeldSource(t *testing.T) {
	held := t.TempDir()
	heldLibrary(t, held, up, ozUp, upFiles(), map[string]string{"lib/openzeppelin-contracts": oz})
	heldLibrary(t, held, "github.com/OpenZeppelin/openzeppelin-contracts", oz, map[string]string{
		"contracts/proxy/utils/Initializable.sol": "abstract contract Initializable { function version() public {} }\n",
		"contracts/utils/Strings.sol":             "library Strings {}\n"}, nil)
	heldLibrary(t, held, "github.com/foundry-rs/forge-std", std, map[string]string{"src/Test.sol": "abstract contract Test {}\n"}, nil)
	p := resolvedWith(t, &lang.Libraries{Held: held, Submodules: heldSubs}, heldFiles, heldBeside).plan
	require.Len(t, p.units, 2, "the repository's own files")
	vault := p.byPath["app/src/Vault.sol"]
	o := p.outcomes[vault][0]
	require.Equal(t, "@openzeppelin/contracts-upgradeable/access/OwnableUpgradeable.sol", p.pkg(o.file))
	require.Equal(t, viaRemapping, o.via)
	var bases []string
	for _, c := range p.linearize(ckey{vault, "Vault"}).list {
		bases = append(bases, p.pkg(c.file)+" "+c.name)
	}
	require.Equal(t, []string{"app/src/Vault.sol Vault", "@openzeppelin/contracts-upgradeable/access/OwnableUpgradeable.sol OwnableUpgradeable",
		"@openzeppelin/contracts/proxy/utils/Initializable.sol Initializable"}, bases)
	var has []string
	for _, u := range p.unseen[ckey{vault, "Vault"}] {
		has = append(has, u.signature+" "+u.why.String()+" "+u.library)
	}
	require.ElementsMatch(t, []string{"transferOwnership(address) LibraryBodyNotImported github.com/OpenZeppelin/openzeppelin-contracts-upgradeable@" + ozUp,
		"version() LibraryBodyNotImported github.com/OpenZeppelin/openzeppelin-contracts@" + oz}, has)
	tests := p.outcomes[p.byPath["app/test/Vault.t.sol"]]
	require.Equal(t, viaRemappingAuto, tests[0].via)
	require.Equal(t, "app/lib/forge-std/src/Test.sol", p.place(tests[0].file))
}

// TestHeldSource_theCheckoutComesFirst: a submodule whose files the checkout holds is read from the checkout, though the run
// holds its commit.
func TestHeldSource_theCheckoutComesFirst(t *testing.T) {
	held := t.TempDir()
	heldLibrary(t, held, "example.com/a", ozUp, map[string]string{"src/A.sol": "contract A {}\n"}, nil)
	st := resolvedWith(t, &lang.Libraries{Held: held, Submodules: map[string]string{"lib/a": ozUp}},
		map[string]string{"foundry.toml": "", "lib/a/src/A.sol": "contract A {}", "src/V.sol": "import \"a/A.sol\";\ncontract V is A {}\n"},
		map[string]string{".gitmodules": "[submodule \"a\"]\n\tpath = lib/a\n\turl = https://example.com/a\n"})
	require.Equal(t, st.plan.byPath["lib/a/src/A.sol"], st.plan.outcomes[st.plan.byPath["src/V.sol"]][0].file)
	require.Empty(t, plannedOf(t, st))
}

// TestNotHeld_namesTheLibrary: with no source held, what a contract has from a library is still a gap, which names the library
// and its commit: beside the members the package's stub declares, and for a base nothing declares.
func TestNotHeld_namesTheLibrary(t *testing.T) {
	files := map[string]string{"app/foundry.toml": "", "app/remappings.txt": heldFiles["app/remappings.txt"],
		"app/src/Vault.sol": heldFiles["app/src/Vault.sol"],
		"app/src/Pool.sol":  "import {ReentrancyGuard} from \"solmate/utils/Nothing.sol\";\ncontract Pool is ReentrancyGuard {}\n"}
	p := resolvedWith(t, &lang.Libraries{Submodules: heldSubs}, files, heldBeside).plan
	vault := p.unseen[ckey{p.byPath["app/src/Vault.sol"], "Vault"}]
	require.NotEmpty(t, vault)
	for _, u := range vault {
		require.NotNil(t, u.member, u.signature)
		require.Contains(t, []model.Reason{model.ReasonStubVersion, model.ReasonDeclarationWithoutBody}, u.why)
		require.Contains(t, u.library, "github.com/OpenZeppelin/openzeppelin-contracts-upgradeable@"+ozUp)
	}
	pool := p.unseen[ckey{p.byPath["app/src/Pool.sol"], "Pool"}]
	require.Len(t, pool, 1)
	require.Equal(t, "github.com/transmissions11/solmate@"+unused, pool[0].library)
	require.Equal(t, model.ReasonMissingDependency, pool[0].why)
}

// TestRequirement_commitGitRecords: a library that is only declared is at the commit git records: Exact, no longer
// Unpinned; where foundry.lock names another one, git's is the code a checkout gives and the requirement is Open
// (Configuration).
func TestRequirement_commitGitRecords(t *testing.T) {
	for _, tt := range []struct {
		name, lock, revision string
		subs                 map[string]string
		why                  model.Reason
	}{
		{"git alone", "", ozUp, map[string]string{"lib/a": ozUp}, model.ReasonInvalid},
		{"git and the same lock", `{"lib/a": {"rev": "` + ozUp + `"}}`, ozUp, map[string]string{"lib/a": ozUp}, model.ReasonInvalid},
		{"git and another lock", `{"lib/a": {"tag": {"name": "v1.2.3", "rev": "` + oz + `"}}}`, ozUp, map[string]string{"lib/a": ozUp}, model.ReasonConfiguration},
		{"no commit known", "", "", nil, model.ReasonUnpinned},
	} {
		t.Run(tt.name, func(t *testing.T) {
			beside := map[string]string{".gitmodules": "[submodule \"a\"]\n\tpath = lib/a\n\turl = https://example.com/a\n"}
			if tt.lock != "" {
				beside["foundry.lock"] = tt.lock
			}
			f, err := resolvedWith(t, &lang.Libraries{Submodules: tt.subs}, map[string]string{"foundry.toml": "", "src/A.sol": "contract A {}"}, beside).Modules()
			require.NoError(t, err)
			q := &f.Requirements
			require.Len(t, q.Reason, 1)
			require.Equal(t, tt.why, q.Reason[0])
			got := ""
			if q.Revision[0] != model.NoStr {
				got = f.Strings.At(q.Revision[0])
			}
			require.Equal(t, tt.revision, got)
			for _, v := range f.Modules.Version {
				require.Equal(t, model.NoStr, v, "the lock's tag is not the version of git's commit")
			}
		})
	}
}

// TestModules_composedCheckout: a repository composed into a checkout beside others has its .gitmodules at its own directory.
func TestModules_composedCheckout(t *testing.T) {
	f, err := resolvedWith(t, nil, map[string]string{"app/foundry.toml": "", "app/src/A.sol": "contract A {}"}, heldBeside).Modules()
	require.NoError(t, err)
	var dirs []string
	for i, d := range f.Requirements.Requested {
		dirs = append(dirs, f.Strings.At(f.Requirements.SiteFile[i])+" "+f.Strings.At(d))
	}
	require.Equal(t, []string{"app/.gitmodules lib/ds-test", "app/.gitmodules lib/forge-std",
		"app/.gitmodules lib/openzeppelin-contracts-upgradeable", "app/.gitmodules lib/solmate"}, dirs)
}

// TestCompiledWith_heldPragma: the pragma of a held library's file takes part in the choice of the compiler, and the file is no
// longer one the build lacks.
func TestCompiledWith_heldPragma(t *testing.T) {
	held := t.TempDir()
	files := map[string]string{"foundry.toml": "", "src/V.sol": "pragma solidity ^0.8.0;\nimport \"a/A.sol\";\ncontract V is A {}\n"}
	beside := map[string]string{".gitmodules": "[submodule \"a\"]\n\tpath = lib/a\n\turl = https://example.com/a\n"}
	libs := &lang.Libraries{Held: held, Submodules: map[string]string{"lib/a": ozUp}}
	require.True(t, resolvedWith(t, libs, files, beside).plan.importFacts().units[0].lacks)
	heldLibrary(t, held, "example.com/a", ozUp, map[string]string{"src/A.sol": "pragma solidity 0.8.19;\ncontract A {}\n"}, nil)
	at := resolvedWith(t, libs, files, beside).plan.importFacts().units[0]
	require.False(t, at.lacks)
	want := &importFacts{admit: []span{everything}}
	want.admitted("0.8.19")
	require.Equal(t, want.admit, at.admit)
}

// TestUnitKey_whatALibraryHolds: a unit's key changes with what the libraries its file reaches hold, at any depth: a
// library held in a later round, or another commit, changes the declarations the unit is made from.
func TestUnitKey_whatALibraryHolds(t *testing.T) {
	held := t.TempDir()
	libs := &lang.Libraries{Held: held, Submodules: heldSubs}
	key := func() [32]byte {
		p := resolvedWith(t, libs, heldFiles, heldBeside).plan
		return p.key(p.unitOf[p.byPath["app/src/Vault.sol"]])
	}
	seen := map[[32]byte]string{key(): "nothing held"}
	heldLibrary(t, held, up, ozUp, upFiles(), map[string]string{"lib/openzeppelin-contracts": oz})
	require.NotContains(t, seen, key(), "the library is held")
	seen[key()] = "the library"
	heldLibrary(t, held, "github.com/OpenZeppelin/openzeppelin-contracts", oz, map[string]string{
		"contracts/proxy/utils/Initializable.sol": "abstract contract Initializable {}\n"}, nil)
	require.NotContains(t, seen, key(), "its own library is held")
}
