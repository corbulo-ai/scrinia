package caps

// Tally returns a closure that counts and one that reads the count: both share n with Tally.
func Tally(start int) (func(), func() int) {
	n := start
	step := 1
	inc := func() { n += step }
	get := func() int {
		return n
	}
	return inc, get
}

// Each calls f with every element: the loop's closure captures the element and the running total.
func Each(xs []int, f func(int)) int {
	total := 0
	for _, x := range xs {
		func() {
			total += x
			f(x)
		}()
	}
	return total
}

// Plain captures nothing.
func Plain() func() int {
	return func() int { return 1 }
}
