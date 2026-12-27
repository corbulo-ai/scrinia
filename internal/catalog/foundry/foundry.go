// Package foundry is the catalogue of the records foundry's forge script keeps of the transactions it sent (format
// json): the contracts a run made, where, with which arguments, and what their first events say of
// their owner, their roles and the code a proxy runs.
package foundry

import c "github.com/corbulo-ai/scrinia/internal/catalog"

// Package is the foundry catalogue package.
var Package = &c.Package{ID: 209, Name: "foundry", Docs: []c.DocRule{{
	Format: "json",
	Match:  c.DocMatch{Dirs: []string{"broadcast"}, Exts: []string{".json"}},
	Items:  []string{"deployments"}, // a run on several chains: one record per chain
	Deployed: &c.DeployedRule{
		Chain: []string{"chain"}, Commit: []string{"commit"}, Time: []string{"timestamp"},
		Script: "broadcast", Several: "multi",
		List: []string{"transactions"}, Kind: "transactionType", Creates: []string{"CREATE", "CREATE2"},
		Transaction: []string{"hash"}, Sender: []string{"transaction", "from"}, Address: []string{"contractAddress"},
		Contract: []string{"contractName"}, Arguments: []string{"arguments"},
		Inner: []string{"additionalContracts"}, InnerAddress: []string{"address"}, InnerContract: []string{"contractName"},
		Receipts: []string{"receipts"}, ReceiptOf: []string{"transactionHash"}, Status: []string{"status"}, Reverted: []string{"reverted"},
		Logs: []string{"logs"}, LogAccount: "address", LogIndex: "logIndex", LogTopics: "topics", LogData: "data",
		Events: c.AccountEvents(),
	},
	Source: "github.com/foundry-rs/foundry@v1.11.0 crates/script-sequence/src/sequence.rs (ScriptSequence, get_paths, save) and " +
		"transaction.rs (TransactionWithMetadata, AdditionalContract), crates/script/src/transaction.rs (set_create), " +
		"crates/script/src/multi_sequence.rs; EIP-658 (a receipt's status), EIP-173 (OwnershipTransferred), EIP-1967 " +
		"(Upgraded, AdminChanged), OpenZeppelin Contracts access/IAccessControl.sol (RoleGranted, RoleRevoked)",
}}}
