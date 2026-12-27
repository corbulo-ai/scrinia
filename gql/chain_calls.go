package gql

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The chains of contracts that programs and commands open and talk to (query.ChainCall).

// caller is the command, or the program by its name, a call is of, and where that is stated. One script run by two commands is two calls.
type caller struct {
	text, path string
	line       uint32
}

func ofCommand(c *query.StartedCommand) caller { return caller{c.Text, c.Path, c.Line} }

// chainOf is a call, and the program or the command it is of.
type chainOf struct {
	of caller
	query.ChainCall
}

func chainsOf(of caller, calls []query.ChainCall) []chainOf {
	out := make([]chainOf, 0, len(calls))
	for _, c := range calls {
		out = append(out, chainOf{of, c})
	}
	return out
}

// chainsOfProgram are the calls of program p, and, of a step, those of its commands.
func chainsOfProgram(p *query.Program) []chainOf {
	out := chainsOf(caller{p.Name, p.Path, p.Line}, p.Chains)
	for _, c := range p.Commands {
		out = append(out, chainsOf(ofCommand(&c), c.Chains)...)
	}
	return out
}

// chainCalls answers the calls of the programs and the commands that open a chain or talk to one. A call whose fact is not known is no
// row of a question that asks for one value of it: a gap says how many such are left out.
func (e *Engine) chainCalls(ctx context.Context, a map[string]any) (any, error) {
	ps, err := e.rn.rd.Programs(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the chains the programs and commands open and talk to: %w", err)
	}
	var all []chainOf
	for _, c := range ps.Unstarted() {
		all = append(all, chainsOf(ofCommand(&c), c.Chains)...)
	}
	for i := range ps.Rows {
		all = append(all, chainsOfProgram(&ps.Rows[i])...)
	}
	in := strArg(a, "in")
	does, where, accounts := strArg(a, "does"), strArg(a, "where"), strArg(a, "accounts")
	var rows []chainOf
	open := 0
	for _, c := range all {
		if !strings.HasPrefix(c.Path, in) {
			continue
		}
		fits, unsaid := true, false
		for _, f := range []struct{ fact, asked, is string }{{"Does", does, c.Does}, {"Place", where, c.Where}, {"Accounts", accounts, c.Accounts}} {
			if f.asked == "" || f.is == f.asked {
				continue
			}
			if (f.is == "" || f.is == "Unknown") && slices.ContainsFunc(c.Gaps, func(g query.ChainGap) bool { return g.Of == f.fact }) {
				unsaid = true
				continue
			}
			fits = false
		}
		switch {
		case fits && unsaid:
			open++
		case fits:
			rows = append(rows, c)
		}
	}
	gaps := notFollowed(ps, in, ps.ImageChains, "it opens a chain or talks to one, and no list tells the commands of an image's build, nor those make runs for what they print")
	if open > 0 {
		gaps = append(gaps, buildGap("Configuration", "", fmt.Sprintf("%d more calls may be of these: what is asked for is not known of them (chainCalls without that argument)", open)))
		gaps[len(gaps)-1].vals["place"] = nil
	}
	return pagedList("ChainCallList", rows, gaps, e.chainRow), nil
}

func (e *Engine) chainRows(calls []chainOf) []*obj {
	out := []*obj{}
	for _, c := range calls {
		out = append(out, e.chainRow(c))
	}
	return out
}

func (e *Engine) chainRow(c chainOf) *obj {
	o := newObj("ChainCall")
	o.vals["of"], o.vals["ofPlace"], o.vals["place"], o.vals["does"] = e.withoutKeys(c.of.text), fmt.Sprintf("%s:%d", c.of.path, c.of.line), fmt.Sprintf("%s:%d", c.Path, c.Line), c.Does
	o.vals["address"], o.vals["chain"], o.vals["fork"], o.vals["block"] = nilIfEmpty(c.Address), nilIfEmpty(c.Chain), nilIfEmpty(c.Fork), nilIfEmpty(c.Block)
	o.vals["where"], o.vals["opened"], o.vals["accounts"] = nilIfEmpty(c.Where), nilIfEmpty(c.Opened), nilIfEmpty(c.Accounts)
	gaps := []*obj{}
	for _, g := range c.Gaps {
		x := newObj("ChainGap")
		x.vals["fact"], x.vals["reason"], x.vals["place"], x.vals["read"] = g.Of, g.Reason, g.Place, g.Read
		gaps = append(gaps, x)
	}
	o.vals["gaps"] = gaps
	return o
}
