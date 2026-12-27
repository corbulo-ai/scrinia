package model

// LazyCall reports whether a call of a callable with declaration flags f runs nothing of its body: a
// generator's body runs when its iterator is stepped, so its call returns whatever the body does. Code-side, never
// stored; the one rule for every language. A lazy async callable is marked a generator by its language (Rust's async
// fn and async block: a coroutine its future steps as it is polled).
func LazyCall(f DeclFlags) bool { return f&DeclGenerator != 0 }
