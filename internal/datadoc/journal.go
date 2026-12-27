package datadoc

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// journal adds what the messages of a record say (catalog.DeployedJournal). A contract is made when its last message says
// so with its address; a step that ended otherwise, or did not end, made none that has an address. A step started again
// begins anew: what it made before was made all the same.
func (c *chainRecord) journal(list *lang.DataNode) error {
	d, j := c.d, c.d.Journal
	type step struct{ start, sent *lang.DataNode }
	steps := map[string]*step{}
	for _, m := range list.Members {
		kind, ok := m.Member(j.Type)
		if !ok {
			return fmt.Errorf("the message at byte %d does not say what it is", m.Site.Start)
		}
		of := ""
		if id, ok := m.Member(j.ID); ok {
			of = id.Text
		}
		switch kind.Text {
		case j.Start:
			steps[of] = &step{start: m}
		case j.Sent:
			if s := steps[of]; s != nil {
				s.sent = m
			}
			if status, ok := scalarAt(m, d.Status); ok && status.Text == j.Success {
				hash, ok := scalarAt(m, d.Transaction)
				if !ok {
					return fmt.Errorf("the receipt at byte %d names no transaction", m.Site.Start)
				}
				if err := c.events(m, strings.ToLower(hash.Text)); err != nil {
					return err
				}
			}
		case j.Done:
			s := steps[of]
			if result, ok := scalarAt(m, j.Result); !ok || result.Text != j.Success || s == nil {
				continue
			}
			if err := c.finished(s.start, s.sent, m); err != nil {
				return err
			}
			delete(steps, of)
		}
	}
	return nil
}

// finished adds the contract that message start states, sent the receipt of (nil for none) and done says was made.
func (c *chainRecord) finished(start, sent, done *lang.DataNode) error {
	d := c.d
	at, ok := scalarAt(done, d.Address)
	if !ok || !isAddress(at.Text) {
		return fmt.Errorf("the contract made at byte %d states no address", done.Site.Start)
	}
	name := ""
	if v, ok := scalarAt(start, d.Contract); ok {
		name = v.Text
	}
	s := c.a.b.Scope(model.DataScopeDeployed, c.scope, name, 0, start.Site)
	c.account(s, model.KeyDeployedAddress, at.Text, "", at.Text, at.Site)
	c.stated(s, model.KeyDeployedSender, start, d.Sender)
	said, where := noReceipt, done.Site
	if sent != nil {
		c.stated(s, model.KeyDeployedTransaction, sent, d.Transaction)
		if status, ok := scalarAt(sent, d.Status); ok {
			switch where = status.Site; status.Text {
			case d.Journal.Success:
				said = carriedOut
			case d.Journal.Failure:
				said = reverted
			}
		}
	}
	c.add(s, model.KeyDeployedOutcome, "status", said, where)
	if args, ok := memberAt(start, d.Arguments); ok {
		for i, v := range args.Members {
			c.add(s, model.KeyDeployedArgument, strconv.Itoa(i), argumentText(v), v.Site)
		}
	}
	return nil
}

// argumentText is an argument written as JSON in the form of every argument stored (model.KeyDeployedArgument): a list in
// brackets, a struct's members in parentheses, a number past JSON's own ({"_kind": "bigint", "value": "…"},
// ignition-core serialize-replacer.ts) as its digits.
func argumentText(n *lang.DataNode) string {
	if n.Kind != lang.DataMap && n.Kind != lang.DataList {
		return n.Text
	}
	if k, ok := n.Member("_kind"); ok && k.Text == "bigint" {
		if v, ok := n.Member("value"); ok {
			return v.Text
		}
	}
	parts := make([]string, len(n.Members))
	for i, m := range n.Members {
		parts[i] = argumentText(m)
	}
	if n.Kind == lang.DataList {
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return "(" + strings.Join(parts, ", ") + ")"
}
