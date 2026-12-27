package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenValueFlowName is the record name of the generation's value flow (model.ValueFlowRecord, section SecGenValueFlow
// of a KindGenValueFlow blob), stored under its manifest address after the call layer it is numbered by: named by the
// version of the code that computes it (code, the reader's: memgraph.ValueFlowCode) and of the call-layer code, as the
// sync record is (GenSyncName).
func GenValueFlowName(code [32]byte) string {
	return codeName("value-flow", run.KeyOf([]byte("value-flow"), code[:], callLayerCode[:]))
}

// checkValueFlow reports a record whose columns disagree: per site, callee, set, member, escape and argument row one
// entry in each of its columns, every span within the rows it runs over, every set reference a set row, each set's
// members ascending and every site's callees ascending, and no string; or an Absent record, no row, empty columns and
// one string.
func checkValueFlow(r *model.ValueFlowRecord, s Stored) error {
	h := &r.Head
	if h.Absent != model.ReasonInvalid {
		if h.Sites+h.Callees+h.Sets+h.Members+h.Escapes+h.ChanEscapes+h.Args != 0 ||
			len(r.SiteFn)+len(r.SiteOp)+len(r.SiteKind)+len(r.SiteSet)+len(r.SiteCallees)+len(r.SiteWhy)+len(r.SitePerDecl)+len(r.Callee)+
				len(r.Sets)+len(r.MemberFn)+len(r.MemberOp)+len(r.EscapeFn)+len(r.EscapeWhy)+len(r.ChanEscFn)+len(r.ChanEscOp)+len(r.ChanEscWhy)+
				len(r.ArgFn)+len(r.ArgOp)+len(r.ArgCallee)+len(r.ArgPos)+len(r.ArgSet)+len(r.ArgWhy) != 0 ||
			s("Strings") && r.Strings.Len() != 1 {
			return corrupt("absent value-flow record with facts")
		}
		return nil
	}
	n := int(h.Sites)
	if s.rows("SiteFn", len(r.SiteFn), n) || s.rows("SiteOp", len(r.SiteOp), n) || s.rows("SiteKind", len(r.SiteKind), n) ||
		s.rows("SiteSet", len(r.SiteSet), n) || s.rows("SiteCallees", len(r.SiteCallees), n) || s.rows("SiteWhy", len(r.SiteWhy), n) ||
		s.rows("SitePerDecl", len(r.SitePerDecl), n) {
		return corrupt("value-flow record site columns differ")
	}
	if s.rows("Callee", len(r.Callee), int(h.Callees)) || s.rows("Sets", len(r.Sets), int(h.Sets)) ||
		s.rows("MemberFn", len(r.MemberFn), int(h.Members)) || s.rows("MemberOp", len(r.MemberOp), int(h.Members)) ||
		s.rows("EscapeFn", len(r.EscapeFn), int(h.Escapes)) || s.rows("EscapeWhy", len(r.EscapeWhy), int(h.Escapes)) {
		return corrupt("value-flow record callee, set, member or escape columns differ")
	}
	if s.rows("ChanEscFn", len(r.ChanEscFn), int(h.ChanEscapes)) || s.rows("ChanEscOp", len(r.ChanEscOp), int(h.ChanEscapes)) ||
		s.rows("ChanEscWhy", len(r.ChanEscWhy), int(h.ChanEscapes)) {
		return corrupt("value-flow record channel escape columns differ")
	}
	a := int(h.Args)
	if s.rows("ArgFn", len(r.ArgFn), a) || s.rows("ArgOp", len(r.ArgOp), a) || s.rows("ArgCallee", len(r.ArgCallee), a) ||
		s.rows("ArgPos", len(r.ArgPos), a) || s.rows("ArgSet", len(r.ArgSet), a) || s.rows("ArgWhy", len(r.ArgWhy), a) {
		return corrupt("value-flow record argument columns differ")
	}
	for i, k := range r.SiteKind {
		if k == model.ValueSiteInvalid || k > model.ValueSiteInvoked {
			return corrupt("value-flow record site %d has kind %d", i, k)
		}
	}
	for i, d := range r.SitePerDecl {
		if d > 1 || d == 1 && i < len(r.SiteKind) && r.SiteKind[i] != model.ValueSiteCall && r.SiteKind[i] != model.ValueSiteChannel {
			return corrupt("value-flow record site %d reads a per-declaration place %d", i, d)
		}
	}
	for _, refs := range [][]uint32{r.SiteSet, r.ArgSet} {
		for i, x := range refs {
			if x != model.NoIndex && x >= h.Sets {
				return corrupt("value-flow record row %d names set %d of %d", i, x, h.Sets)
			}
		}
	}
	for i, sp := range r.SiteCallees {
		if uint64(sp.Off)+uint64(sp.N) > uint64(h.Callees) {
			return corrupt("value-flow record site %d callees %d+%d past %d", i, sp.Off, sp.N, h.Callees)
		}
		if s.all("SiteCallees", "Callee") {
			for j := sp.Off + 1; j < sp.Off+sp.N; j++ {
				if r.Callee[j-1] >= r.Callee[j] {
					return corrupt("value-flow record site %d callees not ascending", i)
				}
			}
		}
	}
	for i, sp := range r.Sets {
		if uint64(sp.Off)+uint64(sp.N) > uint64(h.Members) {
			return corrupt("value-flow record set %d members %d+%d past %d", i, sp.Off, sp.N, h.Members)
		}
		if s.all("Sets", "MemberFn", "MemberOp") {
			for j := sp.Off + 1; j < sp.Off+sp.N; j++ {
				if r.MemberFn[j-1] > r.MemberFn[j] || r.MemberFn[j-1] == r.MemberFn[j] && r.MemberOp[j-1] >= r.MemberOp[j] {
					return corrupt("value-flow record set %d members not ascending", i)
				}
			}
		}
	}
	return nil
}

// AbsentValueFlow is the record of a value-flow run that failed alone, with why and what failed.
func AbsentValueFlow(why model.Reason, detail string) *model.ValueFlowRecord {
	r := &model.ValueFlowRecord{Head: model.ValueFlowHead{Absent: why}}
	model.NewInterner(&r.Strings).Intern(detail)
	return r
}

// ValueFlow reads the generation's stored value flow, computed by value-flow code code; ok is false when the
// generation has none (a generation published before the value-flow run, until a publication step makes it). An
// Absent record (Head.Absent) is returned as stored: the run failed.
func (g *Generation) ValueFlow(ctx context.Context, code [32]byte) (r *model.ValueFlowRecord, ok bool, err error) {
	return readRecord[model.ValueFlowRecord](ctx, g, GenValueFlowName(code), KindGenValueFlow, SecGenValueFlow, "value-flow")
}

// PutValueFlow stores r as the generation's value flow computed by value-flow code code; it returns the record's
// bytes.
func (g *Generation) PutValueFlow(ctx context.Context, code [32]byte, r *model.ValueFlowRecord) (int, error) {
	if err := checkValueFlow(r, everyField); err != nil {
		return 0, err
	}
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	b := NewBuilder(KindGenValueFlow, NewStamps(0))
	if err := b.Add(SecGenValueFlow, 0, 0, r); err != nil {
		return 0, err
	}
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenValueFlowName(code), data)
}
