package across

import "github.com/corbulo-ai/scrinia/internal/model"

// pathOps are the accesses an access path is stated for and passes through: a field or element read or address.
// writeOps are stated for too, the write's own field or key its last step, but end a chain: a write yields no value.
var (
	pathOps = map[model.OpKind]bool{model.OpFieldRead: true, model.OpAddrField: true, model.OpElemRead: true,
		model.OpAddrElem: true}
	writeOps = map[model.OpKind]bool{model.OpFieldWrite: true, model.OpElemWrite: true}
	// fieldOps are the path ops whose step is a field (B its symbol); the others' step is an element (B its key)
	fieldOps = map[model.OpKind]bool{model.OpFieldRead: true, model.OpAddrField: true, model.OpFieldWrite: true}
)

// recordPaths states, per field or element read, address or write op, its access path (model.AcrossAccessPaths): the chain of
// such ops below it down to the first value of another kind, its root, and the steps from the root outward, a field
// by its name and an element by its key operand. The chain is read once per op through its own base, which is an
// earlier op or a derived value, so the work is the chain's length.
func (a *fn) recordPaths(x *model.AcrossFacts) {
	o := &a.b.Ops
	p := &x.Paths
	nops := uint32(len(o.Kind))
	type step struct {
		field model.StrIx
		key   uint32
	}
	for i := range o.Kind {
		a.w.Add(1)
		if !pathOps[o.Kind[i]] && !writeOps[o.Kind[i]] {
			continue
		}
		var steps []step
		v, ok := uint32(i), true
		for v < nops && (pathOps[o.Kind[v]] || v == uint32(i) && writeOps[o.Kind[v]]) {
			a.w.Add(1)
			if o.A[v] == model.NoOperand || o.B[v] == model.NoOperand {
				ok = false // an access with no base, or naming no field or key: no path
				break
			}
			if fieldOps[o.Kind[v]] {
				s := uint32(o.B[v])
				if s >= uint32(len(a.b.Syms.Name)) || a.b.Syms.Name[s] == model.NoStr {
					ok = false // a field op naming no field: no path
					break
				}
				steps = append(steps, step{field: a.strs.Intern(a.b.Strings.At(a.b.Syms.Name[s])), key: model.NoIndex})
			} else {
				steps = append(steps, step{field: model.NoStr, key: uint32(o.B[v])})
			}
			v = uint32(o.A[v])
		}
		if !ok || v < nops && o.Kind[v] == model.OpAddrLocal {
			continue // a local's storage is no value of the body
		}
		p.Op = append(p.Op, model.OpIx(i))
		p.Root = append(p.Root, v)
		p.Fields = append(p.Fields, model.Span{Off: uint32(len(p.Field)), N: uint32(len(steps))})
		for k := len(steps) - 1; k >= 0; k-- {
			a.w.Add(1)
			p.Field, p.Key = append(p.Field, steps[k].field), append(p.Key, steps[k].key)
		}
	}
}
