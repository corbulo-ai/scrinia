package lib

// Counter counts.
type Counter struct{ n int }

// Inc adds one and returns the count.
func (c *Counter) Inc() int { c.n++; return c.n }

// Safe is the count, 0 for a nil counter.
func (c *Counter) Safe() int {
	if c == nil {
		return 0
	}
	return c.n
}

// First is the first element, 0 when there is none.
func First(xs []int) int {
	if len(xs) == 0 {
		return 0
	}
	return xs[0]
}

// Drop drops the first n elements.
func Drop(xs []int, n int) []int { return xs[n:] }

// Sum adds the elements.
func Sum(xs []int) int { return total(xs) }

func total(xs []int) int {
	t := 0
	for _, x := range xs {
		t += x
	}
	return t
}
