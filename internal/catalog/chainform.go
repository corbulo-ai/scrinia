package catalog

import (
	"path"
	"slices"
	"strings"
)

// ChainForm is how a tool is told the chain it opens or talks to, and the keys it signs with. A rule of
// nothing else is of a tool that runs nothing of the repository, but for the file of Config.
type ChainForm struct {
	Serves bool   // it opens a chain; else it talks to the one of Network
	Reads  bool   // it sends nothing, whatever its words are
	Within bool   // where nothing names a chain it runs one of its own, for as long as the call takes
	Else   string // the address it talks to where nothing names one, "" for none
	Only   string // the flag without which it is no such tool

	Host, Port, Number       string // what it serves at, and the number, where nothing says otherwise; "" for a number no source says
	Hosts, Ports, Numbers    []string
	HostEnv                  string // the variable that names the host
	HTTP                     string // the flag without which it answers at no address
	Forks, Blocks            []string
	Copied                   bool     // a copy has the number of the chain copied
	Genesis                  []string // the flags naming a file that may state the number, and the accounts
	Published                bool     // it starts with the accounts of the published phrase
	PublishedBy              []string // the flags with which it does, or with accounts as widely known
	Phrases, Random          []string // the flags that give it other accounts: the phrase itself, or one made at the start
	Keys, Kept, Asks, Unlock []string // of a tool that signs: the flags giving a key or a phrase, saying where one is kept, asking a person for it, and having the chain sign
	Stores                   []string // of Kept, those that name a file by its path
	Values, Alone            []string // its other flags: those that take a value, and those that do not

	Config *TestForm // the configuration it loads, which is code, and states the networks its names stand for (localchain.NetworkAddress …)
	Files  []string  // the files in the directory it runs in, or above it, that state what its names stand for (as Config)
	Chosen string    // the setting that names the network where no flag does
	Named  string    // what a setting of a name starts with: "networks." of networks.main.url
	Itself string    // the name of the network it runs within itself
}

// ChainCall is a call of a tool that opens a chain or talks to one: what its flags say.
type ChainCall struct {
	Tool string // as written
	Rule *CommandRule
	// Open says that a word of the call may be a flag that is not read: what no flag seen says is then not known.
	Open  bool
	given map[string]CommandWord
}

// Of is the value of the one of flags that is given.
func (c *ChainCall) Of(flags []string) (w CommandWord, is bool) {
	for _, f := range flags {
		if w, is = c.given[f]; is {
			return w, true
		}
	}
	return w, false
}

// Alone reports a rule that says of its tool only which chain it opens or talks to: it runs nothing else of the repository.
func (c *ChainCall) Alone() bool { return !c.Rule.runs() }

// takes reports a flag of rule r that has a value.
func (f *ChainForm) takes(r *CommandRule, name string) bool {
	for _, names := range [][]string{f.Hosts, f.Ports, f.Numbers, f.Forks, f.Blocks, f.Genesis, f.Phrases, f.Keys, f.Kept, f.Values, r.Values, r.Also} {
		if slices.Contains(names, name) {
			return true
		}
	}
	return r.Network != nil && slices.Contains(r.Network.Flags, name) || f.Config != nil && name == f.Config.ConfigFlag ||
		r.Contracts != nil && (slices.Contains(r.Contracts.Name, name) || slices.Contains(r.Contracts.Function, name))
}

// alone reports one that has none.
func (f *ChainForm) alone(r *CommandRule, name string) bool {
	return slices.Contains(f.Alone, name) || slices.Contains(r.Alone, name) || slices.Contains(f.PublishedBy, name) || slices.Contains(f.Random, name) ||
		slices.Contains(f.Asks, name) || slices.Contains(f.Unlock, name) || name == f.HTTP || name == f.Only || r.Contracts.says(name)
}

// ReadChain reads words as a call of a tool that opens a chain or talks to one, by the first of rules that is of it. ok is false
// where none is.
func ReadChain(rules []CommandRule, words []CommandWord) (c ChainCall, ok bool) {
	for i := range rules {
		r := &rules[i]
		if r.Chain == nil || len(words) < len(r.Words) || slices.ContainsFunc(words[:len(r.Words)], func(w CommandWord) bool { return !w.Exact }) ||
			path.Base(words[0].Text) != r.Words[0] || !slices.EqualFunc(r.Words[1:], words[1:len(r.Words)], func(a string, w CommandWord) bool { return a == w.Text }) {
			continue
		}
		c = ChainCall{Tool: words[0].Text, Rule: r, given: map[string]CommandWord{}}
		task := c.read(words[len(r.Words):])
		if _, is := c.given[r.Chain.Only]; r.Chain.Only != "" && !is || r.Task != "" && task != r.Task {
			continue
		}
		return c, true
	}
	return ChainCall{}, false
}

