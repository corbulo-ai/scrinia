package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenStartsName is the record name of the generation's program starts (model.StartRecord, section SecGenStarts of a
// KindGenStarts blob), stored under its manifest address: named by the version of the code that places them (code:
// link.StartCode).
func GenStartsName(code [32]byte) string {
	return codeName("starts", run.KeyOf([]byte("starts"), code[:]))
}

// checkStarts reports a record whose columns disagree, a place of no start, a row of no command, a secret handed to no use, a publish that does not say what it sends, a gap without a reason, or an Absent record
// with facts.
func checkStarts(r *model.StartRecord, s Stored) error {
	t, p, g, c, b, f := &r.Starts, &r.Places, &r.Gaps, &r.Commands, &r.Builds, &r.Features
	u, us, h := &r.Uses, &r.Handed, &r.Held
	pub, with, open := &r.Publish, &r.With, &r.Open
	ch, o := &r.Chains, &r.ChainOpen
	if r.Head.Absent != model.ReasonInvalid {
		if r.Head.Programs != 0 || len(t.Path)+len(p.Start)+len(g.Path)+len(c.Path)+len(u.In)+len(us.Use)+len(h.Path)+len(pub.In)+len(with.Publish)+len(open.Publish)+len(ch.Path)+len(o.Call)+len(r.Containers.Path)+len(r.Reads.Call)+len(r.Sets.Call)+len(r.Unread.Call)+len(r.Changes.Path)+len(r.Loads.Path)+len(r.Branches.Up)+len(r.Unsettled.Row)+len(r.Unfollowed.What)+len(r.Tests.Start)+len(r.TestDirs.Run)+len(b.Start)+len(r.Otherwise.Build)+len(f.Set) != 0 || s("Strings") && r.Strings.Len() != 1 {
			return corrupt("absent program start record with facts")
		}
		return nil
	}
	if s.table(col{"Starts.Path", len(t.Path)}, col{"Starts.Scope", len(t.Scope)}, col{"Starts.Unit", len(t.Unit)}, col{"Starts.Callable", len(t.Callable)}) ||
		s.table(col{"Places.Start", len(p.Start)}, col{"Places.Path", len(p.Path)}, col{"Places.Line", len(p.Line)}) ||
		s.table(col{"Gaps.Path", len(g.Path)}, col{"Gaps.Scope", len(g.Scope)}, col{"Gaps.Reason", len(g.Reason)}, col{"Gaps.At", len(g.At)},
			col{"Gaps.Line", len(g.Line)}, col{"Gaps.Read", len(g.Read)}) ||
		s.table(col{"Commands.Path", len(c.Path)}, col{"Commands.Line", len(c.Line)}, col{"Commands.Text", len(c.Text)},
			col{"Commands.Network", len(c.Network)}, col{"Commands.Settings", len(c.Settings)}, col{"Commands.Sends", len(c.Sends)}, col{"Commands.Scope", len(c.Scope)}, col{"Commands.In", len(c.In)}) ||
		s.table(col{"Builds.Start", len(b.Start)}, col{"Builds.Path", len(b.Path)}, col{"Builds.Line", len(b.Line)}, col{"Builds.Module", len(b.Module)},
			col{"Builds.Root", len(b.Root)}, col{"Builds.Profile", len(b.Profile)}, col{"Builds.Set", len(b.Set)}, col{"Builds.Changed", len(b.Changed)}) ||
		s.table(col{"Features.Set", len(f.Set)}, col{"Features.Module", len(f.Module)}, col{"Features.Host", len(f.Host)}, col{"Features.Feature", len(f.Feature)}, col{"Features.Open", len(f.Open)}) ||
		s.table(col{"Uses.In", len(u.In)}, col{"Uses.Scope", len(u.Scope)}, col{"Uses.Path", len(u.Path)}, col{"Uses.Line", len(u.Line)}, col{"Uses.Reference", len(u.Reference)}, col{"Uses.By", len(u.By)}) ||
		s.table(col{"Handed.Use", len(us.Use)}, col{"Handed.Name", len(us.Name)}, col{"Handed.Key", len(us.Key)}) ||
		s.table(col{"Held.Path", len(h.Path)}, col{"Held.Line", len(h.Line)}, col{"Held.Key", len(h.Key)}, col{"Held.Name", len(h.Name)}) ||
		s.table(col{"Publish.In", len(pub.In)}, col{"Publish.Scope", len(pub.Scope)}, col{"Publish.Command", len(pub.Command)}, col{"Publish.Path", len(pub.Path)}, col{"Publish.Line", len(pub.Line)},
			col{"Publish.What", len(pub.What)}, col{"Publish.Place", len(pub.Place)}, col{"Publish.PlacePath", len(pub.PlacePath)}, col{"Publish.PlaceLine", len(pub.PlaceLine)},
			col{"Publish.Outsiders", len(pub.Outsiders)}, col{"Publish.Why", len(pub.Why)}, col{"Publish.RunsFor", len(pub.RunsFor)}, col{"Publish.Environment", len(pub.Environment)}) ||
		s.table(col{"With.Publish", len(with.Publish)}, col{"With.Kind", len(with.Kind)}, col{"With.Name", len(with.Name)}, col{"With.Path", len(with.Path)}, col{"With.Line", len(with.Line)}) ||
		s.table(col{"Open.Publish", len(open.Publish)}, col{"Open.Of", len(open.Of)}, col{"Open.Reason", len(open.Reason)}, col{"Open.Path", len(open.Path)}, col{"Open.Line", len(open.Line)}, col{"Open.Read", len(open.Read)}) ||
		s.table(col{"Chains.Path", len(ch.Path)}, col{"Chains.Scope", len(ch.Scope)}, col{"Chains.At", len(ch.At)}, col{"Chains.Line", len(ch.Line)}, col{"Chains.Does", len(ch.Does)},
			col{"Chains.Address", len(ch.Address)}, col{"Chains.Chain", len(ch.Chain)}, col{"Chains.Fork", len(ch.Fork)}, col{"Chains.Block", len(ch.Block)},
			col{"Chains.Opened", len(ch.Opened)}, col{"Chains.Place", len(ch.Place)}, col{"Chains.Accounts", len(ch.Accounts)}) ||
		s.table(col{"ChainOpen.Call", len(o.Call)}, col{"ChainOpen.Of", len(o.Of)}, col{"ChainOpen.Reason", len(o.Reason)}, col{"ChainOpen.At", len(o.At)},
			col{"ChainOpen.Line", len(o.Line)}, col{"ChainOpen.Read", len(o.Read)}) ||
		s.table(col{"Containers.Path", len(r.Containers.Path)}, col{"Containers.Scope", len(r.Containers.Scope)}, col{"Containers.At", len(r.Containers.At)}, col{"Containers.Line", len(r.Containers.Line)}, col{"Containers.Does", len(r.Containers.Does)}, col{"Containers.OfFile", len(r.Containers.OfFile)}, col{"Containers.OfScope", len(r.Containers.OfScope)}, col{"Containers.Image", len(r.Containers.Image)}, col{"Containers.Name", len(r.Containers.Name)}, col{"Containers.Runs", len(r.Containers.Runs)}, col{"Containers.For", len(r.Containers.For)}) ||
		s.table(col{"Reads.Call", len(r.Reads.Call)}, col{"Reads.Path", len(r.Reads.Path)}, col{"Reads.Use", len(r.Reads.Use)}) ||
		s.table(col{"Sets.Call", len(r.Sets.Call)}, col{"Sets.Name", len(r.Sets.Name)}, col{"Sets.Value", len(r.Sets.Value)}, col{"Sets.Is", len(r.Sets.Is)}) ||
		s.table(col{"Unread.Call", len(r.Unread.Call)}, col{"Unread.Of", len(r.Unread.Of)}, col{"Unread.Reason", len(r.Unread.Reason)}, col{"Unread.At", len(r.Unread.At)}, col{"Unread.Line", len(r.Unread.Line)}, col{"Unread.Read", len(r.Unread.Read)}) ||
		s.table(col{"Changes.Path", len(r.Changes.Path)}, col{"Changes.Scope", len(r.Changes.Scope)}, col{"Changes.At", len(r.Changes.At)}, col{"Changes.Line", len(r.Changes.Line)}, col{"Changes.By", len(r.Changes.By)}, col{"Changes.Does", len(r.Changes.Does)}, col{"Changes.File", len(r.Changes.File)}, col{"Changes.From", len(r.Changes.From)}, col{"Changes.Key", len(r.Changes.Key)}, col{"Changes.Part", len(r.Changes.Part)}, col{"Changes.Was", len(r.Changes.Was)}, col{"Changes.Value", len(r.Changes.Value)}, col{"Changes.Is", len(r.Changes.Is)}, col{"Changes.After", len(r.Changes.After)}, col{"Changes.Branch", len(r.Changes.Branch)}) ||
		s.table(col{"Loads.Path", len(r.Loads.Path)}, col{"Loads.Scope", len(r.Loads.Scope)}, col{"Loads.At", len(r.Loads.At)}, col{"Loads.Line", len(r.Loads.Line)}, col{"Loads.Program", len(r.Loads.Program)}, col{"Loads.Last", len(r.Loads.Last)}, col{"Loads.Branch", len(r.Loads.Branch)}) ||
		s.table(col{"Unsettled.Row", len(r.Unsettled.Row)}, col{"Unsettled.Of", len(r.Unsettled.Of)}, col{"Unsettled.Reason", len(r.Unsettled.Reason)}, col{"Unsettled.At", len(r.Unsettled.At)}, col{"Unsettled.Line", len(r.Unsettled.Line)}, col{"Unsettled.Read", len(r.Unsettled.Read)}) ||
		s.table(col{"Unfollowed.What", len(r.Unfollowed.What)}, col{"Unfollowed.At", len(r.Unfollowed.At)}, col{"Unfollowed.Line", len(r.Unfollowed.Line)}) ||
		s.table(col{"Tests.Start", len(r.Tests.Start)}, col{"Tests.Names", len(r.Tests.Names)}, col{"Tests.Skips", len(r.Tests.Skips)}, col{"Tests.Benchmarks", len(r.Tests.Benchmarks)}, col{"Tests.Tags", len(r.Tests.Tags)}, col{"Tests.Host", len(r.Tests.Host)}) ||
		s.table(col{"TestDirs.Run", len(r.TestDirs.Run)}, col{"TestDirs.Dir", len(r.TestDirs.Dir)}) {
		return corrupt("program start record columns differ")
	}
	if s("Starts.Path") {
		for _, i := range p.Start {
			if int(i) >= len(t.Path) {
				return corrupt("a place of program start %d of %d", i, len(t.Path))
			}
		}
	}
	if s("Tests.Start") && s("Starts.Path") {
		if err := checkTests(r); err != nil {
			return err
		}
	}
	if s("Uses.In") {
		for i, of := range us.Use {
			if int(of) >= len(u.In) {
				return corrupt("secret %d is handed to use %d of %d", i, of, len(u.In))
			}
		}
	}
	for i, by := range u.By {
		if !by.Valid() {
			return corrupt("use %d does not say what names it", i)
		}
	}
	if err := checkPublishes(r, s); err != nil {
		return err
	}
	if s("Commands.Path") {
		for i, at := range t.Path {
			if at == model.NoStr && int(t.Scope[i]) >= len(c.Path) {
				return corrupt("program start %d is of command %d of %d", i, t.Scope[i], len(c.Path))
			}
		}
		for i, at := range g.Path {
			if at == model.NoStr && int(g.Scope[i]) >= len(c.Path) {
				return corrupt("program start gap %d is of command %d of %d", i, g.Scope[i], len(c.Path))
			}
		}
		for i, s := range c.Sends {
			if s == model.SendsInvalid {
				return corrupt("command %d does not say whether it sends", i)
			}
		}
	}
	if s("Features.Set") {
		for i, x := range b.Set {
			if x != model.NoIndex && (len(f.Set) == 0 || x > f.Set[len(f.Set)-1]) {
				return corrupt("the build of a program %d names feature set %d, which has no row", i, x)
			}
		}
	}
	if s("Chains.Path") {
		if err := checkChains(ch, o, len(c.Path)); err != nil {
			return err
		}
	}
	if s("Containers.Path") {
		if err := checkContainers(r); err != nil {
			return err
		}
	}
	if s("Changes.Path") {
		if err := checkSettings(r); err != nil {
			return err
		}
	}
	for i, what := range r.Unfollowed.What {
		if what == model.UnfollowedInvalid {
			return corrupt("command or script %d that is not followed does not say which it is", i)
		}
	}
	for i, why := range g.Reason {
		if why == model.ReasonInvalid {
			return corrupt("program start gap %d without a reason", i)
		}
	}
	return nil
}

