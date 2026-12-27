package memgraph

import (
	"encoding/binary"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// holdWays are all the ways from an object to the one below it that was written, as one graph: each step leads to the
// ways from there. Equal ones are one (holdTable), so an object held under two members at each of n levels has n of them
// and not 2^n ways, and a cell names them all.
type holdWays struct {
	id    uint32
	end   bool // the object itself is the written one
	steps []holdEdge
	types map[model.KeyHash]bool // the holders entered on any of the ways
	text  string                 // see holdTable.textOf
}

type holdEdge struct {
	step holdStep
	to   *holdWays
}

// holdTable holds each distinct holdWays of a question once.
type holdTable struct {
	byKey  map[string]*holdWays
	byText map[string]*holdWays
	made   int64 // the heap the ways, their keys and their texts hold, added as each is made (bytes)
}

// bytes is what the table holds.
func (t *holdTable) bytes() int64 { return t.made + mapBytes(t.byKey) + mapBytes(t.byText) }

func newHoldTable() *holdTable {
	return &holdTable{byKey: map[string]*holdWays{}, byText: map[string]*holdWays{}}
}

// of is the one holdWays of end and steps, by the steps' texts; nil where there is no way.
func (t *holdTable) of(end bool, steps map[string]*holdWays) *holdWays {
	if !end && len(steps) == 0 {
		return nil
	}
	key := []byte{0}
	if end {
		key[0] = 1
	}
	order := slices.Sorted(maps.Keys(steps))
	for _, s := range order {
		key = binary.BigEndian.AppendUint32(append(key, s...), steps[s].id)
	}
	if w, ok := t.byKey[string(key)]; ok {
		return w
	}
	w := &holdWays{id: uint32(len(t.byKey)), end: end, types: map[model.KeyHash]bool{}}
	for _, s := range order {
		e := holdEdge{holdStepOf(s), steps[s]}
		w.steps = append(w.steps, e)
		w.types[e.step.holder] = true
		maps.Copy(w.types, e.to.types)
	}
	t.byKey[string(key)] = w
	t.made += capacity.AllocBytes(capacity.SizeOf[holdWays]()) + sliceHeld(w.steps) + mapBytes(w.types) + capacity.AllocBytes(int64(len(key)))
	return w
}

// written are the ways of the written object itself.
func (t *holdTable) written() *holdWays { return t.of(true, nil) }

// below is w without the written object at its start: what is left to enter.
func (t *holdTable) below(w *holdWays) *holdWays {
	steps := map[string]*holdWays{}
	for _, e := range w.steps {
		steps[holdText(e.step)] = e.to
	}
	return t.of(false, steps)
}

// join is the ways of a and of b; either may be nil.
func (t *holdTable) join(a, b *holdWays) *holdWays {
	if a == nil || a == b {
		return b
	}
	if b == nil {
		return a
	}
	steps := map[string]*holdWays{}
	for _, w := range []*holdWays{a, b} {
		for _, e := range w.steps {
			k := holdText(e.step)
			steps[k] = t.join(steps[k], e.to)
		}
	}
	return t.of(a.end || b.end, steps)
}

// after is w going on by the ways rest from each written object of w. A step into a member of a type the ways below it
// enter again is left out, and whole is false.
func (t *holdTable) after(w, rest *holdWays) (out *holdWays, whole bool) {
	type answer struct {
		w     *holdWays
		whole bool
	}
	done := map[*holdWays]answer{}
	var from func(w *holdWays) answer
	from = func(w *holdWays) answer {
		if a, ok := done[w]; ok {
			return a
		}
		a := answer{whole: true}
		steps := map[string]*holdWays{}
		for _, e := range w.steps {
			b := from(e.to)
			a.whole = a.whole && b.whole
			switch {
			case b.w == nil:
			case b.w.types[e.step.holder]:
				a.whole = false
			default:
				steps[holdText(e.step)] = b.w
			}
		}
		a.w = t.of(false, steps)
		if w.end {
			a.w = t.join(a.w, rest)
		}
		done[w] = a
		return a
	}
	a := from(w)
	return a.w, a.whole
}

// textOf is w as a cell names it (cellKey.way): each of its nodes after those its steps lead to, w last: whether it is an
// end, the number of its steps, and each step with the place of the node it leads to.
func (t *holdTable) textOf(w *holdWays) string {
	if w.text != "" {
		return w.text
	}
	var out []byte
	at := map[*holdWays]uint32{}
	var put func(w *holdWays)
	put = func(w *holdWays) {
		if _, ok := at[w]; ok {
			return
		}
		for _, e := range w.steps {
			put(e.to)
		}
		at[w] = uint32(len(at))
		end := byte(0)
		if w.end {
			end = 1
		}
		out = binary.BigEndian.AppendUint32(append(out, end), uint32(len(w.steps)))
		for _, e := range w.steps {
			out = binary.BigEndian.AppendUint32(append(out, holdText(e.step)...), at[e.to])
		}
	}
	put(w)
	w.text = string(out)
	t.byText[w.text] = w
	t.made += capacity.AllocBytes(int64(len(w.text)))
	return w.text
}

// read is the holdWays text names; nil where it names none.
func (t *holdTable) read(text string) *holdWays {
	if w, ok := t.byText[text]; ok {
		return w
	}
	var nodes []*holdWays
	for b := []byte(text); len(b) > 0; {
		if len(b) < 5 || b[0] > 1 {
			return nil
		}
		end, n := b[0] == 1, uint64(binary.BigEndian.Uint32(b[1:5]))
		b = b[5:]
		size := uint64(holdStepBytes + 4)
		if uint64(len(b)) < n*size {
			return nil
		}
		steps := map[string]*holdWays{}
		for range n {
			to := binary.BigEndian.Uint32(b[holdStepBytes:size])
			if uint64(to) >= uint64(len(nodes)) {
				return nil
			}
			steps[string(b[:holdStepBytes])] = nodes[to]
			b = b[size:]
		}
		w := t.of(end, steps)
		if w == nil {
			return nil
		}
		nodes = append(nodes, w)
	}
	if len(nodes) == 0 {
		return nil
	}
	w := nodes[len(nodes)-1]
	if t.textOf(w) != text {
		return nil // another text of the same ways
	}
	return w
}
