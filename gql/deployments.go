package gql

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// deployments answers which contracts the repository's records say were put on a chain (query.Reader Deployments). Like
// programs it is read from stored rows that are no nodes: the list is no answer of the session.
func (e *Engine) deployments(ctx context.Context, a map[string]any) (any, error) {
	ds, err := e.rn.rd.Deployments(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the records of deployments: %w", err)
	}
	chain, contract, outcomes := strArg(a, "chain"), strArg(a, "contract"), listArg(a, "outcome")
	if len(outcomes) == 0 {
		outcomes = []string{query.DeploymentSucceeded, query.DeploymentStated}
	}
	rows, leftOut, unknown := []query.Deployment{}, 0, 0
	for _, d := range ds.Rows {
		if chain != "" && d.Chain == "" && (contract == "" || d.Contract == contract || strings.EqualFold(d.Address, contract)) {
			unknown++
		}
		switch {
		case chain != "" && d.Chain != chain, contract != "" && d.Contract != contract && !strings.EqualFold(d.Address, contract):
		case slices.Contains(outcomes, d.Outcome):
			rows = append(rows, d)
		default:
			leftOut++
		}
	}
	gaps := e.recordGaps(ds)
	on := "a chain"
	if chain != "" {
		on = "chain " + chain
	}
	if unknown > 0 {
		gaps = append(gaps, e.startGaps([]query.StartGap{{Reason: "OutsideCode",
			Read: fmt.Sprintf("the chain of %d contracts that are not in this list: the file that says it is not beside their records; ask without chain to see them", unknown)}})...)
	}
	gaps = append(gaps, e.startGaps([]query.StartGap{{Reason: "OutsideCode",
		Read: "what " + on + " holds beside these, and what changed on it since each record was written: ask the chain"}})...)
	o := newObj("DeploymentList")
	o.vals["total"], o.vals["complete"], o.vals["leftOut"], o.vals["gaps"] = len(rows), false, leftOut, gaps
	o.lazy["rows"] = func(_ context.Context, c call) (any, error) { return pageRows(c.args, rows, e.deploymentRow) }
	return o, nil
}

// recordGaps are what of the repository's records is not in ds.
func (e *Engine) recordGaps(ds *query.Deployments) []*obj {
	gaps := append(absentConfig(ds.Absent), outOfScope(ds.OutOfScope, "")...)
	if ds.NotRecorded {
		gaps = append(gaps, notRecorded("the generation does not record the deployments its files state"))
	}
	return append(gaps, e.startGaps(ds.Unread)...)
}

func (e *Engine) deploymentRow(d query.Deployment) *obj {
	o := newObj("Deployment")
	o.vals["basis"], o.vals["chain"], o.vals["contract"], o.vals["address"], o.vals["outcome"] = "Recorded", nilIfEmpty(d.Chain), nilIfEmpty(d.Contract), d.Address, d.Outcome
	o.vals["sender"], o.vals["transaction"], o.vals["commit"] = nilIfEmpty(d.Sender), nilIfEmpty(d.Transaction), nilIfEmpty(d.Commit)
	o.vals["listed"] = nilIfEmpty(d.Listed)
	o.vals["savedAt"], o.vals["script"] = nilIfZero(d.SavedAt), nilIfEmpty(d.Script)
	o.vals["scripts"], o.vals["places"], o.vals["gaps"] = orEmpty(d.Scripts), d.Places, e.startGaps(d.Gaps)
	args, changes := []*obj{}, []*obj{}
	for _, a := range d.Arguments {
		x := newObj("DeployedArgument")
		x.vals["value"], x.vals["name"], x.vals["type"] = withoutAddressKeys(a.Value), nilIfEmpty(a.Name), nilIfEmpty(a.Type)
		args = append(args, x)
	}
	for _, c := range d.Changes {
		x := newObj("DeployedChange")
		x.vals["change"], x.vals["value"], x.vals["role"], x.vals["transaction"] = c.Change, nilIfEmpty(c.Value), nilIfEmpty(c.Role), c.Transaction
		x.vals["savedAt"], x.vals["places"] = nilIfZero(c.SavedAt), c.Places
		changes = append(changes, x)
	}
	o.vals["arguments"], o.vals["changes"], o.vals["declaration"] = args, changes, nil
	if d.Declaration != nil {
		o.vals["declaration"] = e.typeRow(d.Declaration, nil)
	}
	o.vals["candidates"], o.vals["sourceOf"] = shownRows(d.Candidates, e.typeRow), d.SourceOf
	return o
}

// shownRows are the rows of the declarations an answer holds; row asks the reader nothing before a field of it is read.
func shownRows(ns []query.Node, row rowFunc) []*obj {
	out := []*obj{}
	for i := range ns {
		out = append(out, row(&ns[i], nil))
	}
	return out
}

// nilIfZero is t in RFC 3339, null for the zero time.
func nilIfZero(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Format(time.RFC3339)
}
