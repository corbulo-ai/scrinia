// Package zustand is the catalogue of zustand (npm:zustand): create(init) calls init once with (set, get, api)
// and keeps its result as the store's state, a cell set merges into; the returned hook, called with a selector,
// calls the selector with the current state. The TypeScript form create<T>()(init) passes no init: create's
// result is then a creator doing the same when called, which a summary cannot state, and the hook's own members
// (getState, setState, subscribe) read and write the cell outside the hook's call: both contracts are Open.
package zustand

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"zustand"}

const pkg = "npm:zustand"

// Package is the zustand catalogue package.
var Package = &c.Package{ID: 40, Name: "zustand", Entries: entries()}

func entries() []c.Entry {
	init := s.A0
	// init receives (set, get, api): set writes the store's state, get returns it
	made := []c.Passed{{Kind: c.PassSiteSetter}, {Kind: c.PassSiteGetter}, c.Made()}
	hook := func() *s.S {
		return s.Sig(1).Fresh().Open().SiteState(c.SiteState{Init: &init, Lazy: true, InitArgs: made, InitSetter: true, Value: s.R0, Hook: true,
			If: c.Arity(s.A0, c.FormPassed)})
	}
	// createStore returns the vanilla api object {getState, setState, subscribe, getInitialState}, not callable:
	// getState reads the cell; setState and subscribe are not stated (Open)
	vanilla := func() *s.S {
		return s.Sig(1).Fresh().Open().SiteState(c.SiteState{Init: &init, Lazy: true, InitArgs: made, InitSetter: true, Value: s.R0.At("getState"),
			Getter: true, If: c.Arity(s.A0, c.FormPassed)})
	}
	rows := []s.Row{
		s.R("create", hook),
		s.R("createStore", vanilla),
		s.R("useStore", func() *s.S {
			// zustand 5.0.11 esm/react.mjs:5-13: useStore passes useSyncExternalStore a getSnapshot that calls
			// selector(api.getState()) and returns the slice it gives — the selector runs during the call and its
			// result is the hook's result (one callback per function: React's later getSnapshot runs on a store
			// change compare snapshots; the component's next render calls the hook again)
			return s.Sig(2).Calls(c.Callback{Function: s.A1, When: c.WhenEach, Params: []c.Passed{c.PassDerived(s.A0)}, Results: s.Ret(s.P(s.R0))})
		}),
	}
	var out []c.Entry
	for _, r := range rows {
		out = append(out, r.Rule(c.Fn(pkg, r.Name)))
	}
	return out // zustand/vanilla's createStore is the root entry's (published at the first entry exporting it)
}
