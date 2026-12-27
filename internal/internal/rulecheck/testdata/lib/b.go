package lib

// Buffer is a byte buffer.
type Buffer struct{ b []byte }

// Write appends p.
func (b *Buffer) Write(p []byte) (int, error) { b.b = append(b.b, p...); return len(p), nil }

// String is the contents.
func (b Buffer) String() string { return string(b.b) }

// Visitor visits numbers.
type Visitor interface {
	Visit(n int) bool
}

// Stringer is a value with a String method.
type Stringer interface{ String() string }

// Item is one item.
type Item struct {
	Name string
	Meta *Meta
	inner
}

// Meta is an item's metadata.
type Meta struct {
	Note string
	Tags []string
}

type inner struct{ Rank int }

// Default is the default codec.
var Default codec

type codec struct{}

// Encode encodes n.
func (codec) Encode(n int) []byte { return []byte{byte(n)} }

type hidden struct{}

// Leak is a method of a type nothing exported reaches.
func (hidden) Leak() {}

// Count is a count.
type Count struct{ n int }

// Value is the count.
func (c Count) Value() int { return c.n }

// Reader reads a buffer.
type Reader struct{ *Buffer }
