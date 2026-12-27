package gql

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// programAddresses answers at which address each program is expected on which cluster and which one its code declares
// (query.Reader ProgramAddresses). Like deployments it is read from stored rows that are no nodes.
func (e *Engine) programAddresses(ctx context.Context, a map[string]any) (any, error) {
	ps, err := e.rn.rd.ProgramAddresses(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the addresses of programs: %w", err)
	}
	cluster, program := strArg(a, "cluster"), strArg(a, "program")
	rows := []query.ProgramAddress{}
	for _, p := range ps.Rows {
		if program != "" && p.Program != program {
			continue
		}
		if cluster != "" {
			p.Listed = slices.DeleteFunc(slices.Clone(p.Listed), func(l query.ListedAddress) bool { return l.Cluster != cluster })
			if len(p.Listed) == 0 {
				continue
			}
		}
		rows = append(rows, p)
	}
	gaps := absentConfig(ps.Absent)
	if ps.NotRecorded {
		gaps = append(gaps, notRecorded("the generation does not record the addresses programs declare"))
	}
	gaps = append(gaps, e.startGaps(ps.Unread)...)
	o := newObj("ProgramAddressList")
	o.vals["total"], o.vals["complete"], o.vals["gaps"] = len(rows), false, gaps
	o.lazy["rows"] = func(_ context.Context, c call) (any, error) { return pageRows(c.args, rows, e.programAddressRow) }
	return o, nil
}

func (e *Engine) programAddressRow(p query.ProgramAddress) *obj {
	o := newObj("ProgramAddress")
	o.vals["program"], o.vals["package"], o.vals["gaps"] = p.Program, nilIfEmpty(p.Package), e.startGaps(p.Gaps)
	build := query.OverflowBuild{Open: "NotKnown"}
	if p.Build != nil {
		build = *p.Build
	}
	b := overflowBuildRow(build)
	o.vals["checks"], o.vals["decidedBy"], o.vals["isDefault"] = b.vals["checks"], b.vals["place"], b.vals["isDefault"]
	o.vals["deployKey"] = nil
	if k := p.Key; k != nil {
		x := newObj("DeployKey")
		x.vals["file"], x.vals["inRepository"], x.vals["gap"] = k.File, k.Held, e.startGaps([]query.StartGap{k.Gap})[0]
		o.vals["deployKey"] = x
	}
	declared, listed := []*obj{}, []*obj{}
	for _, d := range p.Declared {
		x := newObj("OwnAddress")
		x.vals["address"], x.vals["when"], x.vals["place"], x.vals["read"] = nilIfEmpty(d.Address), nilIfEmpty(d.When), d.Place, nilIfEmpty(e.withoutKeys(d.Read))
		x.vals["inDefaultBuild"] = d.InDefault
		declared = append(declared, x)
	}
	for _, l := range p.Listed {
		x := newObj("ListedAddress")
		x.vals["cluster"], x.vals["address"], x.vals["place"], x.vals["agrees"] = l.Cluster, l.Address, l.Place, l.Agrees
		x.vals["when"], x.vals["read"] = nilIfEmpty(l.When), nilIfEmpty(e.withoutKeys(l.Read))
		x.vals["inDefaultBuild"] = nilIfEmpty(l.InDefault)
		listed = append(listed, x)
	}
	o.vals["declared"], o.vals["listed"] = declared, listed
	return o
}
