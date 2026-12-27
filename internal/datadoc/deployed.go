package datadoc

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What an outcome entry says (model.KeyDeployedOutcome).
const (
	carriedOut = "1"
	reverted   = "0"
	noReceipt  = ""
)

// deployed adds what the record root states by rule r (catalog.DeployedRule): the chain with its script, commit and time,
// each contract made with its account, arguments, sender, transaction and outcome, and each event the rule names. A
// document without the rule's list is no record of it (the file of a run on several chains, whose records are its items).
func (a *applier) deployed(r *catalog.DocRule, root *lang.DataNode, scope uint32) error {
	d := r.Deployed
	if d.Book {
		return a.book(r, root, scope)
	}
	if d.Clusters != nil {
		return a.clusters(r, root, scope)
	}
	if d.ChainFile != "" && a.b.beside == nil {
		return nil // such a record is read with its directory (AddRecord); a file read alone is none of the tool's
	}
	list, ok := memberAt(root, d.List)
	if !ok {
		return nil
	}
	id, at, err := a.chainOf(d, root)
	if err != nil {
		return err
	}
	c := &chainRecord{a: a, d: d, rule: r.RuleRef(), id: id, scope: a.b.Scope(model.DataScopeChain, scope, id, 0, at)}
	if d.Journal != nil {
		return c.journal(list)
	}
	if dir, script, ok := scriptOf(d, a.b.path); ok {
		c.add(c.scope, model.KeyDeployedScript, dir, script, at)
	}
	c.stated(c.scope, model.KeyDeployedCommit, root, d.Commit)
	c.stated(c.scope, model.KeyDeployedTime, root, d.Time)
	outcomes, err := c.receipts(root)
	if err != nil {
		return err
	}
	items := list.Members
	if _, one := scalarAt(list, d.Address); one {
		items = []*lang.DataNode{list}
	}
	for _, t := range items {
		if err := c.transaction(t, outcomes); err != nil {
			return err
		}
	}
	return nil
}

// chainOf is the id of the chain the record root is of, and where it is stated; "" where the file that says it is not there.
func (a *applier) chainOf(d *catalog.DeployedRule, root *lang.DataNode) (string, model.Site, error) {
	p := a.b.path
	if d.ChainFile != "" {
		text, ok := a.b.beside(d.ChainFile)
		if text = strings.TrimSpace(text); ok && !decimal(text) {
			return "", model.Site{}, fmt.Errorf("%s beside the record is no chain id", d.ChainFile)
		}
		return text, root.Site, nil
	}
	if d.ChainPath != nil {
		id, ok := d.ChainPath.Of(path.Base(p))
		if !ok {
			return "", model.Site{}, fmt.Errorf("%s is no name the tool gives the record of a chain", path.Base(p))
		}
		return id, root.Site, nil
	}
	in := root
	if j := d.Journal; j != nil {
		for _, m := range root.Members {
			if k, ok := m.Member(j.Type); ok && k.Text == j.Opens {
				in = m
			}
		}
	}
	id, ok := scalarAt(in, d.Chain)
	if !ok || !decimal(id.Text) {
		return "", model.Site{}, fmt.Errorf("the record states no chain id at %s", strings.Join(d.Chain, "."))
	}
	return id.Text, id.Site, nil
}

// chainRecord is the record of one chain being read.
type chainRecord struct {
	a     *applier
	d     *catalog.DeployedRule
	rule  model.RuleRef
	id    string // the chain's
	scope uint32
}

func (c *chainRecord) add(scope uint32, role model.KeyRole, key, value string, at model.Site) {
	c.a.out = append(c.a.out, entry{Scope: scope, Path: key, Key: key, Role: role, Value: model.ValueLiteral, Lit: c.a.b.Lit(value), Site: at, Rule: c.rule})
}

// account adds an entry of the account of address; value is "" where the record does not say it.
func (c *chainRecord) account(scope uint32, role model.KeyRole, address, at, value string, site model.Site) {
	key := c.id + "/" + strings.ToLower(address)
	if at == "" {
		at = key
	}
	e := entry{Scope: scope, Path: at, Key: key, Role: role, Cell: model.CellAccount, Value: model.ValueLiteral, Lit: c.a.b.Lit(value), Site: site, Rule: c.rule}
	if value == "" {
		e.Value = model.ValueOpen
	}
	c.a.out = append(c.a.out, e)
}

// stated adds the scalar at path at below n, when there is one.
func (c *chainRecord) stated(scope uint32, role model.KeyRole, n *lang.DataNode, at []string) {
	if v, ok := scalarAt(n, at); ok {
		c.add(scope, role, strings.Join(at, "."), v.Text, v.Site)
	}
}

