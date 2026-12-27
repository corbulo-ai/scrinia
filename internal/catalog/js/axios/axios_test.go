package axios

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A verb sends a request over the network to its argument-0 URL (and its argument-1 body for post, put and patch);
// request(config) takes its URL and method from the config's members; a verb states its method; the default export's
// method is its config's (GET by default); every request runs the instance's interceptors, so none is complete; a get
// of another module or a local get is not axios's.
func TestRequests(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)
	one := func(callee c.Callee) *c.Entry {
		es := cat.Lookup(callee)
		require.Len(t, es, 1, callee.String())
		return es[0]
	}
	tests := []struct {
		callee c.Callee
		roles  []c.OperandRole
	}{
		{c.M(pkg, "Axios", "get"), []c.OperandRole{{Role: model.EffectURL, At: s.A0}, {Role: model.EffectMethod, Method: model.MethodGet}}},
		{c.M(pkg, "Axios", "delete"), []c.OperandRole{{Role: model.EffectURL, At: s.A0}, {Role: model.EffectMethod, Method: model.MethodDelete}}},
		{c.M(pkg, "Axios", "post"), []c.OperandRole{{Role: model.EffectURL, At: s.A0}, {Role: model.EffectData, At: s.A1},
			{Role: model.EffectMethod, Method: model.MethodPost}}},
		{c.M(pkg, "Axios", "patchForm"), []c.OperandRole{{Role: model.EffectURL, At: s.A0}, {Role: model.EffectData, At: s.A1},
			{Role: model.EffectMethod, Method: model.MethodPatch}}},
		{c.Fn(pkg, "default"), []c.OperandRole{{Role: model.EffectURL, At: s.A0},
			{Role: model.EffectMethod, At: member(s.A1, "method"), Method: model.MethodGet}}},
		{c.M(pkg, "Axios", "request"), []c.OperandRole{{Role: model.EffectURL, At: member(s.A0, "url")},
			{Role: model.EffectMethod, At: member(s.A0, "method"), Method: model.MethodGet}}},
	}
	for _, tt := range tests {
		t.Run(tt.callee.String(), func(t *testing.T) {
			e := one(tt.callee)
			require.Equal(t, tt.roles, e.Roles)
			require.Equal(t, []model.LabelKind{model.LabelNetwork}, e.Labels)
			require.False(t, e.Summary.Complete)
			require.False(t, e.Summary.Panics, "a request rejects its promise, never throws")
			require.True(t, e.Summary.Results[0].Fresh)
		})
	}
	require.Equal(t, []c.Flow{{From: s.Self, To: s.R0, How: c.HowDerived}, {From: s.A0, To: s.R0, How: c.HowDerived}},
		one(c.M(pkg, "AxiosInstance", "create")).Summary.Flows)
	for _, miss := range []c.Callee{c.M("npm:got", "Got", "get"), c.Fn("src/api.ts", "get"), c.M(pkg, "AxiosInstance", "get")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}

// member is endpoint e's member field.
func member(e c.Endpoint, field string) c.Endpoint {
	e.Field = field
	return e
}
