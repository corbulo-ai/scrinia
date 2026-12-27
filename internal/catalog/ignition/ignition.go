// Package ignition is the catalogue of the journal Hardhat Ignition keeps of a deployment (format json): a
// message for each step, of which these are read: the contract a step makes with its arguments, the receipts of its
// transactions and the address it made. A contract the deployment only names (contractAt) was not made by it.
package ignition

import c "github.com/corbulo-ai/scrinia/internal/catalog"

// Package is the ignition catalogue package.
var Package = &c.Package{ID: 211, Name: "ignition", Docs: []c.DocRule{{
	Format: "json",
	Match:  c.DocMatch{Names: []string{"journal.jsonl"}, Dirs: []string{"deployments"}},
	Deployed: &c.DeployedRule{
		Chain: []string{"chainId"},
		Journal: &c.DeployedJournal{Type: "type", ID: "futureId", Opens: "DEPLOYMENT_INITIALIZE", Start: "DEPLOYMENT_EXECUTION_STATE_INITIALIZE",
			Sent: "TRANSACTION_CONFIRM", Done: "DEPLOYMENT_EXECUTION_STATE_COMPLETE", Result: []string{"result", "type"}, Success: "SUCCESS", Failure: "FAILURE"},
		Contract: []string{"contractName"}, Arguments: []string{"constructorArgs"}, Sender: []string{"from"},
		Transaction: []string{"hash"}, Status: []string{"receipt", "status"}, Address: []string{"result", "address"},
		Logs: []string{"receipt", "logs"}, LogAccount: "address", LogIndex: "logIndex", LogTopics: "topics", LogData: "data",
		Events: c.AccountEvents(),
	},
	Source: "github.com/NomicFoundation/hardhat packages/ignition-core/src/internal/execution/types/messages.ts " +
		"(JournalMessage), execution-result.ts, jsonrpc.ts (TransactionReceipt), journal/file-journal.ts",
}}}