// transaction adds the contracts transaction t made.
func (c *chainRecord) transaction(t *lang.DataNode, outcomes map[string]outcome) error {
	d := c.d
	creates := d.Kind == ""
	if !creates {
		kind, ok := t.Member(d.Kind)
		if !ok || kind.Kind != lang.DataScalar {
			return fmt.Errorf("the transaction at byte %d states no %s", t.Site.Start, d.Kind)
		}
		creates = slices.Contains(d.Creates, kind.Text)
	}
	hash := ""
	if h, ok := scalarAt(t, d.Transaction); ok {
		hash = strings.ToLower(h.Text)
	}
	made := func(n *lang.DataNode, address, name []string) (scope uint32, own bool, err error) {
		at, ok := scalarAt(n, address)
		if !ok || !isAddress(at.Text) {
			return 0, false, fmt.Errorf("the contract made at byte %d states no address", n.Site.Start)
		}
		called := ""
		if v, ok := scalarAt(n, name); ok {
			called = v.Text
		}
		itself := true // the transaction recorded made it
		if len(d.MadeAt) > 0 {
			by, ok := scalarAt(n, d.MadeAt)
			itself = ok && strings.EqualFold(by.Text, at.Text)
		}
		s := c.a.b.Scope(model.DataScopeDeployed, c.scope, called, 0, n.Site)
		c.account(s, model.KeyDeployedAddress, at.Text, "", at.Text, at.Site)
		if !itself {
			return s, false, nil
		}
		c.stated(s, model.KeyDeployedTransaction, t, d.Transaction)
		c.stated(s, model.KeyDeployedSender, t, d.Sender)
		if status, ok := scalarAt(t, d.Status); ok && len(d.MadeAt) > 0 {
			said, err := statusSaid(status)
			if err != nil {
				return 0, false, err
			}
			c.add(s, model.KeyDeployedOutcome, "status", said, status.Site)
		}
		if len(d.Receipts) > 0 {
			o, ok := outcomes[hash]
			if !ok || hash == "" {
				o = outcome{noReceipt, n.Site}
			}
			c.add(s, model.KeyDeployedOutcome, "status", o.said, o.site)
		}
		return s, true, nil
	}
	if creates {
		s, own, err := made(t, d.Address, d.Contract)
		if err != nil {
			return err
		}
		if args, ok := memberAt(t, d.Arguments); ok && own && args.Kind == lang.DataList {
			for i, v := range args.Members {
				c.add(s, model.KeyDeployedArgument, strconv.Itoa(i), argumentText(v), v.Site)
			}
		}
		if d.FileNames {
			c.add(s, model.KeyDeployedListed, "deployment", strings.TrimSuffix(path.Base(c.a.b.path), path.Ext(c.a.b.path)), t.Site)
			if status, ok := scalarAt(t, d.Status); c.id != "" && ok && isNumber(status.Text, 1) {
				if err := c.events(t, hash); err != nil {
					return err
				}
			}
		}
		if d.Names || d.Listed != "" {
			called := ""
			if v, ok := scalarAt(t, []string{d.Listed}); ok {
				called = v.Text
			}
			c.add(s, model.KeyDeployedListed, strings.Join(d.List, "."), called, t.Site)
		}
	}
	if len(d.Inner) == 0 {
		return nil
	}
	if inner, ok := memberAt(t, d.Inner); ok {
		for _, n := range inner.Members {
			if _, _, err := made(n, d.InnerAddress, d.InnerContract); err != nil {
				return err
			}
		}
	}
	return nil
}

// outcome is what the record says of whether a transaction was carried out, and where.
type outcome struct {
	said string
	site model.Site
}