// read reads the words after the rule's own; task is the first that is no flag and no value of one.
func (c *ChainCall) read(words []CommandWord) (task string) {
	f, r := c.Rule.Chain, c.Rule
	for len(words) > 0 {
		w := words[0]
		words = words[1:]
		name, value, joined := strings.Cut(w.Text, "=")
		switch {
		case w.Text == "" || w.Text[0] != '-':
			if !w.Exact && !filesOnly(w.Text) {
				c.Open = true
			} else if task == "" {
				task = w.Text
			}
		case f.takes(r, name) && joined:
			c.given[name] = CommandWord{Text: value, Exact: w.Exact, One: w.One}
		case f.takes(r, name) && len(words) > 0:
			c.given[name] = words[0]
			words = words[1:]
		case f.alone(r, name) && w.Exact:
			c.given[name] = CommandWord{Text: value, Exact: true}
		default:
			c.Open = true
		}
	}
	return task
}

// filesOnly reports a word that is not exact and yet is no flag: the names of files the shell puts for it (test/*.ts) all begin as it does, and
// a name with a space stays one word.
func filesOnly(text string) bool {
	return !strings.ContainsAny(text, "$`{") && !strings.ContainsAny(text[:min(1, len(text))], "*?[~") && strings.ContainsAny(text, "*?[")
}

// Sends is whether the transactions of the call are sent; known is false where a word that is not read may say it.
func (c *ChainCall) Sends() (sends, known bool) {
	r := c.Rule
	switch {
	case r.Chain.Reads || r.Tests && (r.Network == nil || !r.Network.Sends):
		return false, true
	case r.Contracts == nil:
		return true, true
	}
	if _, resumes := c.Of(r.Contracts.Resumes); resumes {
		return true, true
	}
	_, sends = c.Of(r.Contracts.Sends)
	_, holds := c.Of(r.Contracts.Holds)
	return sends && !holds, !c.Open
}

// NodeCall is a call of a program that runs a node of a Cosmos chain (cosmos-sdk server/start.go, x/genutil/client/cli/init.go): X init
// --chain-id makes a chain in the directory --home names, X start opens the one there.
type NodeCall struct {
	Program               string
	Opens                 bool
	Home, Number, Address CommandWord // of no text where the command does not say it
}

// ReadNode reads words as such a call. The program is any: what it is called says nothing.
func ReadNode(words []CommandWord) (call NodeCall, ok bool) {
	if len(words) < 2 || !words[0].Exact || !words[1].Exact {
		return call, false
	}
	call = NodeCall{Program: path.Base(words[0].Text), Opens: words[1].Text == "start"}
	to := map[string]*CommandWord{"--home": &call.Home, "--chain-id": &call.Number, "--json-rpc.address": &call.Address}
	for i, w := range words[2:] {
		name, value, joined := strings.Cut(w.Text, "=")
		at := to[name]
		switch {
		case at == nil:
		case joined:
			*at = CommandWord{Text: value, Exact: w.Exact, One: true}
		case i+3 < len(words):
			*at = words[i+3]
		}
	}
	return call, call.Opens || words[1].Text == "init" && call.Number.Text != ""
}

// tends are the subcommands of a program of the Cosmos SDK that make, change or show the files of its home, and end (cosmos-sdk@v0.53.8 server/util.go,
// x/genutil/client/cli, client/keys, client/config; cosmossdk.io/tools/confix@v0.1.1/cmd).
var tends = map[string]bool{"init": true, "config": true, "genesis": true, "keys": true, "tx": true, "query": true, "gentx": true, "collect-gentxs": true,
	"add-genesis-account": true, "validate-genesis": true, "comet": true, "cometbft": true, "tendermint": true, "version": true, "status": true, "testnet": true}

// TendsHome reports words of a program that keeps a home as its nodes do (ReadNode), by which it works on the files there and serves nothing.
func TendsHome(words []CommandWord) bool {
	return len(words) > 1 && words[1].Exact && tends[words[1].Text]
}

// NamesHome reports a word of such a program that names its home, whether or not what it names is known.
func NamesHome(words []CommandWord) bool {
	return slices.ContainsFunc(words, func(w CommandWord) bool {
		name, _, _ := strings.Cut(w.Text, "=")
		return name == "--home"
	})
}
