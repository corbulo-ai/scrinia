package lib2

import "context"

// Shape is a shape.
type Shape interface{ Area() int }

type unit struct{}

func (unit) Area() int { return 1 }

// Unit returns the unit shape: a value the library makes from no input, no allocation.
func Unit() Shape { return unit{} }

// Name is the library's name.
func Name() string { return "lib2" }

// Box is a link of boxes.
type Box struct {
	n    int
	next *Box
}

// Self returns the box itself, through a method of the same type.
func (b *Box) Self() *Box { return b.self() }

func (b *Box) self() *Box { return b }

// Next returns the box after it, read through a method of the same type.
func (b *Box) Next() *Box { return b.after() }

func (b *Box) after() *Box { return b.next }

// Apply calls f on xs: code the library does not hold.
func Apply(xs []int, f func([]int) int) int { return f(xs) }

type key struct{}

// FromContext returns the box the context holds, nil when it holds none.
func FromContext(ctx context.Context) *Box {
	b, _ := ctx.Value(key{}).(*Box)
	return b
}

// Store is a key-value store.
type Store interface {
	// Set stores value under key.
	Set(key, value []byte) error
}

// Exec runs query with args.
func Exec(query string, args ...any) error { return nil }

// Fail panics with msg.
func Fail(msg string) { panic(msg) }

// WithStop returns b and a function that stops it.
func WithStop(b *Box) (*Box, func()) { return b, func() { b.n = 0 } }

// Lookup returns the setting named name.
func Lookup(name string) string { return name }