// receipts reads the receipts of the record: the outcome of each transaction by hash, and the events of those carried out.
func (c *chainRecord) receipts(root *lang.DataNode) (map[string]outcome, error) {
	d := c.d
	out := map[string]outcome{}
	if len(d.Reverted) > 0 {
		if list, ok := memberAt(root, d.Reverted); ok {
			for _, h := range list.Members {
				out[strings.ToLower(h.Text)] = outcome{reverted, h.Site}
			}
		}
	}
	list, ok := memberAt(root, d.Receipts)
	if len(d.Receipts) == 0 || !ok {
		return out, nil
	}
	for _, r := range list.Members {
		hash, ok := scalarAt(r, d.ReceiptOf)
		if !ok {
			return nil, fmt.Errorf("the receipt at byte %d names no transaction", r.Site.Start)
		}
		tx := strings.ToLower(hash.Text)
		status, ok := scalarAt(r, d.Status)
		if !ok {
			continue // a chain whose receipts have none: whether it was carried out is not said
		}
		said, err := statusSaid(status)
		if err != nil {
			return nil, err
		}
		out[tx] = outcome{said, status.Site}
		if said == reverted {
			continue // what it wrote was undone with it
		}
		if err := c.events(r, tx); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// statusSaid is what a receipt's status says (EIP-658: 1 carried out, 0 undone).
func statusSaid(status *lang.DataNode) (string, error) {
	switch {
	case isNumber(status.Text, 1):
		return carriedOut, nil
	case isNumber(status.Text, 0):
		return reverted, nil
	}
	return "", fmt.Errorf("the status at byte %d is neither 1 nor 0", status.Site.Start)
}

// isNumber reports whether text is the number n, in decimal or as 0x and hexadecimal digits.
func isNumber(text string, n uint64) bool {
	v, err := strconv.ParseUint(text, 0, 64)
	return err == nil && v == n
}

// clusters adds the addresses a list by cluster gives the programs (catalog.DeployedClusters). One entry the tool refuses, and it reads
// none of the file. The letters of an address keep their case, which counts.
func (a *applier) clusters(r *catalog.DocRule, root *lang.DataNode, scope uint32) error {
	k := r.Deployed.Clusters
	list, ok := memberAt(root, k.List)
	if !ok {
		return nil
	}
	if err := refused(r.Deployed, list); err != nil {
		s := a.b.Scope(model.DataScopeChain, scope, "", 0, list.Site)
		a.out = append(a.out, entry{Scope: s, Path: "record", Key: "record", Role: model.KeyDeployedUnread,
			Value: model.ValueLiteral, Lit: a.b.Lit(err.Error()), Site: list.Site, Rule: r.RuleRef()})
		return nil
	}
	named := strings.Join(k.List, ".")
	for _, cluster := range list.Members {
		name, _ := k.Of(cluster.Key)
		c := &chainRecord{a: a, d: r.Deployed, rule: r.RuleRef(), id: k.Space + ":" + name}
		c.scope = a.b.Scope(model.DataScopeChain, scope, c.id, 0, cluster.Site)
		for _, p := range cluster.Members {
			at, _ := accountOf(r.Deployed, p)
			s := a.b.Scope(model.DataScopeDeployed, c.scope, p.Key, 0, p.Site)
			key := c.id + "/" + at.Text
			a.out = append(a.out, entry{Scope: s, Path: key, Key: key, Role: model.KeyDeployedAddress, Cell: model.CellAccount,
				Value: model.ValueLiteral, Lit: a.b.Lit(at.Text), Site: at.Site, Rule: c.rule})
			c.add(s, model.KeyDeployedListed, named, p.Key, p.Site)
		}
	}
	return nil
}

// accountOf is where entry p of a list by cluster states the address: itself, or its member the rule names; false for none.
func accountOf(d *catalog.DeployedRule, p *lang.DataNode) (*lang.DataNode, bool) {
	at, ok := scalarAt(p, d.Address)
	if p.Kind == lang.DataScalar {
		at, ok = p, true
	}
	if ok {
		_, ok = lang.Account(at.Text)
	}
	return at, ok
}

// refused is why the tool reads none of a list by cluster; nil where it reads it. A name is not shown: it may hold a key.
func refused(d *catalog.DeployedRule, list *lang.DataNode) error {
	for i, cluster := range list.Members {
		if _, ok := d.Clusters.Of(cluster.Key); !ok || cluster.Kind != lang.DataMap {
			return fmt.Errorf("list %d is of no cluster the tool knows, so it reads none", i+1)
		}
		for _, p := range cluster.Members {
			if _, ok := accountOf(d, p); !ok {
				return fmt.Errorf("the entry %s of list %d states no address, so the tool reads none", p.Key, i+1)
			}
		}
	}
	return nil
}

// maxBookDepth is how deep a list of accounts may nest below a chain: a row states every name above its address, so what a
// deeper file states of itself would grow with the square of its size.
const maxBookDepth = 64

// book adds the accounts a list by chain holds (catalog.DeployedRule Book).
func (a *applier) book(r *catalog.DocRule, root *lang.DataNode, scope uint32) error {
	for _, chain := range root.Members {
		if !decimal(chain.Key) || chain.Kind != lang.DataMap {
			continue
		}
		c := &chainRecord{a: a, d: r.Deployed, rule: r.RuleRef(), id: chain.Key}
		var walk func(n *lang.DataNode, at []string, under bool) error
		walk = func(n *lang.DataNode, at []string, under bool) error {
			if len(at) > maxBookDepth {
				return fmt.Errorf("the list at byte %d nests deeper than %d", n.Site.Start, maxBookDepth)
			}
			for _, m := range n.Members {
				if m.Kind != lang.DataMap {
					continue
				}
				names := append(slices.Clone(at), m.Key)
				v, ok := scalarAt(m, r.Deployed.Address)
				ok = ok && isAddress(v.Text)
				if ok {
					if c.scope == 0 {
						c.scope = a.b.Scope(model.DataScopeChain, scope, chain.Key, 0, chain.Site)
					}
					called := m.Key
					if under {
						called = "" // a part of the contract above: its name there says which part, not which contract
					}
					s := a.b.Scope(model.DataScopeDeployed, c.scope, called, 0, m.Site)
					c.account(s, model.KeyDeployedAddress, v.Text, "", v.Text, v.Site)
					c.add(s, model.KeyDeployedListed, "address of", strings.Join(names, "."), m.Site)
				}
				if err := walk(m, names, under || ok); err != nil {
					return err
				}
			}
			return nil
		}
		if err := walk(chain, nil, false); err != nil {
			return err
		}
	}
	return nil
}

// events adds what the events of receipt r, of transaction tx, say.
func (c *chainRecord) events(r *lang.DataNode, tx string) error {
	logs, ok := memberAt(r, c.d.Logs)
	if !ok {
		return nil
	}
	for i, l := range logs.Members {
		if err := c.event(l, tx, i); err != nil {
			return fmt.Errorf("the event at byte %d: %w", l.Site.Start, err)
		}
	}
	return nil
}

// event adds what event l, the i-th of the receipt of transaction tx, says by the rule's events. Any other says nothing here.
func (c *chainRecord) event(l *lang.DataNode, tx string, i int) error {
	topics, ok := l.Member(c.d.LogTopics)
	if !ok || len(topics.Members) == 0 {
		return nil
	}
	for _, e := range c.d.Events {
		if !strings.EqualFold(topics.Members[0].Text, e.Topic) {
			continue
		}
		from, ok := l.Member(c.d.LogAccount)
		if !ok || !isAddress(from.Text) {
			return errors.New("it names no account")
		}
		at := tx + "/" + strconv.Itoa(i)
		if ix, ok := l.Member(c.d.LogIndex); ok && ix.Kind == lang.DataScalar {
			at = tx + "/" + ix.Text
		}
		if e.Role == model.KeyDeployedGrant || e.Role == model.KeyDeployedRevoke {
			at += "/" // which role: "" where the event does not say
			if of, ok := c.parameter(l, topics, e, e.Of); ok {
				at += "0x" + of
			}
		}
		value, ok := c.parameter(l, topics, e, e.Value)
		if ok && value[:24] == strings.Repeat("0", 24) {
			value = "0x" + value[24:]
		} else {
			value = "" // not known which
		}
		c.account(c.scope, e.Role, from.Text, at, value, l.Site)
	}
	return nil
}

// parameter is parameter p of event l, 32 bytes as 64 digits: a topic after the first when all are indexed, a word of the
// data when none is (Solidity documentation, "Events"; every parameter of the rules' events is one word). A contract may
// index some of them only: which ones the event does not say, so p is not known.
func (c *chainRecord) parameter(l, topics *lang.DataNode, e catalog.DeployedEvent, p int) (string, bool) {
	word := ""
	switch len(topics.Members) - 1 {
	case 1 + strings.Count(e.Signature, ","):
		word = strings.TrimPrefix(topics.Members[p+1].Text, "0x")
	case 0:
		if data, ok := l.Member(c.d.LogData); ok {
			if text := strings.TrimPrefix(data.Text, "0x"); 64*(p+1) <= len(text) {
				word = text[64*p : 64*(p+1)]
			}
		}
	}
	return strings.ToLower(word), len(word) == 64 && hexadecimal(word)
}

// scriptOf is the script whose run the record at p is: the directory of its project and its file's name.
func scriptOf(d *catalog.DeployedRule, p string) (dir, script string, ok bool) {
	segs := strings.Split(p, "/")
	for i := len(segs) - 3; i >= 0 && d.Script != ""; i-- {
		if segs[i] != d.Script {
			continue
		}
		script = segs[i+1]
		if script == d.Several {
			script = segs[i+2]
			if cut := strings.LastIndexByte(script, '-'); cut > 0 {
				script = script[:cut]
			}
		}
		return path.Join(append([]string{"."}, segs[:i]...)...), script, true
	}
	return "", "", false
}

// scalarAt is the scalar at a member path below n; false for none, and for an explicit null.
func scalarAt(n *lang.DataNode, at []string) (*lang.DataNode, bool) {
	m, ok := memberAt(n, at)
	return m, ok && len(at) > 0 && m.Kind == lang.DataScalar
}

func decimal(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

func hexadecimal(s string) bool { return s != "" && strings.Trim(s, "0123456789abcdefABCDEF") == "" }

// isAddress reports whether s is an account's address: 20 bytes in hexadecimal.
func isAddress(s string) bool {
	return len(s) == 42 && strings.HasPrefix(s, "0x") && hexadecimal(s[2:])
}
