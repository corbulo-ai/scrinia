// Package query is the catalogue of TanStack Query (npm:@tanstack/react-query, and its v3 name npm:react-query):
// useQuery calls its queryFn later (and again on refetch) and its awaited result is the hook's data, its rejection
// the hook's error; useMutation calls mutationFn when the mutation runs; a QueryClient's invalidation schedules
// refetches.
//
// Keys: the hooks are functions of the package entry; QueryClient's members are keyed on the class where it is
// declared: v5's in npm:@tanstack/query-core (react-query does `export * from '@tanstack/query-core'`), v3's in
// npm:react-query itself. react-query v3 also takes the positional form useQuery(key, fn, options), stated beside
// the object form. Query data is also read from the cache other calls write under the same key (setQueryData, a
// prefetch, another observer): that cross-site relation has no endpoint, so the query hooks are Open.
package query

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"tanstack"}

const (
	v5   = "npm:@tanstack/react-query"
	core = "npm:@tanstack/query-core"
	v3   = "npm:react-query"
)

// resultError is the hook result's error member, a real field of the result type: the repository's reads of
// result.error read it.
const resultError = core + ".QueryObserverBaseResult#error"

// Package is the TanStack Query catalogue package.
var Package = &c.Package{ID: 39, Name: "react-query", Entries: entries(), Cells: []c.Cell{{Name: resultError,
	Field:  &c.FieldRef{Pkg: core, Type: "QueryObserverBaseResult", Name: "error"},
	Source: "@tanstack/query-core@5.90.20 build/modern/hydration-BlEVG2Lp.d.ts:823-836: QueryObserverBaseResult{…; error: TError | null}"}}}

// fetcher is a query or mutation function at fn: called later (repeatedly: refetches, retries) and awaited; its
// fulfilled value is the hook result's data (or result, when set) and its rejection, or what it throws, the result's
// error.
func fetcher(n uint8, fn, result c.Endpoint, args ...c.Passed) *s.S {
	return s.Sig(n).Fresh().Calls(c.Callback{Function: fn, When: c.WhenRepeated, Params: args, Results: s.Ret(&result), Awaited: true,
		Rejects: s.P(c.CellOf(s.R0, resultError))}).Event(c.EventSchedule, fn).Label(model.LabelSchedule)
}

// observe is useQuery's options object: the queryFn receives a context holding options.queryKey; initialData and
// placeholderData are data before the first fetch (either may be a function called for it); select, when given, is
// called with the fetched data and its result is data instead.
func observe(sh *s.S) *s.S {
	data, o := s.R0.At("data"), s.A0
	sh.Into(data, o.At("initialData"), o.At("placeholderData"))
	for _, f := range []string{"select", "initialData", "placeholderData"} {
		fn := o.At(f)
		sh.Calls(c.Callback{Function: fn, When: c.WhenRepeated, Params: []c.Passed{c.Made()}, Results: s.Ret(&data)})
	}
	return sh.Open()
}

func entries() []c.Entry {
	key := c.PassDerived(s.A0.At("queryKey")) // the QueryFunctionContext holds the options' queryKey
	obj := []s.Row{
		s.R("useQuery", func() *s.S { return observe(fetcher(2, s.A0.At("queryFn"), s.R0.At("data"), key)) }),
		s.R("useSuspenseQuery", func() *s.S { return observe(fetcher(2, s.A0.At("queryFn"), s.R0.At("data"), key)) }),
		// an infinite query's pages are the queryFn results; getNextPageParam and getPreviousPageParam are called
		// with the pages and their results are the next queryFn's pageParam
		s.R("useInfiniteQuery", func() *s.S {
			sh := fetcher(2, s.A0.At("queryFn"), s.R0.At("data.pages").Elem(), key)
			for _, f := range []string{"getNextPageParam", "getPreviousPageParam"} {
				sh.Calls(c.Callback{Function: s.A0.At(f), When: c.WhenRepeated, Params: []c.Passed{c.Made(), c.Made()}})
			}
			return observe(sh)
		}),
		// mutate(variables) calls mutationFn(variables); the variables come from the call of the result's member
		s.R("useMutation", func() *s.S { return fetcher(2, s.A0.At("mutationFn"), s.R0.At("data"), c.Made()).Open() }),
		s.R("useQueryClient", func() *s.S { return s.Sig(1) }),
	}
	positional := []s.Row{
		s.R("useQuery", func() *s.S { return fetcher(3, s.A1, s.R0.At("data"), c.PassDerived(s.A0)).Open() }),
		s.R("useMutation", func() *s.S { return fetcher(2, s.A0, s.R0.At("data"), c.Made()).Open() }),
	}
	client := []s.Row{
		s.R("invalidateQueries", func() *s.S { return s.AsyncMade(2).Label(model.LabelSchedule) }),
		s.R("refetchQueries", func() *s.S { return s.AsyncMade(2).Label(model.LabelSchedule) }),
		// setQueryData(key, updater): an updater function is called now with the old data and its result is stored;
		// the result is the stored data (undefined when the updater returns undefined)
		s.R("setQueryData", func() *s.S {
			return s.Sig(3).Maybe().Into(s.Self.Elem(), s.A1).Copy(s.A1, s.Self.Elem()).Calls(c.Callback{Function: s.A1, When: c.WhenNow,
				Params: []c.Passed{c.Pass(s.Self.Elem())}, Results: s.Ret(s.P(s.Self.Elem())), If: c.Arity(s.A1, c.FormFunction)})
		}),
		s.R("getQueryData", func() *s.S { return s.ReadElem(1) }),
		s.R("fetchQuery", func() *s.S {
			return s.Sig(1).Fresh().Calls(c.Callback{Function: s.A0.At("queryFn"), When: c.WhenMaybe, Params: []c.Passed{c.Made()},
				Results: s.Ret(s.P(s.R0.Elem())), Awaited: true}).Catches()
		}),
		s.R("removeQueries", func() *s.S { return s.Sig(1).Void().Clears(s.Self.Elem()) }),
	}
	var out []c.Entry
	for _, r := range obj {
		out = append(out, r.Rule(c.Fn(v5, r.Name)))
	}
	for _, r := range positional {
		out = append(out, r.Rule(c.Fn(v3, r.Name)))
	}
	out = append(out, obj[4].Rule(c.Fn(v3, "useQueryClient")))
	for _, m := range []string{core, v3} {
		for _, r := range client {
			out = append(out, r.Rule(c.M(m, "QueryClient", r.Name)))
		}
		out = append(out, c.Rule(c.M(m, "QueryClient", "constructor"), s.Sig(1).Void().Entry()))
	}
	return out
}
