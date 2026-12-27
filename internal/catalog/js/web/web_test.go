package web

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/ecma"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

func one(t *testing.T, cat *c.Catalog, callee c.Callee) *c.Entry {
	t.Helper()
	es := cat.Lookup(callee)
	require.Len(t, es, 1, "%s has one rule", callee)
	return es[0]
}

// The package assembles beside the ECMAScript globals (one rule per callee across both), every rule under the
// globals module at its own line.
func TestPackageShape(t *testing.T) {
	cat, err := c.New(ecma.Package, Package)
	require.NoError(t, err)
	require.True(t, cat.Standard(s.Global))
	for _, e := range Package.Entries {
		require.Equal(t, s.Global, e.Callee.Pkg)
		require.True(t, strings.HasPrefix(e.Source, "internal/catalog/js/web/"), "%s source %s", e.Callee, e.Source)
	}
	t.Logf("web contracts: %d", len(Package.Entries))
}

func TestContracts(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	tests := []struct {
		name   string
		callee c.Callee
		check  func(t *testing.T, e *c.Entry)
	}{
		{"fetch is a network effect on the URL in argument 0, resolving later", g("fetch"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, []model.LabelKind{model.LabelNetwork}, e.Labels)
			method, body := s.A1, s.A1
			method.Field, body.Field = "method", "body"
			require.Equal(t, []c.OperandRole{{Role: model.EffectURL, At: s.A0}, {Role: model.EffectMethod, At: method, Method: model.MethodGet},
				{Role: model.EffectData, At: body}}, e.Roles)
			require.True(t, e.Summary.Results[0].Fresh)
		}},
		{"window.fetch is the same contract", m("WindowOrWorkerGlobalScope", "fetch"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, []model.LabelKind{model.LabelNetwork}, e.Labels)
		}},
		{"setTimeout schedules its callback with the arguments after the delay", g("setTimeout"), func(t *testing.T, e *c.Entry) {
			cb := e.Summary.Callbacks[0]
			require.Equal(t, c.WhenLater, cb.When)
			require.Equal(t, s.A2, *cb.Rest)
			require.Equal(t, []c.Event{{Kind: c.EventSchedule, Object: s.A0}}, e.Events)
			require.False(t, e.Summary.Panics, "a scheduled callback's throw does not leave the call")
		}},
		{"setInterval repeats", g("setInterval"), func(t *testing.T, e *c.Entry) { require.Equal(t, c.WhenRepeated, e.Summary.Callbacks[0].When) }},
		{"addEventListener registers the listener under the event type", m("EventTarget", "addEventListener"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, []c.Wiring{{Kind: c.WireRegister, Path: s.P(s.A0), Handler: s.P(s.A1)}}, e.Wiring)
			require.Equal(t, c.WhenRepeated, e.Summary.Callbacks[0].When)
		}},
		{"localStorage.getItem reads the store", m("Storage", "getItem"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, []model.LabelKind{model.LabelStore}, e.Labels)
			require.Equal(t, c.NilMaybe, e.Summary.Results[0].Nil)
		}},
		{"console.log logs", m("Console", "log"), func(t *testing.T, e *c.Entry) { require.Equal(t, []model.LabelKind{model.LabelLog}, e.Labels) }},
		{"a worker spawns", ctor("Worker"), func(t *testing.T, e *c.Entry) { require.Contains(t, e.Labels, model.LabelSpawn) }},
		{"postMessage publishes", m("Worker", "postMessage"), func(t *testing.T, e *c.Entry) { require.Contains(t, e.Labels, model.LabelPublish) }},
		{"response.json (Body's) resolves to a value decoded from the response", m("Body", "json"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, c.Flow{From: s.Self, To: s.R0.Elem(), How: c.HowDerived})
		}},
		{"a URL is computed from its input and base", ctor("URL"), func(t *testing.T, e *c.Entry) {
			require.Len(t, e.Summary.Flows, 2)
			require.True(t, e.Summary.Panics)
		}},
		{"randomUUID reads randomness", m("Crypto", "randomUUID"), func(t *testing.T, e *c.Entry) { require.Contains(t, e.Labels, model.LabelRandomRead) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.check(t, one(t, cat, tt.callee)) })
	}
	for _, miss := range []c.Callee{c.Fn("src/api.ts", "fetch"), c.Fn("npm:node-fetch", "fetch"), m("Map", "addEventListener"),
		m("Storage", "get"), c.M("npm:events", "EventEmitter", "addEventListener")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}