// checkTests reports a start of no function that is no test run's or of two, a test run whose start names a function, and a package of no run.
func checkTests(r *model.StartRecord) error {
	of := map[int]bool{}
	for i, row := range r.Tests.Start {
		if int(row) >= len(r.Starts.Unit) || r.Starts.Unit[row] != model.NoIndex || of[int(row)] {
			return corrupt("test run %d is of program start %d, which is no runner's of its own", i, row)
		}
		of[int(row)] = true
	}
	for i, u := range r.Starts.Unit {
		if u == model.NoIndex && !of[i] {
			return corrupt("program start %d is of no function and no test run", i)
		}
	}
	for i, run := range r.TestDirs.Run {
		if int(run) >= len(r.Tests.Start) {
			return corrupt("test package %d is of run %d of %d", i, run, len(r.Tests.Start))
		}
	}
	return nil
}

// checkContainers reports a call of no command, one that does nothing or is of a file without its scope, one needed by a call that does not
// stand before it, and a file, a variable or a gap of no call.
func checkContainers(r *model.StartRecord) error {
	t, n := &r.Containers, len(r.Containers.Path)
	for i, at := range t.Path {
		if at == model.NoStr && int(t.Scope[i]) >= len(r.Commands.Path) {
			return corrupt("container call %d is of command %d of %d", i, t.Scope[i], len(r.Commands.Path))
		}
		if t.Does[i] == model.ContainerDoesInvalid {
			return corrupt("container call %d does not say what it does", i)
		}
		if (t.OfFile[i] == model.NoStr) != (t.OfScope[i] == model.NoIndex) {
			return corrupt("container call %d is of a file or of a scope, and not of both", i)
		}
		if by := t.For[i]; by != model.NoIndex && int(by) >= i {
			return corrupt("container call %d is for call %d, which does not stand before it", i, by)
		}
	}
	for i, call := range r.Reads.Call {
		if int(call) >= n || r.Reads.Use[i] == model.ContainerFileUseInvalid {
			return corrupt("file %d is of container call %d of %d, or says no use", i, call, n)
		}
	}
	for i, call := range r.Sets.Call {
		is := r.Sets.Is[i]
		if int(call) >= n || is == model.ValueInvalid || is == model.ValueWithheld && r.Sets.Value[i] != model.NoStr {
			return corrupt("variable %d is of container call %d of %d, says no kind of value, or states one that is withheld", i, call, n)
		}
	}
	for i, call := range r.Unread.Call {
		if int(call) >= n || r.Unread.Of[i] == model.ContainerFactInvalid || r.Unread.Reason[i] == model.ReasonInvalid {
			return corrupt("container gap %d is of call %d of %d, or says no fact or no reason", i, call, n)
		}
	}
	return nil
}

