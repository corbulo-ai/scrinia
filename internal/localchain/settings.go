package localchain

// The settings a configuration states of a network it names (model.ManagerSettings): what its tool names networks by
// (catalog.ChainForm.Named), the name and one of these. An address has no more than its scheme, host and port, or is the variable that
// holds it; of the accounts one of the words below is stored.
const (
	NetworkAddress  = ".url"
	NetworkNumber   = ".chainId"
	NetworkAccounts = ".accounts"
	NetworkFork     = ".forking" // the address of the chain whose state it copies
)

// What is stored of the accounts a configuration gives a network: not one key is.
const (
	WordPublished  = "published"  // each is of the published phrase
	WordMixed      = "mixed"      // some are
	WordRepository = "repository" // each is written in the file, and none is published
	WordNode       = "node"       // it gives none: the chain signs with its own
)
