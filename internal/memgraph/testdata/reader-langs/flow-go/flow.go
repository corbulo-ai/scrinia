package flow

import "errors"

type Gate struct {
	open  bool
	max   int
	slots int
	grow  float64
}

var errClosed = errors.New("closed")

func release() {}

func (g *Gate) Fill(xs []int) (int, error) {
	defer release()
	if !g.open {
		return 0, errClosed
	}
	n := 0
	for _, x := range xs {
		if x < 0 {
			panic("negative")
		}
		n += x
	}
	if n > g.max {
		g.slots = g.max
	} else {
		g.slots = n
	}
	return n, nil
}

func (g *Gate) Grow(cur int) {
	if cur >= g.max {
		return
	}
	grown := int(float64(cur) * g.grow)
	if grown > g.max {
		grown = g.max
	}
	g.slots = grown
}

func (g *Gate) lock() {}

func (g *Gate) unlock() {}

func (g *Gate) Swap(v int) int {
	g.lock()
	defer g.unlock()
	old := g.slots
	g.slots = v
	return old
}

func (g *Gate) Maybe(c bool) {
	if c {
		defer g.unlock()
	}
	g.slots = 0
}

func (g *Gate) Safe() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errClosed
		}
	}()
	if g.max < 0 {
		panic("bad")
	}
	g.slots = 1
	return nil
}