// checkChains reports a call of no command, one that does nothing or was opened by a call that opens none, and a gap of no call.
func checkChains(h *model.ChainCalls, o *model.ChainGaps, commands int) error {
	for i, at := range h.Path {
		if at == model.NoStr && int(h.Scope[i]) >= commands {
			return corrupt("chain call %d is of command %d of %d", i, h.Scope[i], commands)
		}
		if h.Does[i] == model.ChainDoesInvalid {
			return corrupt("chain call %d does not say what it does", i)
		}
		if by := h.Opened[i]; by != model.NoIndex && (int(by) >= len(h.Path) || h.Does[by] != model.ChainDoesServes) {
			return corrupt("chain call %d is to a chain that call %d does not open", i, by)
		}
	}
	for i, call := range o.Call {
		if int(call) >= len(h.Path) || o.Of[i] == model.ChainFactInvalid || o.Reason[i] == model.ReasonInvalid {
			return corrupt("chain gap %d is of call %d of %d, or says no fact or no reason", i, call, len(h.Path))
		}
	}
	return nil
}

// AbsentStarts is the record of a run that failed alone, with why and what failed.
func AbsentStarts(why model.Reason, detail string) *model.StartRecord {
	r := &model.StartRecord{Head: model.StartHead{Absent: why}}
	model.NewInterner(&r.Strings).Intern(detail)
	return r
}

