package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// DeployedRule is where a tool's record of contracts put on a chain states what it states. A path is a
// member path: Chain, Commit, Time and the lists from the document's root, the others from an element of their list.
type DeployedRule struct {
	Chain, Commit, Time []string
	// ChainPath says which chain the record is of by its path, for a tool that states it there and not in the record.
	ChainPath *ChainPath `json:",omitempty"`
	// ChainFile is the file beside the record whose text is the chain's id. A record without one is of a chain not known.
	ChainFile string `json:",omitempty"`
	// Book, for a list of accounts that no tool's format states: each member of the document named by a chain's id holds,
	// at any depth, maps with the member Address. Nothing else of it is read.
	Book bool `json:",omitempty"`
	// Clusters, for a list a tool reads of the addresses its programs have on each cluster. Address is then the member of an entry
	// that is no text itself.
	Clusters *DeployedClusters `json:",omitempty"`
	// Script and Several say which script's run the record is, by its path: the directory below Script is named after
	// the script's file, and is Several for a run on more than one chain, whose own directory is named after the
	// script's file, a dash and when it ran.
	Script, Several string
	// List holds the transactions, or the contracts themselves: a list, a map's members, or one. Those whose member Kind is
	// one of Creates made a contract; with no Kind, all.
	List    []string
	Kind    string
	Creates []string
	// Listed is the member that says what the tool calls a contract of the list; Names, that the list says what its
	// contracts are, with no such member.
	Listed string `json:",omitempty"`
	Names  bool   `json:",omitempty"`
	// FileNames: the record is one contract, and its file's name is what the tool calls it.
	FileNames bool `json:",omitempty"`
	// MadeAt is where the record says which contract its transaction made. Where that is not the contract of Address, the
	// record lists a contract that another transaction made: neither its transaction, its arguments nor its receipt are
	// said of the contract.
	MadeAt []string `json:",omitempty"`
	// Journal, when set, says how a record that is a list of messages states them.
	Journal *DeployedJournal `json:",omitempty"`
	// Of a transaction. A transaction that made a contract states its Address.
	Transaction, Sender, Address, Contract, Arguments []string
	// Inner holds the contracts that the transaction's own code made, each with its InnerAddress and InnerContract.
	Inner, InnerAddress, InnerContract []string
	// Receipts holds the receipts, each with its transaction's hash and status (1 or 0, in any base); Reverted the
	// hashes of the transactions that were reverted and have none.
	Receipts, ReceiptOf, Status, Reverted []string
	// Logs holds a receipt's events, each with the account that wrote it, its index in the block, its topics and data.
	Logs                                     []string
	LogAccount, LogIndex, LogTopics, LogData string
	Events                                   []DeployedEvent
}

// DeployedClusters is a list by cluster: the members of List are named by a cluster, one of Names whatever the case of its letters,
// or the web address of a node, and their members by a program. The chain is Space, a colon and the cluster.
type DeployedClusters struct {
	List  []string
	Space string
	Names map[string]string // the cluster by each name the tool takes for it, in lower case
}

// Of is the cluster of a name, false for one the tool refuses. Of the address of a node only the host is kept: the rest may be a key.
func (c *DeployedClusters) Of(name string) (string, bool) {
	if is, ok := c.Names[strings.ToLower(name)]; ok {
		return is, true
	}
	u, err := url.Parse(name)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return "", false
	}
	return u.Scheme + "://" + u.Host, true
}

// ChainPath is the chain of a record by its path: the name of its file without the extension, which is a name of Names or
// Prefix and the chain's id.
type ChainPath struct {
	Prefix string
	Names  map[string]string // the chain's id by the name the tool gives it
}

// Of is the chain's id for a file named base; false for none.
func (c *ChainPath) Of(base string) (string, bool) {
	name := strings.TrimSuffix(base, path.Ext(base))
	if id, ok := c.Names[name]; ok {
		return id, true
	}
	id, ok := strings.CutPrefix(name, c.Prefix)
	return id, ok && id != "" && strings.Trim(id, "0123456789") == ""
}

// DeployedJournal is a record of messages, each one step of making a contract, which its member ID names: a message says
// what it is in the member Type. Start states the contract, its arguments and who sends it; Sent the receipt of a
// transaction, with its hash and status; Done, when its member Result is Success, the address of the contract made. Opens
// is the message that states the chain.
type DeployedJournal struct {
	Type, ID                 string
	Opens, Start, Sent, Done string
	Result                   []string
	Success                  string // what Result and Status say of a success
	Failure                  string // what Status says of a transaction that was reverted
}

