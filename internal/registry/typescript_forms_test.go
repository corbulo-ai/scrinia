package registry

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// The TypeScript catalogue's rules a call cannot apply in full (catalog.Entry.AtCall), by the form that keeps each
// out, and the bound on each. A value relation, a write or an external value into or from the elements or
// keys of a value is held (PassElement, PassKey, LibPartElem, LibPartKey): none is left. A call site's state (state
// hooks, stores) is held: its positions are rows (model.SitePass) and what its setter's calls write is linked at
// publication (memgraph's site-state payloads). A value provided under a key and injected under it is held: keyed
// items (model.ItemProvide, ItemInject) matched by identity at publication (memgraph's keyed payloads): a context's
// provider, consumer and reads, an injectable class, a module's providers and controllers, an injection by token or
// by declared type. A parameter decorator's request value is held: the decorated parameter's input source
// (model.ItemRequestParam), and a decorator's guards (middleware of the decorated method's or class's routes,
// UseScopeDecorated). A router's own prefix is held (model.ItemPrefix: setGlobalPrefix). What remains, each for a
// reason the rows cannot carry yet:
//   - wiring kinds with no stored form (a model table);
//   - a part of a rejected part (Promise.all's inner promises' rejections), a part of a member's member, a callback's
//     result into a part of a member (an infinite query's data.pages): the objects in between are made by the library,
//     and no index object stands for them.
//
// A part of a part (entries' pairs, Promise.all's fulfilled values, flat, fromEntries) and a part of a member (a
// response's headers, an element's props) are held, one level at a time: the index object the call makes in its
// result's elements or member (PassIndex, EndIndex), two loads below an operand (PassElemElement, PassElemKey), a
// member's load (model.AcrossLibrary.Member, MemberPart).
//
// A promise's rejection reason one level deep is its rejection cell (catalog.Cell.Rejection, RejectionsAsCell):
// written by Promise.reject and a then's new promise, passed to onRejected, read and raised by an await. What an
// invoked callable raises, or the promise it returns rejects with, goes where the rule's Rejects says (a row flagged
// model.LibRaised: finally's new promise's rejection cell, a query hook result's error), or out of the call.
//
// A callback whose function is a member of an input (options.queryFn, a JSX element's type) is held: its rows name the
// member (model.AcrossLibrary.Member, InvokesMember), whose values the call loads (Invoked) as a member-part row's
// member is loaded; a callback's disposer result (an effect's cleanup) is a row flagged LibDisposer, whose returned
// functions the load takes as invoked later.
func TestTypeScriptCatalogueForms(t *testing.T) {
	cat, err := catalog.New(typeScriptPackages()...)
	require.NoError(t, err)
	lib, err := Library(cat)
	require.NoError(t, err)
	refused := map[string]int{}
	dropped := map[string]int{}
	classes := []struct{ name, text string }{
		{"wiring", "has a form no wiring row holds"}, {"disposer", "a disposer result"},
		{"member function", "is a member of an input"}, {"rejection", "rejection reason"}, {"part", "names a part of a value"},
	}
	class := func(f string) string {
		for _, c := range classes {
			if strings.Contains(f, c.text) {
				return c.name
			}
		}
		return f
	}
	for _, na := range lib.NotApplied() {
		if na.Callee == (catalog.Callee{}) {
			continue // a member or file rule: no call matches one
		}
		var keep []string
		for _, f := range na.Forms {
			if strings.HasPrefix(f, "a flow from") || strings.Contains(f, "'s result goes into") || strings.Contains(f, "is a member of an input") ||
				strings.Contains(f, "rejection") && !strings.HasPrefix(f, "a ") {
				dropped[class(f)]++
				continue
			}
			keep = append(keep, f)
		}
		if len(keep) > 0 {
			refused[class(keep[0])]++
		}
	}
	t.Logf("refused %v; dropped %v", refused, dropped)
	require.Equal(t, map[string]int{"wiring": 1}, refused)
	require.Equal(t, map[string]int{"part": 5}, dropped)
}
