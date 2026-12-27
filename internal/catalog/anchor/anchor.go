// Package anchor is the catalogue of the Anchor framework's workspace manifest (format toml): at which address each
// program of the workspace is on which cluster.
package anchor

import c "github.com/corbulo-ai/scrinia/internal/catalog"

// Package is the anchor catalogue package.
var Package = &c.Package{ID: 215, Name: "anchor", Docs: []c.DocRule{{
	Format: "toml",
	Match:  c.DocMatch{Names: []string{"Anchor.toml"}},
	Deployed: &c.DeployedRule{Address: []string{"address"}, Clusters: &c.DeployedClusters{
		List: []string{"programs"}, Space: "solana",
		Names: map[string]string{"localnet": "localnet", "l": "localnet", "devnet": "devnet", "d": "devnet", "testnet": "testnet", "t": "testnet", "mainnet": "mainnet", "m": "mainnet"},
	}},
	Source: "anchor-lang.com/docs/references/anchor-toml ([programs.<cluster>]); each form was tried with anchor 0.31.1 keys list, which reads the file",
}}}
