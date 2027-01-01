package component

import "slices"

// premise is what a case takes for known of the functions of a component.
type premise int

const (
	// stated: only what the graph says: a starter runs, and what it starts.
	stated premise = iota
	// together: any two functions may run at the same time, on one object.
	together
	// anything: the same, and an object that is not known may be any.
	anything
	premises
)

// form is what the graph does not say of a kind of lock.
type form struct {
	again  bool // the holder may take it again
	yields bool // a reader waits behind a writer that waits
}

// forms are those that may make a difference.
func (c *Component) forms() []form {
	if !c.Reads {
		return []form{{}, {again: true}}
	}
	return []form{{}, {yields: true}, {again: true}, {again: true, yields: true}}
}

// Question asks of each premise and each form whether actors can wait in a circle through the locks of the component. The
// number of actors is that of the locks in the longest circle that need be looked at, each holding one and waiting for the next,
// at least two; where locks are read, one more, the writer that readers wait behind. There are as many objects as locks in it.
//
// So many are enough for the circle itself: each actor of it holds one lock and waits for the next, so there are as many as locks,
// and one that holds two of them makes it shorter. It is no proof for any number. What is left is a lock around the circle that is
// of one object for some of the actors and of another for the others, reached by fields from more objects than there are, and a
// function that is in itself more than twice. The first is why the numbers stand in the result, the second is told as a cut.
func (c *Component) Question(states int) *Question {
	q := &Question{Functions: c.Functions}
	var locks []int
	for _, l := range c.Locks {
		locks = append(locks, l+1)
	}
	of := Case{Actors: max(2, c.Longest), Objects: max(2, c.Longest), Locks: locks, States: states}
	if c.Reads {
		of.Actors++
	}
	for p := range premises {
		if p == stated && len(c.Reached) == 0 || p != stated && len(c.Entered) == 0 {
			continue
		}
		for _, f := range c.forms() {
			one := of
			one.Again, one.Yields = f.again, f.yields
			one.Known, one.Shares = p != anything, p == together
			one.Begins = slices.Clone(c.Entered)
			switch p {
			case stated:
				one.Begins = slices.Clone(c.Reached)
				if len(c.Starters) > 0 { // which may have ended, or do nothing else
					one.Actors++
				}
			case together:
				one.Repeats = c.Entered
			}
			q.Cases = append(q.Cases, one)
		}
	}
	return q
}
