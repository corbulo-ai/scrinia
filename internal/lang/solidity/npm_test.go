package solidity

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// heldPackage writes a version of an npm package as a fetch leaves it.
func heldPackage(t *testing.T, held, name, version string, files map[string]string) {
	t.Helper()
	dir, err := lang.HeldDir(held, npm.Ecosystem, name, version)
	require.NoError(t, err)
	files[lang.HeldVerified] = "sha512-Ng==\n"
	for p, text := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, p), []byte(text), 0o644))
	}
}

func plannedPackages(t *testing.T, st *steps) map[string]string {
	t.Helper()
	ls, err := st.PlannedLibraries(context.Background())
	require.NoError(t, err)
	out := map[string]string{}
	for _, l := range ls {
		require.Equal(t, npm.Ecosystem, l.Ecosystem)
		state := l.Hash
		if l.NotFetchable != "" {
			state = l.NotFetchable
		} else if l.Held {
			state = "held"
		}
		out[l.Module+"@"+l.Version] = state
	}
	return out
}

// hardhatLock installs @openzeppelin/contracts 5.0.2 for the repository and 4.9.6 for zz-vaults alone, and packages no
// contract imports.
const hardhatLock = `{"lockfileVersion": 3, "packages": {
  "": {"name": "app"},
  "node_modules/@openzeppelin/contracts": {"version": "5.0.2", "resolved": "https://registry.npmjs.org/@openzeppelin/contracts/-/contracts-5.0.2.tgz", "integrity": "sha512-b3o1"},
  "node_modules/zz-vaults": {"version": "1.0.0", "resolved": "https://registry.npmjs.org/zz-vaults/-/zz-vaults-1.0.0.tgz", "integrity": "sha512-dmF1"},
  "node_modules/zz-vaults/node_modules/@openzeppelin/contracts": {"version": "4.9.6", "resolved": "https://registry.npmjs.org/@openzeppelin/contracts/-/contracts-4.9.6.tgz", "integrity": "sha512-b3o0"},
  "node_modules/zz-forked": {"version": "0.9.0", "resolved": "git+ssh://git@github.com/example/forked.git#0123456"},
  "node_modules/typescript": {"version": "5.4.0", "resolved": "https://registry.npmjs.org/typescript/-/typescript-5.4.0.tgz", "integrity": "sha512-dHM="}}}`

var hardhatFiles = map[string]string{
	"contracts/Vault.sol": `pragma solidity ^0.8.20;
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
contract Vault is Ownable { function pay() external onlyOwner {} }
`,
	"contracts/Pool.sol": "import {BaseVault} from \"zz-vaults/BaseVault.sol\";\ncontract Pool is BaseVault {}\n",
	"contracts/Fork.sol": "import \"zz-forked/F.sol\";\ncontract Fork {}\n"}

const baseVault = "import {Ownable} from \"@openzeppelin/contracts/access/Ownable.sol\";\nabstract contract BaseVault is Ownable { function sweep() public onlyOwner {} }\n"

// TestPlannedLibraries_npm: a repository file's import plans the package version the lockfile installs where the import
// finds it, with the lock's integrity; a package no contract imports is not planned; one installed from a git repository says why
// it is not fetched. A held package's own copy of another is planned for the base a repository contract inherits.
func TestPlannedLibraries_npm(t *testing.T) {
	held := t.TempDir()
	libs, beside := &lang.Libraries{Held: held}, map[string]string{"package-lock.json": hardhatLock}
	want := map[string]string{"@openzeppelin/contracts@5.0.2": "sha512-b3o1", "zz-vaults@1.0.0": "sha512-dmF1",
		"zz-forked@0.9.0": "its lock entry installs it from git+ssh://git@github.com/example/forked.git#0123456, which is no registry"}
	require.Equal(t, want, plannedPackages(t, resolvedWith(t, libs, hardhatFiles, beside)))

	heldPackage(t, held, "zz-vaults", "1.0.0", map[string]string{"BaseVault.sol": baseVault})
	want["zz-vaults@1.0.0"], want["@openzeppelin/contracts@4.9.6"] = "held", "sha512-b3o0"
	require.Equal(t, want, plannedPackages(t, resolvedWith(t, libs, hardhatFiles, beside)))
}

