package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Promises. An async function returns a promise its return settles (the translation calls the language's own resolve),
// and who awaits it gets the value: { handle } from `const o = await setup()` is the object setup made. The promise is a
// container: the call that settles it is its creation, what it is fulfilled with its elements. An await takes them.
//
// A promise settled with a promise adopts it, so what it is fulfilled with is never a promise the run knows.
//
// Only a promise one argument settles is known (settledWith). Any other a library makes (new Promise, Promise.all, a
// then's) is what a library call's result is: open.

// settledWith is the operand of library call op i of f whose value the object it returns holds as its element, where the
// rule says that nothing else gets there: Promise.resolve's argument, or what that argument is fulfilled with.
func settledWith(f *fnInfo, i uint32) (slot uint32, ok bool) {
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, i)
	slot = model.NoIndex
	for n := lo; n < hi; n++ {
		if l.End[n] != model.EndResult || l.Flags[n]&model.LibPartElem == 0 {
			continue
		}
		from := l.From[n]
		if l.To[n] != 0 || l.Pass[n] != model.PassValue && l.Pass[n] != model.PassElement || from < 3 || l.MemberPart(n) ||
			slot != model.NoIndex && slot != from {
			return 0, false
		}
		slot, ok = from, ok || l.Pass[n] == model.PassValue
	}
	return slot, ok
}

// settle handles call op i of f, which runs code outside the repository, when it makes a promise settled with one of its
// arguments: its value is that promise. False leaves the call to the caller.
func (vf *valueFlow) settle(f *fnInfo, i uint32) bool {
	if f.x == nil {
		return false
	}
	slot, ok := settledWith(f, i)
	if !ok {
		return false
	}
	n := f.value(i)
	if _, open := rowOpen(vf.gr, n); open {
		return false // another function may run there
	}
	vf.anonOutside(f, i, model.ReasonOutsideCode)
	vf.promises[n] = true
	vf.containerAt(n)
	vf.add(vf.v(n), n)
	vf.watchContents(f, i, vfAdopt, vfElems, vf.contents(n, vfElems), vf.operand(f, i, slot))
	return true
}

// adopt carries creation c, which a promise is settled with or an await is given, to what that gives: a promise's
// elements, anything else itself. Of an object whose class is not read here it is not known that it has no then.
func (vf *valueFlow) adopt(s *vfSite, c uint32) {
	switch {
	case vf.promises[c]:
		vf.flow(vf.contents(c, vfElems), s.peer)
	case c == vfNil || vf.fnValue(c) || vf.props.literals[c] || c < vfHeld && vf.containers[c]:
		vf.add(s.peer, c)
	default:
		vf.add(s.peer, c)
		vf.setOpen(s.peer, model.ReasonOutsideCode)
	}
}
