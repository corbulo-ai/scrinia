package across

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A rule stating what no across row can hold is not applied, listed by name with the form, and its callee is
// Unapplied (a call of it is a NotBuilt gap); the library is still read. A value relation, a write or an external
// value naming the elements or keys of a position is held (PassElement, PassKey, LibPartElem, LibPartKey), and
// so is a value relation from a part of an operand's elements (PassElemElement, PassElemKey) or into a part of a
// result's elements (the index object: PassIndex, EndIndex); one naming any other part of a part, or a part of a
// member, is left out instead (dropped): the rest of the rule is applied, not complete, the call still a NotBuilt
// gap. The
// last function-valued argument and a callback's condition on the call's form are decided at each call
// (catalog.Entry.AtCall): such a rule is applied. An input's element or key passed to a callback is held
// (PassElement, PassKey), and so are a callback's passed receiver (LibThis), accumulator (LibAccumulated), awaited
// result (LibAwaited) and result into an element of the call's result (LibPartElem): such rules are applied. A
// promise's rejection reason passed to a callback, or where an awaited one goes, is dropped (no row holds it).
func TestNewLibraryRefusesWhatNoRowHolds(t *testing.T) {
	a0, a1, r0 := catalog.Arg(0), catalog.Arg(1), catalog.Res(0)
	cb := func(f func(*catalog.Callback)) *catalog.Summary {
		c := catalog.Callback{Function: a0, When: catalog.WhenEach, Params: []catalog.Passed{catalog.Pass(a1.Elem()), catalog.Pass(a1.Keys())}}
		f(&c)
		return &catalog.Summary{Params: 2, NResults: 1, Callbacks: []catalog.Callback{c}}
	}
	made := catalog.Made()
	rest := a1.Keys() // an argument's keys: no row holds them as rest arguments (its whole value and its elements are held)
	rejected := catalog.Endpoint{Kind: model.PositionResult, Part: catalog.PartRejected}
	elem, inner := r0.Elem(), r0.Elem().Elem()
	tests := []struct {
		name string
		s    *catalog.Summary
		err  string
	}{
		{"an element and a key passed to a callback", cb(func(*catalog.Callback) {}), ""},
		{"a flow from an element", &catalog.Summary{Params: 1, NResults: 1, Flows: []catalog.Flow{{From: a0.Elem(), To: r0, How: catalog.HowCopy}}}, ""},
		{"a flow into a result's element", &catalog.Summary{Params: 1, NResults: 1, Flows: []catalog.Flow{{From: a0, To: r0.Elem(), How: catalog.HowCopy}}}, ""},
		{"a flow into a key of an argument", &catalog.Summary{Params: 2, Flows: []catalog.Flow{{From: a1, To: a0.Keys(), How: catalog.HowCopy}}}, ""},
		{"a write and an external value into elements", &catalog.Summary{Params: 1, NResults: 1, Writes: []catalog.Endpoint{a0.Elem()},
			Externals: []catalog.External{{To: r0.Elem(), Source: model.InputEnv}}}, ""},
		{"a flow from an inner part", &catalog.Summary{Params: 1, NResults: 1, Flows: []catalog.Flow{{From: a0.Elem().Elem(), To: r0, How: catalog.HowCopy}}}, ""},
		{"a flow into an inner part of a result", &catalog.Summary{Params: 1, NResults: 1, Flows: []catalog.Flow{{From: a0.Elem(), To: r0.Elem().Keys(), How: catalog.HowCopy}}}, ""},
		{"a flow into an inner part of an argument", &catalog.Summary{Params: 2, Flows: []catalog.Flow{{From: a1, To: a0.Elem().Elem(), How: catalog.HowCopy}}},
			"dropped: names a part of a value"},
		{"a flow from the keys' elements", &catalog.Summary{Params: 1, NResults: 1, Flows: []catalog.Flow{{From: a0.Keys().Elem(), To: r0, How: catalog.HowCopy}}},
			"dropped: names a part of a value"},
		{"a flow into a member's elements", &catalog.Summary{Params: 1, NResults: 1, Flows: []catalog.Flow{{From: a0, To: r0.At("props").Elem(), How: catalog.HowCopy}}}, ""},
		{"a flow from a member's elements into an argument's", &catalog.Summary{Params: 2, Flows: []catalog.Flow{{From: a1.At("x").Elem(), To: a0.Elem(), How: catalog.HowCopy}}},
			"dropped: names a part of a value"},
		{"two places for one result's index object", &catalog.Summary{Params: 1, NResults: 1, Flows: []catalog.Flow{
			{From: a0, To: r0.At("props").Elem(), How: catalog.HowCopy}, {From: a0, To: r0.Elem().Elem(), How: catalog.HowCopy}}},
			"dropped: names a part of a value"},
		{"a flow into a rejection reason", &catalog.Summary{Params: 1, NResults: 1, Flows: []catalog.Flow{{From: a0, To: r0.Rejected(), How: catalog.HowCopy}}},
			"dropped: names a part of a value"},
		{"a write of an inner part", &catalog.Summary{Params: 1, NResults: 1, Writes: []catalog.Endpoint{a0.Elem().Keys()}}, "a write"},
		{"an inner part passed", cb(func(c *catalog.Callback) { x := a1.Elem().Elem(); c.Params[0].From = &x }), "callback 0's passed value"},
		{"the last function argument invoked", &catalog.Summary{Params: 1, NResults: 1, Invokes: []catalog.Endpoint{catalog.Endpoint{Kind: model.PositionArg, Index: catalog.LastFuncIndex}}},
			""},
		{"a passed receiver", cb(func(c *catalog.Callback) { c.This = &made }), ""},
		{"a passed receiver from an argument", cb(func(c *catalog.Callback) { x := a1; c.This = &catalog.Passed{Kind: catalog.PassValue, From: &x} }), ""},
		{"rest arguments from an argument's keys", cb(func(c *catalog.Callback) { c.Rest = &rest }), "rest arguments"},
		{"an awaited result", cb(func(c *catalog.Callback) { c.Awaited = true }), ""},
		{"an awaited result's rejection elsewhere", cb(func(c *catalog.Callback) { c.Awaited, c.Rejects = true, &rejected }),
			"dropped: a promise's rejection reason"},
		{"a rejection passed", cb(func(c *catalog.Callback) { x := a1.Rejected(); c.Params[0].From = &x }), "dropped: a promise's rejection reason"},
		{"a result into an element of the call's result", cb(func(c *catalog.Callback) { c.Results = []catalog.Returned{{To: &elem, How: catalog.HowCopy}} }), ""},
		{"a result into an inner part", cb(func(c *catalog.Callback) { c.Results = []catalog.Returned{{To: &inner, How: catalog.HowCopy}} }),
			"dropped: callback 0's result goes into"},
		{"a disposer", cb(func(c *catalog.Callback) { c.Disposer = true }), ""},
		{"an accumulator", cb(func(c *catalog.Callback) { c.Accumulate = true }), ""},
		{"a condition", cb(func(c *catalog.Callback) { c.If = &catalog.Condition{Subject: a1, Form: catalog.FormFunction} }), ""},
		{"a call site's state", &catalog.Summary{Params: 1, NResults: 1, SiteStates: []catalog.SiteState{{Value: r0}}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cat, err := catalog.New(&catalog.Package{ID: 9, Name: "lib", Entries: []catalog.Entry{catalog.Rule(catalog.Fn("m", "f"), catalog.Entry{Summary: tt.s})}})
			require.NoError(t, err)
			l, err := NewLibrary(cat)
			require.NoError(t, err)
			requireNotApplied(t, l, tt.err)
		})
	}
}