// TestHeldSource_npm: an import reads the held file of the copy Node would find, under the identity the package's stub has: the
// nearest one, so a package's own copy and never the repository's of another version, held or not.
func TestHeldSource_npm(t *testing.T) {
	held := t.TempDir()
	libs, beside := &lang.Libraries{Held: held}, map[string]string{"package-lock.json": hardhatLock}
	ownable := func(says string) map[string]string {
		return map[string]string{"access/Ownable.sol": "abstract contract Ownable { modifier onlyOwner() { _; } function " + says + "() public {} }\n"}
	}
	heldPackage(t, held, "zz-vaults", "1.0.0", map[string]string{"BaseVault.sol": baseVault})
	heldPackage(t, held, "@openzeppelin/contracts", "5.0.2", ownable("five"))
	has := func() []string {
		p := resolvedWith(t, libs, hardhatFiles, beside).plan
		require.Len(t, p.units, 3, "the repository's own files")
		require.Equal(t, viaNodeModules, p.outcomes[p.byPath["contracts/Vault.sol"]][0].via)
		require.Equal(t, "@openzeppelin/contracts/access/Ownable.sol", p.pkg(p.outcomes[p.byPath["contracts/Vault.sol"]][0].file))
		var out []string
		for _, u := range p.unseen[ckey{p.byPath["contracts/Pool.sol"], "Pool"}] {
			if u.library != "zz-vaults@1.0.0" {
				out = append(out, u.library)
			}
		}
		return out
	}
	for _, l := range has() {
		require.Equal(t, "@openzeppelin/contracts@4.9.6", l, "not held: named, and not read from 5.0.2")
	}
	require.NotEmpty(t, has())
	heldPackage(t, held, "@openzeppelin/contracts", "4.9.6", ownable("four"))
	require.Equal(t, []string{"@openzeppelin/contracts@4.9.6"}, has())
}

// TestHeldSource_npmRemapped: a Foundry project that remaps into node_modules, or names it as its library directory, reads the
// package the lockfile installs there.
func TestHeldSource_npmRemapped(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"remapping":         {"foundry.toml": "", "remappings.txt": "@oz/=node_modules/@openzeppelin/contracts/\n", "src/V.sol": "import \"@oz/access/Ownable.sol\";\ncontract V is Ownable {}\n"},
		"library directory": {"foundry.toml": "[profile.default]\nlibs = [\"node_modules\"]\n", "src/V.sol": "import \"@openzeppelin/contracts/access/Ownable.sol\";\ncontract V is Ownable {}\n"},
		"no lib directory":  {"foundry.toml": "", "src/V.sol": "import \"@openzeppelin/contracts/access/Ownable.sol\";\ncontract V is Ownable {}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			held := t.TempDir()
			libs := &lang.Libraries{Held: held}
			beside := map[string]string{"package-lock.json": hardhatLock, "package.json": `{"dependencies": {"@openzeppelin/contracts": "^5.0.0"}}`}
			require.Equal(t, map[string]string{"@openzeppelin/contracts@5.0.2": "sha512-b3o1"}, plannedPackages(t, resolvedWith(t, libs, files, beside)))
			heldPackage(t, held, "@openzeppelin/contracts", "5.0.2", map[string]string{"access/Ownable.sol": "abstract contract Ownable {}\n"})
			p := resolvedWith(t, libs, files, beside).plan
			to := p.outcomes[p.byPath["src/V.sol"]][0].file
			require.GreaterOrEqual(t, to, p.nReal)
			require.Equal(t, "@openzeppelin/contracts@5.0.2", p.stubOf[to].module())
		})
	}
}

