package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// Arguments that no position binds. A parameter that only a keyword argument binds has no Param op: the body gives it a value that is not fixed.
// The call states the argument's name, and the callee's signature the parameter's, so the value-flow run joins the two. An argument that goes into
// the parameter which gathers the rest is kept where it is not followed.

// unplacedParam notes parameter p of f's signature where no position binds it.
func (f *fnInfo) unplacedParam(p *paramFact) {
	if f.b == nil || f.absent {
		return
	}
	switch k := p.kind; {
	case k == model.ParamKeywordRest, k == model.ParamRest && f.rest == model.NoIndex:
		f.gathers = true
	case k == model.ParamKeywordOnly && p.name != "":
		o := &f.b.Ops
		for i, k := range o.Kind {
			if k != model.OpDefine || int(o.B[i]) >= len(o.Kind) || o.Kind[o.B[i]] != model.OpOpaqueValue || localName(f.b, model.LocalIx(o.A[i])) != p.name {
				continue
			}
			if f.named == nil {
				f.named = map[string]uint32{}
			}
			f.named[p.name] = uint32(o.B[i])
			return
		}
	}
}

func localName(b *model.Body, l model.LocalIx) string {
	if int(l) >= len(b.Locals.Name) {
		return ""
	}
	return symText(b, b.Locals.Name[l])
}

// namedBindings visits what call op i of f gives callee tf that no position binds: argument j (of sh.args) with the op of the parameter it is for, or
// with NoIndex where the parameter that gathers the rest takes it.
func namedBindings(f *fnInfo, i uint32, sh *callShape, tf *fnInfo, shift uint32, visit func(j, op uint32)) {
	if len(tf.named) == 0 && !tf.gathers || sh.invalid != "" || sh.yield || sh.bases {
		return
	}
	placed := map[string]bool{}
	for _, op := range tf.params {
		placed[localName(tf.b, model.LocalIx(tf.b.Ops.A[op]))] = true
	}
	ca := &f.b.CallArgs
	for r, op := range ca.Op {
		if uint32(op) != i || ca.Form[r] != model.ArgKeyword || int(ca.Index[r]) >= len(sh.args) {
			continue
		}
		name := f.b.Keyword(r)
		if at, ok := tf.named[name]; ok {
			visit(ca.Index[r], at)
		} else if tf.gathers && !placed[name] {
			visit(ca.Index[r], model.NoIndex)
		}
	}
	if !tf.gathers {
		return
	}
	for j := shift; j < min(sh.keyword, sh.first, uint32(len(sh.args))); j++ {
		if _, ok := tf.params[j-shift]; !ok {
			visit(j, model.NoIndex)
		}
	}
}

// intoNamed hands argument value x of a call to the parameter of tf that op gives its value, or, NoIndex, to where it is not followed.
func (vf *valueFlow) intoNamed(x int32, tf *fnInfo, op uint32) {
	if op == model.NoIndex {
		vf.flow(x, vf.escTo(model.ReasonNoPointsTo))
		return
	}
	vf.flow(x, vf.v(tf.value(op)))
}

// takesByName reports whether op i of f is what gives a parameter bound by name its value.
func (f *fnInfo) takesByName(i uint32) bool {
	for _, op := range f.named {
		if op == i {
			return true
		}
	}
	return false
}
