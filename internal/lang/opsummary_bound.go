package lang

import "github.com/corbulo-ai/scrinia/internal/model"

// A captured variable bound once holds one value (SummaryCode.Bound): the front end establishes that it is written
// exactly once, by code that runs before the callable capturing it is made, and by nothing else. A reading of the
// callable then starts with that value in the capture's cell. The value is what the declaring code (the capture's
// Owner) leaves in the variable: Owner's body is read once, quietly (it records no row of any summary: running it is
// not a call of the summarised callable), with its own bound captures, and the variable's cell is taken. Each
// reading of a capturing callable gets its own copy of the cell and of the cells the value's closures reach, so no
// reading changes what another one starts from.

// boundCell is a fresh cell holding the value of capture position pos of code when it is bound once; nil when it
// is not (or while its Owner is being read: a value not established yet).
func (z *OpSummarizer) boundCell(code *SummaryCode, pos uint32) (*sumValue, error) {
	c, ok := code.Bound[pos]
	if !ok || c.Owner == nil || c.Owner.Body == nil {
		return nil, nil
	}
	v, ok := z.bound[c]
	if !ok {
		if z.binding[c] {
			return nil, nil
		}
		z.binding[c] = true
		var err error
		v, err = z.readBound(c)
		delete(z.binding, c)
		if err != nil {
			return nil, err
		}
		z.bound[c] = v
	}
	if v == nil {
		return nil, nil
	}
	return copyCell(v, map[*sumValue]*sumValue{}), nil
}

// readBound reads capture c's Owner and returns the cell of the variable (nil when Owner declares no such local).
func (z *OpSummarizer) readBound(c SummaryCapture) (*sumValue, error) {
	fr := &sumFrame{z: z, sumAcc: newSumAcc(c.Owner), code: c.Owner, body: c.Owner.Body, quiet: true}
	if err := fr.run(); err != nil {
		return nil, err
	}
	if int(c.Local) >= len(fr.locals) {
		return nil, nil
	}
	return fr.locals[c.Local], nil
}

// copyCell copies cell v and, through the closures it may be, every cell they capture (seen: the copies made).
func copyCell(v *sumValue, seen map[*sumValue]*sumValue) *sumValue {
	if c, ok := seen[v]; ok {
		return c
	}
	c := &sumValue{}
	seen[v] = c
	c.grow(*v, model.HowCopy)
	c.fns = make([]sumFn, len(v.fns))
	for i, g := range v.fns {
		g.captures = append([]*sumValue(nil), g.captures...)
		for k, cap := range g.captures {
			g.captures[k] = copyCell(cap, seen)
		}
		c.fns[i] = g
	}
	return c
}
