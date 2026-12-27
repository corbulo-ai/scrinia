package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenLibraryCallsName is the record name of the generation's library summaries at its calls (model.LibraryCallRecord, section
// SecGenLibraryCalls of a KindGenLibraryCalls blob), stored under its manifest address: named by the version of the
// code that computes it (code: link.LibraryCallCode).
func GenLibraryCallsName(code [32]byte) string {
	return codeName("library-calls", run.KeyOf([]byte("library-calls"), code[:]))
}

// checkLibraryCalls reports a record whose columns disagree, a child row naming no row, a site naming no summary, or
// an Absent record with rows.
func checkLibraryCalls(r *model.LibraryCallRecord, s Stored) error {
	n, sites := int(r.Head.Summaries), int(r.Head.Sites)
	if r.Head.Absent != model.ReasonInvalid {
		if n != 0 || sites != 0 || len(r.Module)+len(r.SiteUnit)+len(r.Flows.Summary)+len(r.Writes.Summary)+len(r.Callbacks.Summary)+
			len(r.Effects.Summary)+len(r.Calls.Summary)+len(r.Open.Summary)+len(r.Args.Site)+len(r.Conditions.Summary)+len(r.Values.Summary)+len(r.Entries.Unit) != 0 || s("Strings") && r.Strings.Len() != 1 {
			return corrupt("absent library-call record with rows")
		}
		return nil
	}
	q, v, en := &r.Conditions, &r.Values, &r.Entries
	f, w, c, ca, cr, e, k, o, a := &r.Flows, &r.Writes, &r.Callbacks, &r.CallbackArgs, &r.CallbackResults, &r.Effects, &r.Calls, &r.Open, &r.Args
	if s.differ(n, col{"Module", len(r.Module)}, col{"Version", len(r.Version)}, col{"Pkg", len(r.Pkg)}, col{"Recv", len(r.Recv)},
		col{"Name", len(r.Name)}, col{"LibUnit", len(r.LibUnit)}, col{"Callee", len(r.Callee)}, col{"Params", len(r.Params)},
		col{"Results", len(r.Results)}, col{"Flags", len(r.Flags)}) ||
		s.differ(sites, col{"SiteUnit", len(r.SiteUnit)}, col{"SiteCallable", len(r.SiteCallable)}, col{"SiteOp", len(r.SiteOp)},
			col{"SiteSummary", len(r.SiteSummary)}) {
		return corrupt("library-call record row columns differ")
	}
	if s.table(col{"Flows.Summary", len(f.Summary)}, col{"Flows.From", len(f.From)}, col{"Flows.To", len(f.To)}, col{"Flows.How", len(f.How)}) ||
		s.table(col{"Writes.Summary", len(w.Summary)}, col{"Writes.Below", len(w.Below)}, col{"Writes.From", len(w.From)}) ||
		s.table(col{"Callbacks.Summary", len(c.Summary)}, col{"Callbacks.Input", len(c.Input)}, col{"Callbacks.MethodPkg", len(c.MethodPkg)},
			col{"Callbacks.MethodRecv", len(c.MethodRecv)}, col{"Callbacks.MethodName", len(c.MethodName)}, col{"Callbacks.Later", len(c.Later)}) ||
		s.table(col{"CallbackArgs.Callback", len(ca.Callback)}, col{"CallbackArgs.Param", len(ca.Param)}, col{"CallbackArgs.From", len(ca.From)}) ||
		s.table(col{"CallbackResults.Callback", len(cr.Callback)}, col{"CallbackResults.To", len(cr.To)}) ||
		s.table(col{"Effects.Summary", len(e.Summary)}, col{"Effects.Label", len(e.Label)}, col{"Effects.Role", len(e.Role)},
			col{"Effects.Input", len(e.Input)}) ||
		s.table(col{"Calls.Summary", len(k.Summary)}, col{"Calls.Pkg", len(k.Pkg)}, col{"Calls.Recv", len(k.Recv)}, col{"Calls.Name", len(k.Name)},
			col{"Calls.Kind", len(k.Kind)}) ||
		s.table(col{"Open.Summary", len(o.Summary)}, col{"Open.Reason", len(o.Reason)}, col{"Open.About", len(o.About)}) ||
		s.table(col{"Conditions.Summary", len(q.Summary)}, col{"Conditions.Callback", len(q.Callback)}, col{"Conditions.Parent", len(q.Parent)},
			col{"Conditions.Kind", len(q.Kind)}, col{"Conditions.Op", len(q.Op)}, col{"Conditions.Left", len(q.Left)},
			col{"Conditions.Right", len(q.Right)}, col{"Conditions.Side", len(q.Side)}) ||
		s.table(col{"Values.Summary", len(v.Summary)}, col{"Values.Returns", len(v.Returns)}, col{"Values.Parent", len(v.Parent)},
			col{"Values.Slot", len(v.Slot)}, col{"Values.Kind", len(v.Kind)}, col{"Values.Input", len(v.Input)}, col{"Values.Pkg", len(v.Pkg)},
			col{"Values.Recv", len(v.Recv)}, col{"Values.Name", len(v.Name)}, col{"Values.Result", len(v.Result)}, col{"Values.Text", len(v.Text)}) ||
		s.table(col{"Entries.Unit", len(en.Unit)}, col{"Entries.Type", len(en.Type)}, col{"Entries.Summary", len(en.Summary)}, col{"Entries.Effect", len(en.Effect)}, col{"Entries.Reason", len(en.Reason)}) ||
		s.table(col{"Args.Site", len(a.Site)}, col{"Args.Slot", len(a.Slot)}, col{"Args.Input", len(a.Input)}) {
		return corrupt("library-call record child columns differ")
	}
	within := func(rows []uint32, bound int, what string) error {
		for _, x := range rows {
			if int(x) >= bound {
				return corrupt("library-call record names %s %d of %d", what, x, bound)
			}
		}
		return nil
	}
	for _, rows := range [][]uint32{f.Summary, w.Summary, c.Summary, e.Summary, k.Summary, o.Summary, q.Summary, v.Summary, r.SiteSummary} {
		if err := within(rows, n, "summary"); err != nil {
			return err
		}
	}
	if s("Entries.Summary") && s("Entries.Reason") {
		for i, x := range en.Summary {
			if (x == model.NoIndex) != (en.Reason[i] != model.ReasonInvalid) || x != model.NoIndex && int(x) >= n {
				return corrupt("library-call record: entry %d names summary %d of %d for reason %s", i, x, n, en.Reason[i])
			}
		}
	}
	for _, t := range [][]uint32{q.Parent, v.Parent} {
		for i, p := range t {
			if p != model.NoIndex && int(p) >= i {
				return corrupt("library-call record: part %d of a condition or value stands before its whole %d", i, p)
			}
		}
	}
	if s("Values.Summary") {
		for _, rows := range [][]uint32{q.Left, q.Right} {
			for _, x := range rows {
				if x != model.NoIndex && int(x) >= len(v.Summary) {
					return corrupt("library-call record names value %d of %d", x, len(v.Summary))
				}
			}
		}
	}
	if err := within(a.Site, sites, "site"); err != nil {
		return err
	}
	if !s("Callbacks.Summary") {
		return nil // the callbacks' count is their first column's
	}
	for _, x := range q.Callback {
		if x != model.NoIndex && int(x) >= len(c.Summary) {
			return corrupt("library-call record names callback %d of %d", x, len(c.Summary))
		}
	}
	if err := within(ca.Callback, len(c.Summary), "callback"); err != nil {
		return err
	}
	return within(cr.Callback, len(c.Summary), "callback")
}