// Starts reads the generation's program starts placed by code code; ok is false when the generation has none (one
// published before the record existed).
func (g *Generation) Starts(ctx context.Context, code [32]byte) (r *model.StartRecord, ok bool, err error) {
	return readRecord[model.StartRecord](ctx, g, GenStartsName(code), KindGenStarts, SecGenStarts, "program start")
}

// PutStarts stores r as the generation's program starts placed by code code; it returns the bytes.
func (g *Generation) PutStarts(ctx context.Context, code [32]byte, r *model.StartRecord) (int, error) {
	if err := checkStarts(r, everyField); err != nil {
		return 0, err
	}
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	b := NewBuilder(KindGenStarts, NewStamps(0))
	if err := b.Add(SecGenStarts, 0, 0, r); err != nil {
		return 0, err
	}
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenStartsName(code), data)
}

// checkPublishes reports a publish of no command, one that does not say what it sends or whether an outsider can have it run, one without a
// credential whose row says otherwise, and a credential or a gap of no publish, or of no kind.
func checkPublishes(r *model.StartRecord, s Stored) error {
	pub, with, open := &r.Publish, &r.With, &r.Open
	n := len(pub.In)
	if s("Publish.Command") && s("Commands.Path") {
		for i, c := range pub.Command {
			if c != model.NoIndex && int(c) >= len(r.Commands.Path) {
				return corrupt("publish %d is of command %d of %d", i, c, len(r.Commands.Path))
			}
		}
	}
	for i, w := range pub.What {
		if !w.Valid() {
			return corrupt("publish %d does not say what it sends", i)
		}
	}
	for i, o := range pub.Outsiders {
		if !o.Valid() {
			return corrupt("publish %d does not say whether an outsider can have it run", i)
		}
	}
	if !s("Publish.In") {
		return nil
	}
	for i, of := range with.Publish {
		if int(of) >= n || s("With.Kind") && !with.Kind[i].Valid() || s("Publish.Outsiders") && pub.Outsiders[of] == model.OutsiderNone {
			return corrupt("credential %d is of publish %d of %d, of no kind, or of one that has none", i, of, n)
		}
	}
	for i, of := range open.Publish {
		if int(of) >= n || s("Open.Of") && !open.Of[i].Valid() || s("Open.Reason") && open.Reason[i] == model.ReasonInvalid {
			return corrupt("gap %d is of publish %d of %d, of no part, or has no reason", i, of, n)
		}
	}
	return nil
}

