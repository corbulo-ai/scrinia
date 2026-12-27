package link

import (
	"net/netip"
	"net/url"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/localchain"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// startPort is a port of a container that the machine reaches it by: published is the machine's, target the container's.
type startPort struct{ published, target startWord }

// startPorts are the ports a scope states, by the item of the list stating each, in order.
type startPorts struct {
	items []string
	by    map[string]*startPort
}

// add adds the word at key, below an item of the list (ports[0].target), or the item itself (ports[0]): one line,
// address:published:target/protocol, or a target alone, which is published at a port the tool picks.
func (m *startPorts) add(key string, w startWord) {
	item, member := key, ""
	if i := strings.LastIndexByte(key, ']'); i >= 0 {
		item, member = key[:i+1], strings.TrimPrefix(key[i+1:], ".")
	}
	if m.by == nil {
		m.by = map[string]*startPort{}
	}
	x := m.by[item]
	if x == nil {
		x = &startPort{}
		m.by[item], m.items = x, append(m.items, item)
	}
	switch member {
	case "":
		text, _, _ := strings.Cut(w.text, "/")
		x.target = startWord{text: text, exact: w.exact, at: w.at}
		if i := strings.LastIndexByte(text, ':'); i >= 0 {
			x.target.text, x.published = text[i+1:], startWord{text: text[:i], exact: w.exact, at: w.at}
			if j := strings.LastIndexByte(x.published.text, ':'); j >= 0 && !strings.ContainsRune(x.published.text[j:], '}') { // not the one of ${PORT:-1}
				x.published.text = x.published.text[j+1:]
			}
		}
	case "target":
		x.target = w
	case "published":
		x.published = w
	}
}

// publishes adds to the chains open to what follows c, one the program of a container opens that runs beside it: at the ports of the machine
// that ports say lead to its own, with inside for a container on the machine's own network. value gives a port's text its variables' values,
// keptIn the file that sets a variable to a value the index does not hold.
func (r *scripter) publishes(c *startChain, ports *startPorts, inside bool, value func(string) (string, bool), keptIn func(name string) string) {
	if c.does != model.ChainDoesServes {
		return
	}
	open := func(address, kept string) {
		r.served = append(r.served, &startChain{at: c.at, does: c.does, address: address, number: c.number, gaps: c.gaps, inside: c, kept: kept})
	}
	u, err := url.Parse(c.address)
	switch {
	case inside:
		open(c.address, "")
		return
	case c.address == "" || err != nil:
		if len(ports.items) > 0 {
			open("", "")
		}
		return
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && ip.IsLoopback() {
		return // it answers within the container alone
	}
	for _, item := range ports.items {
		p := ports.by[item]
		to, known := value(p.target.text)
		if known && to != u.Port() || p.published.text == "" {
			continue
		}
		at, is := value(p.published.text)
		if !known || !is {
			open("", keptOf(p.target.text+" "+p.published.text, keptIn))
			continue
		}
		address, _ := localchain.Address("http://localhost:" + at)
		open(address, "")
	}
}
