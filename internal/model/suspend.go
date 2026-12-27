package model

// Suspends reports whether op i of b is a suspension point: other code than this activation may run
// before its next op (an await, a yield, the consumer of a generator, another goroutine), or another thread's writes
// become visible there (a synchronisation point). It is its kind's OpSchema.Suspends (await, yield, channel send,
// receive and close), or a step of an iteration over a channel or an asynchronous iterator. A call is no suspension
// point: it is other code for another reason (it runs its callee). Code-side, never stored.
func Suspends(b *Body, i int) bool {
	o := &b.Ops
	if o.Kind[i] == OpIterNext {
		src := IterSource(o.Sub[i])
		return src == IterChannel || src == IterAsyncProtocol
	}
	s, ok := OpSchemaOf(o.Kind[i])
	return ok && s.Suspends
}
