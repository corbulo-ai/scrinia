// Package hardhatdeploy is the catalogue of the records hardhat-deploy keeps of the contracts it deployed (format json): deployments/<network>/<name>.json, the chain's id beside them in .chainId. The name is the deployment's, not
// the contract's. The file also holds the contract's ABI, so the language that declares it reads the file (lang.Records).
package hardhatdeploy

import c "github.com/corbulo-ai/scrinia/internal/catalog"

// Package is the hardhatdeploy catalogue package.
var Package = &c.Package{ID: 212, Name: "hardhatdeploy", Docs: []c.DocRule{{
	Format: "json",
	Match:  c.DocMatch{Dirs: []string{"deployments"}, Exts: []string{".json"}},
	Deployed: &c.DeployedRule{
		ChainFile: ".chainId", FileNames: true, Address: []string{"address"}, MadeAt: []string{"receipt", "contractAddress"},
		Transaction: []string{"receipt", "transactionHash"}, Sender: []string{"receipt", "from"}, Status: []string{"receipt", "status"},
		Arguments: []string{"args"},
		Logs:      []string{"receipt", "logs"}, LogAccount: "address", LogIndex: "logIndex", LogTopics: "topics", LogData: "data",
		Events: c.AccountEvents(),
	},
	Source: "github.com/wighawag/hardhat-deploy@v0.12.4 src/DeploymentsManager.ts (saveDeployment), types.ts (Deployment, Receipt)",
}}}
