package node

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// cryptoEntries: node:crypto. Random sources read randomness; hashes, MACs and ciphers keep state computed from
// what update feeds them and return it from digest or final.
func cryptoEntries() []c.Entry {
	k := mod("node:crypto")
	stateful := []s.Row{
		s.R("update", func() *s.S { return s.Sig(2).DeriveInto(s.Self, s.A0).Alias(s.Self) }),
		s.R("digest", func() *s.S { return s.Pure(1, s.Self).Throws() }),
	}
	cipher := []s.Row{
		// update returns what is complete of the input and keeps the partial block, which final emits
		s.R("update", func() *s.S { return s.Pure(3, s.Self, s.A0).DeriveInto(s.Self, s.A0).Throws() }),
		s.R("final", func() *s.S { return s.Pure(1, s.Self).Throws() }),
		s.R("setAAD", func() *s.S { return s.Sig(2).DeriveInto(s.Self, s.A0).Alias(s.Self) }),
		s.R("getAuthTag", func() *s.S { return s.Pure(0, s.Self) }),
		s.R("setAuthTag", func() *s.S { return s.Sig(1).DeriveInto(s.Self, s.A0).Alias(s.Self) }),
	}
	out := append(k.methods(stateful, "Hash", "Hmac"), k.methods(cipher, "Cipher", "Decipher", "Cipheriv", "Decipheriv")...)
	return append(out,
		randomBytes(),
		c.Rule(k.fn("randomUUID"), s.Sig(1).External(s.R0, model.InputRandom).Label(model.LabelRandomRead).Entry()),
		c.Rule(k.fn("randomInt"), s.Sig(3).External(s.R0, model.InputRandom).Label(model.LabelRandomRead).Entry()),
		c.Rule(k.fn("randomFillSync"), s.Sig(3).Alias(s.A0).Clears(s.A0.Elem()).Label(model.LabelRandomRead).Entry()),
		c.Rule(k.fn("getRandomValues"), s.Sig(1).Alias(s.A0).Clears(s.A0.Elem()).Label(model.LabelRandomRead).Entry()),
		c.Rule(k.fn("createHash"), s.Sig(2).Fresh().Throws().Entry()),
		c.Rule(k.fn("createHmac"), s.Sig(3).Fresh().DeriveInto(s.R0, s.A1).Throws().Entry()),
		c.Rule(k.fn("createCipheriv"), s.Sig(4).Fresh().DeriveInto(s.R0, s.A1, s.A2).Throws().Entry()),
		c.Rule(k.fn("createDecipheriv"), s.Sig(4).Fresh().DeriveInto(s.R0, s.A1, s.A2).Throws().Entry()),
		c.Rule(k.fn("hash"), s.Pure(3, s.A1).Entry()),
		c.Rule(k.fn("timingSafeEqual"), s.Test(2).Throws().Entry()),
		c.Rule(k.fn("pbkdf2Sync"), s.Pure(5, s.A0, s.A1).Throws().Entry()),
		c.Rule(k.fn("pbkdf2"), s.ErrorFirst(6, c.LastFuncIndex, c.PassDerived(s.A0)).Open().Entry()),
		c.Rule(k.fn("scryptSync"), s.Pure(4, s.A0, s.A1).Throws().Entry()),
		c.Rule(k.fn("scrypt"), s.ErrorFirst(5, c.LastFuncIndex, c.PassDerived(s.A0)).Open().Entry()),
		c.Rule(k.fn("sign"), s.Pure(3, s.A1, s.A2).Throws().Entry()),
		c.Rule(k.fn("verify"), s.Test(4).Throws().Entry()),
		c.Rule(k.fn("generateKeyPairSync"), s.Sig(2).Fresh().Label(model.LabelRandomRead).Entry()),
		c.Rule(k.fn("createPublicKey"), s.Sig(1).Fresh().Derive(s.A0).Throws().Entry()),
		c.Rule(k.fn("createPrivateKey"), s.Sig(1).Fresh().Derive(s.A0).Throws().Entry()),
		c.Rule(k.fn("createSecretKey"), s.Sig(2).Fresh().Derive(s.A0).Entry()),
	)
}

// zlibEntries (inventory S09): the codecs compute their output from argument 0, synchronously or in an error-first
// callback; the stream constructors make a fresh transform stream.
func zlibEntries() []c.Entry {
	z := mod("node:zlib")
	var out []c.Entry
	for _, f := range []string{"gzip", "gunzip", "deflate", "inflate", "deflateRaw", "inflateRaw", "unzip",
		"brotliCompress", "brotliDecompress"} {
		out = append(out,
			ruleAt(z.fn(f+"Sync"), s.Pure(2, s.A0).Label(model.LabelCodec).Throws()),
			ruleAt(z.fn(f), s.ErrorFirst(3, c.LastFuncIndex, c.PassDerived(s.A0)).Label(model.LabelCodec)))
	}
	for _, f := range []string{"createGzip", "createGunzip", "createDeflate", "createInflate", "createDeflateRaw",
		"createInflateRaw", "createUnzip", "createBrotliCompress", "createBrotliDecompress"} {
		out = append(out, ruleAt(z.fn(f), s.Sig(1).Fresh().Label(model.LabelCodec)))
	}
	return out
}

