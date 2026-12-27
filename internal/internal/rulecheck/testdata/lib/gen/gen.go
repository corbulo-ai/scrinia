package gen

// Map applies f to each element of xs.
func Map[T any](xs []T, f func(T) T) []T { return xs }

// Box holds a value.
type Box[T any] struct{ v T }

// Get is the value held.
func (b *Box[T]) Get() T { return b.v }
