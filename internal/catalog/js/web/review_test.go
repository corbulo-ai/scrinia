package web

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The Web platform's conversions and clones state what the WHATWG/HTML specifications say: a stored value is the
// string its conversion makes (Storage, Headers, URLSearchParams, FormData, setAttribute), structuredClone of null
// is null and of a primitive the primitive, abort writes the signal's reason and dispatches its abort event.
func TestWebContracts(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	converted := func(t *testing.T, e *c.Entry) {
		for _, f := range e.Summary.Flows {
			require.NotEqual(t, c.HowCopy, f.How, "%v is stored converted to a string", f)
		}
		require.Contains(t, e.Summary.Flows, c.Flow{From: s.A1, To: s.Self.Elem(), How: c.HowTransformed})
	}
	tests := []struct {
		name   string
		callee c.Callee
		check  func(t *testing.T, e *c.Entry)
	}{
		{"setItem stores String(value) (Storage, WebIDL DOMString)", m("Storage", "setItem"), converted},
		{"Headers#set stores a ByteString", m("Headers", "set"), converted},
		{"Headers#append likewise", m("Headers", "append"), converted},
		{"URLSearchParams#set stores a USVString", m("URLSearchParams", "set"), converted},
		{"FormData#append converts a non-Blob value", m("FormData", "append"), converted},
		{"setAttribute stores a DOMString", m("Element", "setAttribute"), converted},
		{"structuredClone(null) is null and a primitive comes back as itself", g("structuredClone"), func(t *testing.T, e *c.Entry) {
			require.False(t, e.Summary.Results[0].Fresh)
			require.Equal(t, c.NilMaybe, e.Summary.Results[0].Nil)
		}},
		{"abort(reason) writes signal.reason and dispatches abort to the signal's listeners now", m("AbortController", "abort"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, c.Flow{From: s.A0, To: s.Self.At("signal.reason"), How: c.HowCopy})
			require.Contains(t, e.Labels, model.LabelPublish)
		}},
		{"Headers' entries are [name, value] pairs", m("Headers", "entries"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, c.Flow{From: s.Self.Keys(), To: s.R0.Elem().Elem(), How: c.HowCopy})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.check(t, one(t, cat, tt.callee)) })
	}
}

// Members are keyed on the lib.dom interface that declares them: statics of a `declare var X: {…}` class on
// `typeof X` (no constructor interface exists), querySelector on ParentNode, the animation frames on
// AnimationFrameProvider, listeners on EventTarget and on the interfaces that redeclare them where most listeners are
// added (Document, Window, Element, HTMLElement: a call on one is named on the redeclaring interface by link's
// UncheckedType row); dispatchEvent, which none redeclares, on EventTarget only.
func TestDeclaringKeys(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	for _, callee := range []c.Callee{m("typeof Response", "json"), m("typeof Response", "redirect"), m("typeof Response", "error"),
		m("typeof AbortSignal", "timeout"), m("typeof AbortSignal", "any"), m("typeof URL", "canParse"), m("typeof URL", "parse"),
		m("typeof URL", "createObjectURL"), m("ParentNode", "querySelector"), m("ParentNode", "querySelectorAll"),
		m("AnimationFrameProvider", "requestAnimationFrame"), m("AnimationFrameProvider", "cancelAnimationFrame"),
		m("EventTarget", "addEventListener"), g("addEventListener"), m("Document", "addEventListener"),
		m("HTMLElement", "removeEventListener")} {
		require.Len(t, cat.Lookup(callee), 1, callee.String())
	}
	for _, callee := range []c.Callee{m("ResponseConstructor", "json"), m("AbortSignalConstructor", "timeout"), m("URLConstructor", "parse"),
		m("Document", "querySelector"), m("Window", "requestAnimationFrame"), m("HTMLElement", "dispatchEvent"),
		m("URLSearchParams", "getSetCookie")} {
		require.Empty(t, cat.Lookup(callee), callee.String())
	}
}