// AbsentLibraryCalls is the record of a library-call run that failed alone, with why and what failed.
func AbsentLibraryCalls(why model.Reason, detail string) *model.LibraryCallRecord {
	r := &model.LibraryCallRecord{Head: model.LibraryCallHead{Absent: why}}
	model.NewInterner(&r.Strings).Intern(detail)
	return r
}

// LibraryCalls reads the generation's stored library summaries computed by code code; ok is false when the
// generation has none.
func (g *Generation) LibraryCalls(ctx context.Context, code [32]byte) (r *model.LibraryCallRecord, ok bool, err error) {
	return readRecord[model.LibraryCallRecord](ctx, g, GenLibraryCallsName(code), KindGenLibraryCalls, SecGenLibraryCalls, "library-call")
}

// PutLibraryCalls stores r as the generation's library summaries computed by code code; it returns the bytes.
func (g *Generation) PutLibraryCalls(ctx context.Context, code [32]byte, r *model.LibraryCallRecord) (int, error) {
	if err := checkLibraryCalls(r, everyField); err != nil {
		return 0, err
	}
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	b := NewBuilder(KindGenLibraryCalls, NewStamps(0))
	if err := b.Add(SecGenLibraryCalls, 0, 0, r); err != nil {
		return 0, err
	}
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenLibraryCallsName(code), data)
}