// TestHeldSource_versionNotStated: pnpm's lockfile, as it is read, does not say which version a package's own dependency is
// installed at. The repository's version is not taken for it, held or not, nor the stub of that version as exact; a package it
// takes from whoever installs it (a peer) is the repository's.
func TestHeldSource_versionNotStated(t *testing.T) {
	const lock = "importers:\n  .:\n    dependencies:\n      '@openzeppelin/contracts':\n        specifier: 5.7.0\n        version: 5.7.0\n      zz-vaults:\n        specifier: 1.0.0\n        version: 1.0.0\n" +
		"packages:\n  '@openzeppelin/contracts@5.7.0':\n    resolution: {integrity: sha512-b3o1}\n  zz-vaults@1.0.0:\n    resolution: {integrity: sha512-dmF1}\n"
	files := map[string]string{"contracts/Pool.sol": hardhatFiles["contracts/Pool.sol"]}
	for _, tt := range []struct{ name, manifest, planned, state, library string }{
		{"its own", `{"dependencies": {"@openzeppelin/contracts": "^4.9.0"}}`, "@openzeppelin/contracts@",
			"no lockfile states which version zz-vaults@1.0.0 is installed with", "@openzeppelin/contracts, its version not known"},
		{"a peer", `{"peerDependencies": {"@openzeppelin/contracts": "^5.0.0"}}`, "@openzeppelin/contracts@5.7.0", "sha512-b3o1", "@openzeppelin/contracts@5.7.0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			held := t.TempDir()
			heldPackage(t, held, "zz-vaults", "1.0.0", map[string]string{"BaseVault.sol": baseVault, "package.json": tt.manifest})
			st := resolvedWith(t, &lang.Libraries{Held: held}, files, map[string]string{"pnpm-lock.yaml": lock})
			require.Equal(t, map[string]string{"zz-vaults@1.0.0": "held", tt.planned: tt.state}, plannedPackages(t, st))
			p := st.plan
			vault := p.outcomes[p.byPath["contracts/Pool.sol"]][0].file
			o := p.outcomes[vault][0]
			require.Equal(t, tt.library, o.lookedIn())
			require.Equal(t, viaStub, o.via)
			require.Equal(t, tt.name == "a peer", o.stand == store.StubExact)
		})
	}
}

// TestStubVersion_ofTheProjectsLock: without the source, the stub is of the version the lockfile installs for the importing
// file, whichever client wrote it and wherever in the checkout it is.
func TestStubVersion_ofTheProjectsLock(t *testing.T) {
	const file = "import {Ownable} from \"@openzeppelin/contracts/access/Ownable.sol\";\ncontract Vault is Ownable {}\n"
	for name, beside := range map[string]map[string]string{
		"npm":           {"package-lock.json": `{"packages": {"node_modules/@openzeppelin/contracts": {"version": "4.9.6"}}}`},
		"npm version 1": {"package-lock.json": `{"lockfileVersion": 1, "dependencies": {"@openzeppelin/contracts": {"version": "4.9.6"}}}`},
		"yarn": {"packages/app/yarn.lock": "# yarn lockfile v1\n\n\"@openzeppelin/contracts@^4.0.0\":\n  version \"4.9.6\"\n",
			"packages/app/package.json": `{"dependencies": {"@openzeppelin/contracts": "^4.0.0"}}`},
		"a workspace member's": {"package-lock.json": `{"packages": {"node_modules/@openzeppelin/contracts": {"version": "5.7.0"},
			"packages/app/node_modules/@openzeppelin/contracts": {"version": "4.9.6"}}}`},
	} {
		t.Run(name, func(t *testing.T) {
			p := resolvedWith(t, nil, map[string]string{"packages/app/contracts/Vault.sol": file}, beside).plan
			o := p.outcomes[p.byPath["packages/app/contracts/Vault.sol"]][0]
			require.Equal(t, viaStub, o.via)
			require.Equal(t, "@openzeppelin/contracts@4.9.6", p.stubOf[o.file].module())
			require.Equal(t, store.StubExact, o.stand)
			for _, u := range p.unseen[ckey{p.byPath["packages/app/contracts/Vault.sol"], "Vault"}] {
				require.Equal(t, model.ReasonDeclarationWithoutBody, u.why)
				require.Equal(t, "@openzeppelin/contracts@4.9.6", u.library)
			}
		})
	}
}

// TestUnitKey_theLock: a unit's key changes with the version the lockfile installs of what it imports, and not with that of
// a package no contract of it imports. The contract inherits nothing: what it reads of the package is a stub, whose own
// version is the same for all three.
func TestUnitKey_theLock(t *testing.T) {
	const file = "import {Ownable} from \"@openzeppelin/contracts/access/Ownable.sol\";\ncontract Reader { function of(Ownable o) public view returns (address) { return o.owner(); } }\n"
	key := func(oz, other string) [32]byte {
		p := resolvedWith(t, nil, map[string]string{"contracts/Reader.sol": file}, map[string]string{
			"package-lock.json": `{"packages": {"node_modules/@openzeppelin/contracts": {"version": "` + oz + `"}, "node_modules/other": {"version": "` + other + `"}}}`}).plan
		return p.key(0)
	}
	base := key("4.9.3", "1.0.0")
	require.Equal(t, base, key("4.9.3", "2.0.0"))
	require.NotEqual(t, base, key("4.9.4", "1.0.0"), "the same stub, 4.9.6, stands for another version")
}
