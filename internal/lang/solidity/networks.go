package solidity

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/localchain"
	"github.com/corbulo-ai/scrinia/internal/localchain/published"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The networks a project's configuration names: the address of each without what may be a key, its number, and
// whose the accounts are that it signs with. No key is stored: of accounts one word is (localchain.WordPublished …).

// networkSetting is a row of model.ManagerSettings: a setting of a network, its value and the line stating it, 0 for the tool's
// default.
type networkSetting struct {
	name, value string
	line        uint32
}

// hardhatNetworks are the settings configuration c of hardhat states of its networks, and the defaults of the one named localhost
// (2.26.3 config-resolution.ts, resolveNetworksConfig; 3.0.6 network-manager/hook-handlers/config.ts). What the file computes has no row.
func hardhatNetworks(c literal) (out []networkSetting) {
	if c.kind != litObject {
		return nil
	}
	if v, ok := c.field("defaultNetwork"); !ok {
		out = append(out, networkSetting{name: "defaultNetwork", value: "hardhat"})
	} else if v.kind == litText {
		out = append(out, networkSetting{"defaultNetwork", v.text, v.line})
	}
	all, stated := c.field("networks")
	if !stated {
		all = literal{kind: litObject}
	}
	if all.kind != litObject {
		return out
	}
	names := make([]string, 0, len(all.fields)+2)
	for n := range all.fields {
		names = append(names, n)
	}
	for _, n := range []string{"hardhat", "localhost"} {
		if _, is := all.fields[n]; !is && !all.rest {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	for _, n := range names {
		x, is := all.fields[n]
		if !is {
			x = literal{kind: litObject}
		}
		if x.kind != litObject {
			continue
		}
		row := func(of, value string, line uint32) {
			if value != "" {
				out = append(out, networkSetting{"networks." + n + of, value, line})
			}
		}
		within := n == "hardhat" // the one it runs itself
		switch v, ok := x.field("url"); {
		case ok && v.kind == litText:
			address, _ := localchain.Address(v.text)
			row(localchain.NetworkAddress, address, v.line)
		case !ok && n == "localhost":
			row(localchain.NetworkAddress, "http://127.0.0.1:8545", 0)
		}
		switch v, ok := x.field("chainId"); {
		case ok && v.kind == litNumber:
			row(localchain.NetworkNumber, strconv.FormatInt(v.number, 10), v.line)
		case !ok && within:
			row(localchain.NetworkNumber, "31337", 0)
		}
		if v, ok := x.field("forking"); ok && within {
			if on, set := v.field("enabled"); !set || on.kind != litBool || on.yes {
				at, _ := v.field("url")
				address, _ := localchain.Address(at.text)
				out = append(out, networkSetting{"networks." + n + localchain.NetworkFork, address, v.line})
			}
		}
		switch v, ok := x.field("accounts"); {
		case ok:
			row(localchain.NetworkAccounts, accountsWord(v), v.line)
		case within:
			row(localchain.NetworkAccounts, localchain.WordPublished, 0)
		default:
			row(localchain.NetworkAccounts, localchain.WordNode, 0)
		}
	}
	return out
}

// accountsWord says whose the accounts v are, as hardhat takes them: a list of keys, one of keys with what each owns, a phrase, or
// the word remote; "" where the file does not state all of it.
func accountsWord(v literal) string {
	switch v.kind {
	case litText:
		if v.text == "remote" {
			return localchain.WordNode
		}
	case litObject:
		phrase, ok := v.field("mnemonic")
		at, moved := v.field("path")
		password, with := v.field("passphrase")
		if v.rest || !ok || phrase.kind != litText {
			return ""
		}
		if !published.Known(phrase.text) {
			return localchain.WordRepository
		}
		if first, later := v.field("initialIndex"); later && (first.kind != litNumber || first.number != 0) || moved && (at.kind != litText || strings.TrimSuffix(at.text, "/")+"/" != published.Path) ||
			with && (password.kind != litText || password.text != "") {
			return "" // other accounts of the phrase
		}
		return localchain.WordPublished
	case litList:
		known := 0
		for _, k := range v.list {
			if k.kind == litObject && !k.rest {
				k = k.fields["privateKey"]
			}
			if k.kind != litText {
				return ""
			}
			if published.Known(k.text) {
				known++
			}
		}
		switch {
		case len(v.list) == 0:
			return ""
		case known == len(v.list):
			return localchain.WordPublished
		case known > 0:
			return localchain.WordMixed
		}
		return localchain.WordRepository
	}
	return ""
}

// foundryNetworks are the chains foundry.toml names, and the one its default profile has a call talk to that names none; the row of no
// name says that the file was read, so that a chain it does not name is known to be none of its own (foundry 1.1.0 crates/config).
func foundryNetworks(f *foundryFile) []networkSetting {
	out := []networkSetting{{}}
	endpoints, _ := f.Endpoints.(map[string]any)
	put := func(name string, value any) {
		if table, is := value.(map[string]any); is {
			value = table["endpoint"]
			if value == nil {
				value = table["url"]
			}
		}
		text, _ := value.(string)
		address, ok := localchain.Address(text)
		if _, named := endpoints[text]; !ok && named && name == "eth_rpc_url" {
			address = text
		}
		out = append(out, networkSetting{name: name, value: address})
	}
	if p := f.Profile["default"]; p.RPC != nil {
		put("eth_rpc_url", p.RPC)
	}
	names := make([]string, 0, len(endpoints))
	for n := range endpoints {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		put("rpc_endpoints."+n+localchain.NetworkAddress, endpoints[n])
	}
	return out
}

// networkRows writes the settings of file: one whose value the file computes, or holds in a form that is none, is stated without it.
func networkRows(f *model.ModuleFacts, str func(string) model.StrIx, file string, settings []networkSetting) {
	s := &f.Settings
	for _, n := range settings {
		value := model.NoStr
		if n.value != "" {
			value = str(n.value)
		}
		s.File, s.Name = append(s.File, str(file)), append(s.Name, str(n.name))
		s.Value, s.Line = append(s.Value, value), append(s.Line, n.line)
	}
}
