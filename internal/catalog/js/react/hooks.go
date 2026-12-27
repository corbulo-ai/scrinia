package react

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// value and setter are the two members of a state hook's result pair.
var value, setter = s.R0.At("0"), s.R0.At("1")

// effect is useEffect and its kin: the callback runs after the render commits, again after each render whose
// dependencies changed; its result, a function, is the cleanup React calls before the next run and at unmount.
func effect() *s.S {
	return s.Sig(2).Void().Calls(c.Callback{Function: s.A0, When: c.WhenRepeated, Disposer: true}).
		Event(c.EventSchedule, s.A0).Label(model.LabelSchedule)
}

func hookEntries() []c.Entry {
	init := s.A0
	rows := []s.Row{
		// useState(init): a state cell per component instance; the first render reads init (a function there is
		// called once for it), later renders read what the setter wrote
		s.R("useState", func() *s.S {
			return s.Sig(1).Fresh().Into(value, s.A0).SiteState(c.SiteState{Init: &init, Lazy: true, Value: value, Setter: s.P(setter)})
		}),
		// useReducer(reducer, arg, init?): the initial state is init(arg), or arg without init; dispatch(action)
		// calls reducer(state, action) and writes its result
		s.R("useReducer", func() *s.S {
			i, a := s.A2, s.A1
			cell := func(init *c.Endpoint, lazy bool, args []c.Passed, form c.ArgForm) c.SiteState {
				return c.SiteState{Init: init, Lazy: lazy, InitArgs: args, Value: value, Setter: s.P(setter), Reducer: s.P(s.A0), If: c.Arity(s.A2, form)}
			}
			// the site state calls init(arg) once and the reducer with (state, action) at each dispatch
			return s.Sig(3).Fresh().Into(value, s.A1).
				SiteState(cell(&i, true, []c.Passed{c.Pass(s.A1)}, c.FormFunction)).SiteState(cell(&a, false, nil, c.FormAbsent))
		}),
		// useRef(init): the same object on every render; its current starts as init and is written by field stores
		s.R("useRef", func() *s.S {
			cur := s.R0.At("current")
			return s.Sig(1).Into(cur, s.A0).SiteState(c.SiteState{Init: &init, Value: cur})
		}),
		s.R("useEffect", effect),
		s.R("useLayoutEffect", effect),
		s.R("useInsertionEffect", effect),
		// useMemo calls its factory during the render when the dependencies changed (else returns the last result)
		s.R("useMemo", func() *s.S {
			return s.Sig(2).Calls(c.Callback{Function: s.A0, When: c.WhenMaybe, Results: s.Ret(s.P(s.R0))})
		}),
		// useCallback returns its function (or the one of an earlier render)
		s.R("useCallback", func() *s.S { return s.Sig(2).Copy(s.A0) }),
		s.R("useDeferredValue", func() *s.S { return s.Sig(2).Copy(s.A0, s.A1) }),
		s.R("useTransition", func() *s.S { return s.Sig(0).Fresh() }),
		s.R("useId", func() *s.S { return s.Sig(0) }),
		// useSyncExternalStore subscribes later (the cleanup unsubscribes) and reads the snapshot now
		s.R("useSyncExternalStore", func() *s.S {
			return s.Sig(3).Calls(c.Callback{Function: s.A0, When: c.WhenRepeated, Params: []c.Passed{c.Made()}, Disposer: true}).
				Calls(c.Callback{Function: s.A1, When: c.WhenNow, Results: s.Ret(s.P(s.R0))})
		}),
		// useImperativeHandle(ref, create): create's result is written into ref.current after the render
		s.R("useImperativeHandle", func() *s.S {
			return s.Sig(3).Void().Calls(c.Callback{Function: s.A1, When: c.WhenRepeated, Results: s.Ret(s.P(s.A0.At("current")))})
		}),
	}
	var out []c.Entry
	for _, r := range rows {
		out = append(out, r.Rule(c.Fn(pkg, r.Name)))
	}
	return out
}

// contextEntries: createContext makes the context object holding its default value; rendering its Provider
// provides props.value to the subtree (W6) under the context object, and useContext reads the value provided under
// it, or, rendered under no provider, the default (W7: Fallback, the default the context's elements hold).
func contextEntries() []c.Entry {
	return []c.Entry{
		c.Rule(c.Fn(pkg, "createContext"), s.Sig(1).Fresh().Into(s.R0.Elem(), s.A0).Entry()),
		c.Rule(c.Fn(pkg, "useContext"), s.Sig(1).Copy(s.A0.Elem()).Wire(c.Wiring{Kind: c.WireInject, Path: s.P(s.A0), Fallback: true}).Entry()),
		// use(promise) throws to suspend while it is pending and throws its rejection reason; use(context) reads it
		c.Rule(c.Fn(pkg, "use"), s.Sig(1).Copy(s.A0.Elem()).Throws().Wire(c.Wiring{Kind: c.WireInject, Path: s.P(s.A0), Fallback: true}).Entry()),
		c.Rule(c.M(pkg, "Context", "Provider"), s.Sig(1).Into(s.Self.Elem(), s.A0.At("value")).
			Wire(c.Wiring{Kind: c.WireProvide, Path: s.P(s.Self), Handler: s.P(s.A0.At("value"))}).Entry()),
		// the children function's result is what the Consumer renders: rendered after the call, it reaches no result
		// the rule can name, so the contract is incomplete (Open), not complete with that flow dropped; the function
		// is passed the value provided under the context
		c.Rule(c.M(pkg, "Context", "Consumer"), s.Sig(1).Open().Calls(c.Callback{Function: s.A0.At("children"), When: c.WhenRepeated,
			Params: []c.Passed{c.Pass(s.Self.Elem())}}).
			Wire(c.Wiring{Kind: c.WireInject, Path: s.P(s.Self), Handler: s.P(s.A0.At("children")), Fallback: true}).Entry()),
	}
}
