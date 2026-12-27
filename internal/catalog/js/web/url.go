package web

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// urlEntries: a URL is parsed from argument 0 against the base in argument 1; its parts and its string are computed
// from them. URLSearchParams and FormData share the keyed members of Headers (fetchEntries).
func urlEntries() []c.Entry {
	return []c.Entry{
		// the URL is argument 0 resolved against the base in argument 1 (WHATWG URL parser): base first, then the
		// reference
		c.Rule(ctor("URL"), s.Sig(2).Void().DeriveInto(s.Self, s.A0, s.A1).Throws().Role(model.EffectURL, s.A0).Role(model.EffectBase, s.A1).Entry()),
		c.Rule(m("URL", "toString"), s.Pure(0, s.Self).Entry()),
		c.Rule(m("URL", "toJSON"), s.Pure(0, s.Self).Entry()),
		c.Rule(m("typeof URL", "canParse"), s.Test(2).Entry()),
		c.Rule(m("typeof URL", "parse"), s.Sig(2).Fresh().Maybe().Derive(s.A0, s.A1).Entry()),
		c.Rule(m("typeof URL", "createObjectURL"), s.Sig(1).Entry()),
		c.Rule(m("typeof URL", "revokeObjectURL"), s.Sig(1).Void().Entry()),
		c.Rule(ctor("URLSearchParams"), s.Sig(1).Void().DeriveInto(s.Self.Elem(), s.A0, s.A0.Elem()).DeriveInto(s.Self.Keys(), s.A0, s.A0.Keys()).Entry()),
		c.Rule(m("URLSearchParams", "getAll"), s.Elements(1, s.Self.Elem()).Entry()),
		c.Rule(m("URLSearchParams", "toString"), s.Pure(0, s.Self.Elem(), s.Self.Keys()).Entry()),
		c.Rule(m("URLSearchParams", "sort"), s.Sig(0).Void().Entry()),
		c.Rule(m("FormData", "getAll"), s.Elements(1, s.Self.Elem()).Entry()),
	}
}

// codecEntries: text encoding and base64 compute their result from the input (inventory S01, S09).
func codecEntries() []c.Entry {
	b64 := []s.Row{
		s.R("atob", func() *s.S { return s.Pure(1, s.A0).Label(model.LabelCodec).Throws() }),
		s.R("btoa", func() *s.S { return s.Pure(1, s.A0).Label(model.LabelCodec).Throws() }),
	}
	return append(globals(b64),
		c.Rule(ctor("TextEncoder"), s.Sig(0).Void().Entry()),
		c.Rule(m("TextEncoder", "encode"), s.Sig(1).Fresh().DeriveInto(s.R0.Elem(), s.A0).Label(model.LabelCodec).Entry()),
		c.Rule(m("TextEncoder", "encodeInto"), s.Sig(2).Fresh().DeriveInto(s.A1.Elem(), s.A0).Label(model.LabelCodec).Entry()),
		c.Rule(ctor("TextDecoder"), s.Sig(2).Void().Throws().Entry()),
		c.Rule(m("TextDecoder", "decode"), s.Pure(2, s.A0.Elem()).Label(model.LabelCodec).Throws().Entry()),
	)
}
