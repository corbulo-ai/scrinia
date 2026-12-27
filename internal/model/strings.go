package model

// Strings is a fragment's string pool. A StrIx names one string; the bytes are UTF-8 as found in the source.
type Strings struct {
	Bytes []byte // concatenated string bytes
	Spans []Span // per StrIx: its run of Bytes
}

// Len returns the number of strings in the pool.
func (s *Strings) Len() int { return len(s.Spans) }

// At returns string i. It panics if i is out of range, like a slice index.
func (s *Strings) At(i StrIx) string {
	sp := s.Spans[i]
	return string(s.Bytes[sp.Off : sp.Off+sp.N])
}

// Interner adds strings to a pool, storing each distinct string once. It is a builder helper, never stored.
type Interner struct {
	pool *Strings
	seen map[string]StrIx
}

// NewInterner returns an Interner appending to pool.
func NewInterner(pool *Strings) *Interner {
	in := &Interner{pool: pool, seen: make(map[string]StrIx, pool.Len())}
	for i := range pool.Spans {
		in.seen[pool.At(StrIx(i))] = StrIx(i)
	}
	return in
}

// Intern returns the StrIx of s, adding it to the pool if absent.
func (in *Interner) Intern(s string) StrIx {
	if ix, ok := in.seen[s]; ok {
		return ix
	}
	ix := StrIx(len(in.pool.Spans))
	in.pool.Spans = append(in.pool.Spans, Span{Off: uint32(len(in.pool.Bytes)), N: uint32(len(s))})
	in.pool.Bytes = append(in.pool.Bytes, s...)
	in.seen[s] = ix
	return ix
}
