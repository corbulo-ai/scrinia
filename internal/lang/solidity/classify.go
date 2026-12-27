package solidity

import (
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Manifest names the language reads: Foundry's configuration and the remappings file solc's tool chains read.
const (
	foundryName    = "foundry.toml"
	remappingsName = "remappings.txt"
	// foundryTestSuffix is Foundry's naming of a test file (forge init's test/Counter.t.sol; the Foundry Book's
	// "Tests"): a contract file named so holds tests whichever directory it is in
	foundryTestSuffix = ".t.sol"
)

// hardhatConfigs are the names of a Hardhat project's configuration (a script the index never runs: its presence
// marks the project root).
var hardhatConfigs = []string{"hardhat.config.ts", "hardhat.config.js", "hardhat.config.cjs", "hardhat.config.mjs",
	"hardhat.config.cts", "hardhat.config.mts"}

// Claims reports whether p is a Solidity source file, a file the language reads, or an ABI file (abi.go).
func (*Language) Claims(p string) bool {
	base := path.Base(p)
	return base == foundryName || base == remappingsName || strings.HasSuffix(p, ".sol") || abiPath(p) != abiNone || chainFile(p)
}

// chainName is the file hardhat-deploy keeps the chain's id in, beside the records of a network (hardhat-deploy v0.12.4,
// DeploymentsManager.ts saveDeployment): deployments/<network>/.chainId.
const chainName = ".chainId"

func chainFile(p string) bool {
	return path.Base(p) == chainName && path.Base(path.Dir(path.Dir(p))) == lang.RecordsDir
}

// Classify classifies a claimed file by the tool chains' layout rules. foundry.toml and
// remappings.txt are Config. A file under node_modules/ is a copy of a dependency (Vendored); so is one under the
// library directory lib/ of a Foundry project (a directory above holding foundry.toml), whichever project nearer
// it holds. Relative to the nearest Foundry project: test/ holds the tests forge runs (Test), and so does a *.t.sol
// file anywhere else (Test); script/ the scripts it runs (Tooling), out/ and cache/ its build output, which nothing
// compiles (ignored by the tool rule). Relative
// to the nearest Hardhat project (a hardhat.config.* beside it): artifacts/ and cache/ are its build output. Every
// other Solidity file is Source. The directory names are Foundry's defaults: foundry.toml may rename them, but a
// classifier sees only which files exist (lang.Tree), not their content, so a renamed directory is classed by the
// defaults.
func (*Language) Classify(p string, content []byte, tree lang.Tree) (lang.Classification, error) {
	c := lang.Classification{Class: model.CodeClassSource, Role: lang.RoleSource}
	if form := abiPath(p); form != abiNone {
		return classifyABI(p, form, content), nil
	}
	if chainFile(p) {
		c.Class, c.Role = model.CodeClassConfig, lang.RoleData
		return c, nil
	}
	if base := path.Base(p); base == foundryName || base == remappingsName {
		c.Class, c.Role = model.CodeClassConfig, lang.RoleManifest
		return c, nil
	}
	if underNodeModules(p) {
		c.Class = model.CodeClassVendored
		return c, nil
	}
	nearest := ""
	found := false
	for dir := dirOf(p); ; dir = dirOf(dir) {
		if tree.Exists(joinPath(dir, foundryName)) {
			if first(relTo(p, dir)) == "lib" {
				c.Class = model.CodeClassVendored
				return c, nil
			}
			if !found {
				nearest, found = dir, true
			}
		}
		if dir == "" {
			break
		}
	}
	if found {
		switch first(relTo(p, nearest)) {
		case "test":
			c.Class = model.CodeClassTest
		case "script":
			c.Class = model.CodeClassTooling
		case "out", "cache":
			c.Ignored = lang.IgnoredByToolRule
		}
		if c.Class == model.CodeClassSource && strings.HasSuffix(p, foundryTestSuffix) {
			c.Class = model.CodeClassTest // Foundry's naming of a test file, wherever it sits (solmate's src/test/*.t.sol)
		}
		return c, nil
	}
	if dir, ok := hardhatRoot(p, tree); ok {
		switch first(relTo(p, dir)) {
		case "artifacts", "cache":
			c.Ignored = lang.IgnoredByToolRule
		}
	}
	return c, nil
}

// hardhatRoot is the nearest directory above p holding a Hardhat configuration.
func hardhatRoot(p string, tree lang.Tree) (string, bool) {
	for dir := dirOf(p); ; dir = dirOf(dir) {
		for _, n := range hardhatConfigs {
			if tree.Exists(joinPath(dir, n)) {
				return dir, true
			}
		}
		if dir == "" {
			return "", false
		}
	}
}

// underNodeModules reports a path with a node_modules segment.
func underNodeModules(p string) bool {
	return strings.HasPrefix(p, "node_modules/") || strings.Contains(p, "/node_modules/")
}

// dirOf is a path's directory ("" for the checkout root).
func dirOf(p string) string {
	d := path.Dir(p)
	if d == "." {
		return ""
	}
	return d
}

// joinPath joins a directory ("" for the root) and a relative name.
func joinPath(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

// relTo is p relative to dir ("" for the root); p must be under dir.
func relTo(p, dir string) string {
	if dir == "" {
		return p
	}
	return strings.TrimPrefix(p, dir+"/")
}

// under reports p at or below dir ("" is the root).
func under(p, dir string) bool { return dir == "" || p == dir || strings.HasPrefix(p, dir+"/") }

// first is a relative path's first segment, "" for a file at the top.
func first(rel string) string {
	f, _, ok := strings.Cut(rel, "/")
	if !ok {
		return ""
	}
	return f
}