// requireNotApplied checks that m#f is applied (form ""), applied without a relation it drops ("dropped: " and the
// form) or is the one rule not applied, for a form naming form.
func requireNotApplied(t *testing.T, l *Library, form string) {
	t.Helper()
	f := catalog.Fn("m", "f")
	r, _ := l.Rule(f)
	if form == "" {
		require.Empty(t, l.NotApplied())
		require.False(t, l.Unapplied(f))
		require.NotNil(t, r)
		return
	}
	if d, ok := strings.CutPrefix(form, "dropped: "); ok {
		require.NotNil(t, r, "the rest of the rule is applied")
		require.False(t, r.Summary.Complete, "a rule applied without a relation is not complete")
		require.Empty(t, r.Summary.Flows)
		form = d
	} else {
		require.Nil(t, r, "a rule not applied states nothing")
	}
	require.True(t, l.Unapplied(f))
	require.Len(t, l.NotApplied(), 1)
	na := l.NotApplied()[0]
	require.Equal(t, f, na.Callee)
	require.Contains(t, na.What, "lib rule m#f")
	require.Contains(t, strings.Join(na.Forms, "\n"), form)
}

// A wiring of a kind or shape no wiring row holds is not applied, listed by name; the kinds stated to make no item
// are read; a member rule's wiring is applied where link's rows hold it, listed as not applied otherwise; a wiring of
// no kind is an error.
func TestNewLibraryRefusesWiringNoRowHolds(t *testing.T) {
	a0, a1 := catalog.Arg(0), catalog.Arg(1)
	lib := func(p *catalog.Package) *Library {
		cat, err := catalog.New(p)
		require.NoError(t, err)
		l, err := NewLibrary(cat)
		require.NoError(t, err)
		return l
	}
	wired := func(w catalog.Wiring) *catalog.Package {
		return &catalog.Package{ID: 9, Name: "lib", Entries: []catalog.Entry{catalog.Rule(catalog.Fn("m", "f"),
			catalog.Entry{Summary: &catalog.Summary{Params: 2, NResults: 1}, Wiring: []catalog.Wiring{w}})}}
	}
	tests := []struct {
		name string
		w    catalog.Wiring
		err  string
	}{
		{"a route", catalog.Wiring{Kind: catalog.WireRoute, Path: &a0, Handler: &a1}, ""},
		{"a request value read", catalog.Wiring{Kind: catalog.WireRequestParam, Path: &a0}, ""},
		{"a configuration file load", catalog.Wiring{Kind: catalog.WireConfigFile, Path: &a0}, ""},
		{"a router's prefix", catalog.Wiring{Kind: catalog.WirePrefix, Path: &a0, Handler: &a1}, ""},
		{"a prefix of no router", catalog.Wiring{Kind: catalog.WirePrefix, Path: &a0}, "wiring 0 (kind 17) has a form no wiring row holds"},
		{"a provider", catalog.Wiring{Kind: catalog.WireProvide, Handler: &a1}, "has a form no wiring row holds"},
		{"a route on a form", catalog.Wiring{Kind: catalog.WireRoute, Handler: &a1, If: &catalog.Condition{Subject: a1, Form: catalog.FormPassed}}, ""},
		{"a chain with an error-handler arity", catalog.Wiring{Kind: catalog.WireRoute, Path: &a0, Handler: &a1, Chain: true, ErrorParams: 4}, ""},
		{"a use with an optional prefix", catalog.Wiring{Kind: catalog.WireUse, Path: &a0, Handler: &a1, Rest: true, OptionalPath: true}, ""},
		{"a decorator target", catalog.Wiring{Kind: catalog.WireRoute, Handler: &a1, Target: true}, "has a form no wiring row holds"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requireNotApplied(t, lib(wired(tt.w)), tt.err)
		})
	}
	// a member rule's labels, input source and member-keyed environment read are held by link's rows (label, input
	// read and key-read rows); a request value read of the member's own input source is that input read (as a call's
	// request value read is its External); a request value read of no input source is held by no row
	held := catalog.MemberOf(catalog.Member{Pkg: "scope", Type: "Env"}, catalog.MemberRule{Input: model.InputEnv,
		Labels: []model.LabelKind{model.LabelEnvRead}, Wiring: []catalog.Wiring{{Kind: catalog.WireConfigEnv, KeyIsMember: true}}})
	require.Empty(t, lib(&catalog.Package{ID: 9, Name: "lib", Members: []catalog.MemberRule{held}}).NotApplied())
	request := catalog.MemberOf(catalog.Member{Pkg: "scope", Type: "Args"}, catalog.MemberRule{Input: model.InputArgs,
		Wiring: []catalog.Wiring{{Kind: catalog.WireRequestParam, Source: model.InputArgs}}})
	require.Empty(t, lib(&catalog.Package{ID: 9, Name: "lib", Members: []catalog.MemberRule{request}}).NotApplied())
	member := catalog.MemberOf(catalog.Member{Pkg: "scope", Type: "Query"}, catalog.MemberRule{Labels: []model.LabelKind{model.LabelEnvRead},
		Wiring: []catalog.Wiring{{Kind: catalog.WireRequestParam, Source: model.InputQuery}}})
	na := lib(&catalog.Package{ID: 9, Name: "lib", Members: []catalog.MemberRule{member}}).NotApplied()
	require.Len(t, na, 1)
	require.Contains(t, na[0].What, "lib member:scope.Query#")
	require.Equal(t, []string{"a member read, which no across row reads yet"}, na[0].Forms)
	require.Equal(t, catalog.Callee{}, na[0].Callee)
	// a file rule is applied: its routed files are the publication's (StepInput.Routes) and their exports entries
	// (fileRouteEntries)
	files := catalog.FileConvention(catalog.FileRule{Requires: "web", Roots: []string{"app"}, Stems: []string{"route"},
		Exts: []string{".src"}, Exports: []catalog.FileExport{{Name: "GET", Method: model.MethodGet}}, Entry: model.EntryHTTPRoute})
	require.Empty(t, lib(&catalog.Package{ID: 9, Name: "lib", Files: []catalog.FileRule{files}}).NotApplied())

	// a malformed rule is still an error of the library
	cat, err := catalog.New(&catalog.Package{ID: 9, Name: "lib", Entries: []catalog.Entry{catalog.Rule(catalog.Fn("m", "f"), catalog.Entry{
		Summary: &catalog.Summary{Params: 1, NResults: 1, Flows: []catalog.Flow{{From: a0, To: catalog.Res(0)}}}})}})
	require.NoError(t, err)
	_, err = NewLibrary(cat)
	require.ErrorContains(t, err, "lacks its operation kind")
}
