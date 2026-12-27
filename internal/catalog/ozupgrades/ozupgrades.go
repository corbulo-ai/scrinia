// Package ozupgrades is the catalogue of the files the OpenZeppelin upgrades plugins keep per network (format json): the proxies they made, the implementations and the proxies' admin. A file names no contract, no arguments and no
// receipt, and does not say which implementation a proxy runs.
package ozupgrades

import c "github.com/corbulo-ai/scrinia/internal/catalog"

// names are the names the plugins give a network's file; any other network's is unknown-<chain id>.
var names = map[string]string{
	"mainnet": "1", "morden": "2", "ropsten": "3", "rinkeby": "4", "goerli": "5", "optimism": "10", "kovan": "42", "bsc": "56", "bsc-testnet": "97", "polygon": "137", "sonic": "146", "optimism-goerli": "420", "base": "8453", "holesky": "17000", "arbitrum-one": "42161", "arbitrum-nova": "42170", "arbitrum-goerli": "421613", "arbitrum-sepolia": "421614",
	"avalanche-fuji": "43113", "avalanche": "43114", "celo": "42220", "celo-alfajores": "44787", "polygon-mumbai": "80001",
	"base-sepolia": "84532", "celo-sepolia": "11142220", "sepolia": "11155111", "op-sepolia": "11155420",
}

// list is the rule of one list of the file; called is the member that says what kind a contract of it is.
func list(name, called string) c.DocRule {
	return c.DocRule{
		Format: "json",
		Match:  c.DocMatch{Dirs: []string{".openzeppelin"}, Exts: []string{".json"}},
		Deployed: &c.DeployedRule{ChainPath: &c.ChainPath{Prefix: "unknown-", Names: names}, List: []string{name}, Names: true, Listed: called,
			Transaction: []string{"txHash"}, Address: []string{"address"}},
		Source: "github.com/OpenZeppelin/openzeppelin-upgrades packages/core/src/manifest.ts (ManifestData, Manifest), " +
			"provider.ts (networkNames), deployment.ts (Deployment)",
	}
}

// Package is the ozupgrades catalogue package.
var Package = &c.Package{ID: 210, Name: "ozupgrades", Docs: []c.DocRule{list("proxies", "kind"), list("impls", ""), list("admin", "")}}