// checkSettings reports a change or a read of no command, a change that does nothing, names no setting or states a value that is withheld, one
// whose file held a later change before, a condition that stands under a later one, and a gap of no row.
func checkSettings(r *model.StartRecord) error {
	t, l, n, branches := &r.Changes, &r.Loads, len(r.Changes.Path), len(r.Branches.Up)
	for i, up := range r.Branches.Up {
		if up != model.NoIndex && int(up) >= i {
			return corrupt("setting condition %d stands under %d, which does not stand before it", i, up)
		}
	}
	for i, at := range t.Path {
		if at == model.NoStr && int(t.Scope[i]) >= len(r.Commands.Path) {
			return corrupt("setting change %d is of command %d of %d", i, t.Scope[i], len(r.Commands.Path))
		}
		if does := t.Does[i]; does == model.SettingDoesInvalid || (does == model.SettingDoesUnread) != (t.Key[i] == model.NoStr) || (t.Key[i] == model.NoStr) != (t.Part[i] == model.SettingPartInvalid) {
			return corrupt("setting change %d does nothing, or does not agree on which setting", i)
		}
		if is := t.Is[i]; is == model.ValueInvalid || is == model.ValueWithheld && t.Value[i] != model.NoStr {
			return corrupt("setting change %d says no kind of value, or states one that is withheld", i)
		}
		if after := t.After[i]; after != model.NoIndex && int(after) >= i {
			return corrupt("setting change %d is after change %d, which does not stand before it", i, after)
		}
		if b := t.Branch[i]; b != model.NoIndex && int(b) >= branches {
			return corrupt("setting change %d stands under condition %d of %d", i, b, branches)
		}
	}
	for i, last := range l.Last {
		if l.Path[i] == model.NoStr && int(l.Scope[i]) >= len(r.Commands.Path) || int(last) >= n || l.Branch[i] != model.NoIndex && int(l.Branch[i]) >= branches {
			return corrupt("read %d of a changed file is of no command, no change or no condition", i)
		}
	}
	for i, row := range r.Unsettled.Row {
		of, rows := r.Unsettled.Of[i], n
		if of == model.SettingFactRead {
			rows = len(l.Path)
		}
		if int(row) >= rows || of == model.SettingFactInvalid || r.Unsettled.Reason[i] == model.ReasonInvalid {
			return corrupt("setting gap %d is of row %d of %d, or says no fact or no reason", i, row, rows)
		}
	}
	return nil
}
