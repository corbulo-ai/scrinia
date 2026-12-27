// Package app reads a struct inside a closure that captured it, for each way the closure can come to run.
package app

type Seat struct{ Role, Note string }

func reserve(invite func() string) string { return invite() }

func calledRole(s *Seat) string { return s.Role }

// Called runs the closure where it is made.
func Called() string {
	s := &Seat{Role: "called", Note: "n"}
	f := func() string { return calledRole(s) }
	return f()
}

func ownRole() string {
	s := &Seat{Role: "own", Note: "n"}
	f := func() string {
		return s.Role
	}
	return f()
}

func changedRole(s *Seat) string { return s.Role }

// Changed writes the member between the closure's creation and its call, and again after it.
func Changed() string {
	s := &Seat{Role: "before", Note: "n"}
	f := func() string { return changedRole(s) }
	s.Role = "between"
	r := f()
	s.Role = "after"
	return r
}

func reassignedRole(s *Seat) string { return s.Role }

// Reassigned gives the captured variable another struct before the closure runs: it sees the variable.
func Reassigned() string {
	s := &Seat{Role: "first", Note: "n"}
	f := func() string { return reassignedRole(s) }
	s = &Seat{Role: "second", Note: "m"}
	return f()
}

func handedRole(s *Seat) string { return s.Role }

// Handed gives the closure to a function that runs it, and writes the member afterwards.
func Handed() string {
	s := &Seat{Role: "handed", Note: "n"}
	r := reserve(func() string { return handedRole(s) })
	s.Role = "later"
	return r
}

func returnedRole(s *Seat) string { return s.Role }

// Returned gives the closure to its caller.
func Returned() func() string {
	s := &Seat{Role: "made", Note: "n"}
	f := func() string { return returnedRole(s) }
	s.Role = "left"
	return f
}

func spawnedRole(s *Seat) string { return s.Role }

// Spawned runs the closure beside the code that writes the member.
func Spawned(done chan string) {
	s := &Seat{Role: "spawned", Note: "n"}
	go func() { done <- spawnedRole(s) }()
	s.Role = "raced"
}

func eitherRole(s *Seat) string { return s.Role }

// Either calls the closure or hands it over.
func Either(hand bool, role string) string {
	s := &Seat{Role: "either", Note: "n"}
	f := func() string { return eitherRole(s) }
	if hand {
		return reserve(f)
	}
	return f()
}

func nestedRole(s *Seat) string { return s.Role }

// Nested captures the struct through two closures.
func Nested() string {
	s := &Seat{Role: "nested", Note: "n"}
	f := func() string {
		g := func() string { return nestedRole(s) }
		return g()
	}
	return f()
}

func writtenRole(s *Seat) string { return s.Role }

// Written runs a second closure, which writes the member, before the first.
func Written() string {
	s := &Seat{Role: "start", Note: "n"}
	set := func() string { s.Role = "set"; return "" }
	f := func() string { return writtenRole(s) }
	set()
	return f()
}

func writtenBelowRole(s *Seat) string { return s.Role }

func runLater(set func() string) string { return set() }

// WrittenBelow hands the second closure to a function that runs it.
func WrittenBelow() string {
	s := &Seat{Role: "start", Note: "n"}
	set := func() string { s.Role = "set"; return "" }
	f := func() string { return writtenBelowRole(s) }
	runLater(set)
	return f()
}

func swappedRole(s *Seat) string { return s.Role }

// Swapped runs a second closure, which gives the captured variable another struct.
func Swapped() string {
	s := &Seat{Role: "start", Note: "n"}
	swap := func() string { s = &Seat{Role: "swap", Note: "m"}; return "" }
	f := func() string { return swappedRole(s) }
	swap()
	return f()
}

func swappedBelowRole(s *Seat) string { return s.Role }

// SwappedBelow hands that closure to a function that runs it.
func SwappedBelow() string {
	s := &Seat{Role: "start", Note: "n"}
	swap := func() string { s = &Seat{Role: "swap", Note: "m"}; return "" }
	f := func() string { return swappedBelowRole(s) }
	reserve(swap)
	return f()
}

// Text captures a variable, not an object: the closure reads what the variable holds when it runs.
func Text() string {
	text := "made"
	f := func() string { return text }
	text = "run"
	r := f()
	text = "late"
	return r + text
}

// Behind reads the whole of what a captured pointer points to.
func Behind() string {
	text := "made"
	p := &text
	f := func() string { return *p }
	*p = "run"
	return f()
}

func peek(p *string) bool { return p != nil }

// Shown is Behind with the pointer also given to a call inside the closure.
func Shown() string {
	text := "made"
	p := &text
	f := func() string {
		if peek(p) {
			return "" + *p
		}
		return *p
	}
	*p = "run"
	return f()
}