// bufferEntries: the Buffer global (BufferConstructor statics, Buffer members): bytes computed from the input.
func bufferEntries() []c.Entry {
	g := mod(s.Global)
	statics := []s.Row{
		// from(arrayBuffer, offset, length) shares the ArrayBuffer's memory (the other forms copy): writes through
		// either reach the other, which no endpoint names, so the result is not fresh and the contract is Open
		s.R("from", func() *s.S {
			return s.Sig(3).DeriveInto(s.R0.Elem(), s.A0, s.A0.Elem()).Label(model.LabelCodec).Throws().Open()
		}),
		s.R("alloc", func() *s.S { return s.Sig(3).Fresh().DeriveInto(s.R0.Elem(), s.A1).Throws() }),
		s.R("allocUnsafe", func() *s.S { return s.Sig(1).Fresh().Throws() }),
		// concat copies the bytes of the buffers in the list
		s.R("concat", func() *s.S { return s.Elements(2, s.A0.Elem().Elem()) }),
		s.R("byteLength", func() *s.S { return s.Test(2) }),
		s.R("isBuffer", func() *s.S { return s.Test(1) }),
		s.R("compare", func() *s.S { return s.Test(2) }),
	}
	members := []s.Row{
		s.R("toString", func() *s.S { return s.Pure(3, s.Self.Elem()).Label(model.LabelCodec).Throws() }),
		s.R("toJSON", func() *s.S { return s.Sig(0).Fresh().DeriveInto(s.R0.Elem(), s.Self.Elem()) }),
		// subarray and slice share the receiver's memory: a view, not a copy (Open: the sharing has no endpoint)
		s.R("subarray", func() *s.S { return s.Sig(2).Into(s.R0.Elem(), s.Self.Elem()).Open() }),
		s.R("slice", func() *s.S { return s.Sig(2).Into(s.R0.Elem(), s.Self.Elem()).Open() }),
		s.R("write", func() *s.S { return s.Test(4).DeriveInto(s.Self.Elem(), s.A0).Throws() }),
		s.R("copy", func() *s.S { return s.Test(4).Into(s.A0.Elem(), s.Self.Elem()) }),
		s.R("fill", func() *s.S { return s.Sig(4).Alias(s.Self).DeriveInto(s.Self.Elem(), s.A0) }),
		s.R("equals", func() *s.S { return s.Test(1) }),
		s.R("compare", func() *s.S { return s.Test(5) }),
		s.R("indexOf", func() *s.S { return s.Test(3) }),
		s.R("includes", func() *s.S { return s.Test(3) }),
		s.R("readUInt32BE", func() *s.S { return s.Pure(1, s.Self.Elem()).Throws() }),
		s.R("readUInt32LE", func() *s.S { return s.Pure(1, s.Self.Elem()).Throws() }),
		s.R("readInt32BE", func() *s.S { return s.Pure(1, s.Self.Elem()).Throws() }),
		s.R("readUInt8", func() *s.S { return s.Pure(1, s.Self.Elem()).Throws() }),
		s.R("writeUInt32BE", func() *s.S { return s.Test(2).DeriveInto(s.Self.Elem(), s.A0).Throws() }),
		s.R("writeUInt8", func() *s.S { return s.Test(2).DeriveInto(s.Self.Elem(), s.A0).Throws() }),
	}
	return append(g.methods(statics, "BufferConstructor"), g.methods(members, "Buffer")...)
}

// randomBytes(size) returns a new buffer; randomBytes(size, cb) returns undefined and calls cb later with
// (error, buffer) (@types/node crypto.d.ts overloads).
func randomBytes() c.Entry {
	sh := s.Sig(2).Maybe().Calls(c.Callback{Function: s.A1, When: c.WhenLater, Params: []c.Passed{c.Made(), c.Made()}, If: c.Arity(s.A1, c.FormFunction)}).
		Label(model.LabelRandomRead)
	sum := sh.Entry().Summary
	sum.Conditional = append(sum.Conditional,
		c.Conditional{Result: &c.Result{Nil: c.NilAlways}, Cond: *c.Arity(s.A1, c.FormFunction)},
		c.Conditional{Result: &c.Result{Fresh: true, Nil: c.NilNever}, Cond: *c.Arity(s.A1, c.FormAbsent)})
	return c.Rule(mod("node:crypto").fn("randomBytes"), sh.Entry())
}