// DeployedEvent is an event that says who may do what with the contract that wrote it, or which code it runs.
type DeployedEvent struct {
	Signature string        // the event and its parameters' types, as its topic is the hash of
	Topic     string        // that hash
	Role      model.KeyRole // what it says of the account that wrote it
	Value     int           // the position of the parameter that is the account given
	Of        int           // of a grant or a revoke, the position of the parameter that is the role
}

func (r *DeployedRule) validate() error {
	if r.Book {
		if len(r.Address) != 1 {
			return errors.New("a list of accounts names the member that is an address")
		}
		return nil
	}
	if c := r.Clusters; c != nil {
		if len(r.Address) != 1 || len(c.List) == 0 || c.Space == "" || len(c.Names) == 0 {
			return errors.New("a list by cluster names its member, the clusters and the member that is an address")
		}
		return nil
	}
	stated := 0
	for _, by := range []bool{len(r.Chain) > 0, r.ChainPath != nil, r.ChainFile != ""} {
		if by {
			stated++
		}
	}
	switch {
	case stated != 1:
		return errors.New("a record of deployed contracts states its chain, or its path or a file beside it does, one of them")
	case len(r.Address) == 0 || len(r.Transaction) == 0:
		return errors.New("a record of deployed contracts states the address of each and the transaction that made it")
	case (r.Kind == "") != (len(r.Creates) == 0):
		return errors.New("a kind of transaction is named with those that make a contract")
	}
	if j := r.Journal; j != nil && (j.Type == "" || j.ID == "" || j.Opens == "" || j.Start == "" || j.Sent == "" || j.Done == "" || len(j.Result) == 0 ||
		j.Success == "" || j.Failure == "" || len(r.Status) == 0) {
		return errors.New("a record of messages names each of them, and what says a success")
	}
	if len(r.Receipts) > 0 && (len(r.ReceiptOf) == 0 || len(r.Status) == 0) || len(r.Inner) > 0 && len(r.InnerAddress) == 0 ||
		len(r.Events) > 0 && (len(r.Receipts) == 0 && r.Journal == nil && len(r.MadeAt) == 0 || len(r.Logs) == 0 || r.LogAccount == "" || r.LogTopics == "" || r.LogData == "" || r.LogIndex == "") {
		return errors.New("a record's lists name the members read of their elements")
	}
	for _, e := range r.Events {
		if !e.Role.OfAccount() || e.Role == model.KeyDeployedAddress || len(e.Topic) != 66 {
			return fmt.Errorf("event %s: its topic, and a role an event may give an account", e.Signature)
		}
	}
	return nil
}

// AccountEvents are the events by which the standards say who owns a contract (EIP-173), who has a role of it
// (OpenZeppelin Contracts, access/IAccessControl.sol) and which code and admin a proxy has (EIP-1967).
func AccountEvents() []DeployedEvent {
	return []DeployedEvent{
		{Signature: "OwnershipTransferred(address,address)", Role: model.KeyDeployedOwner, Value: 1,
			Topic: "0x8be0079c531659141344cd1fd0a4f28419497f9722a3daafe3b4186f6b6457e0"},
		{Signature: "RoleGranted(bytes32,address,address)", Role: model.KeyDeployedGrant, Value: 1,
			Topic: "0x2f8788117e7eff1d82e926ec794901d17c78024a50270940304540a733656f0d"},
		{Signature: "RoleRevoked(bytes32,address,address)", Role: model.KeyDeployedRevoke, Value: 1,
			Topic: "0xf6391f5c32d9c69d2a47ea670b442974b53935d1edc7fd64eb21e047a839171b"},
		{Signature: "Upgraded(address)", Role: model.KeyDeployedImplementation,
			Topic: "0xbc7cd75a20ee27fd9adebab32041f755214dbc6bffa90cc0225b39da2e5c2d3b"},
		{Signature: "AdminChanged(address,address)", Role: model.KeyDeployedAdmin, Value: 1,
			Topic: "0x7e644d79422f17c01e4894b5f4f588d331ebfa28653d42ae832dc59e38c9798f"},
	}
}
