package solidity

// headerIndex is a file's header facts by the names bodies and resolution ask about them, built once per file:
// each name reads its few facts, never every contract, function or type of the file.
type headerIndex struct {
	contracts map[string]int      // the first contract of each name
	funcs     map[[2]string][]int // the functions of each (owner, name), in order
	types     map[[2]string]int   // the first type of each (owner, name)
}

// indexOf is file's header index (nil when the file has no header). Before newPlan is done it is built on first
// use (newPlan runs on one goroutine); newPlan builds every file's before it freezes the plan, so units running
// concurrently only read the map.
func (p *plan) indexOf(file int) *headerIndex {
	if x, ok := p.hx[file]; ok || p.frozen {
		return x
	}
	h := p.headers[file]
	if h == nil {
		return nil
	}
	x := &headerIndex{contracts: map[string]int{}, funcs: map[[2]string][]int{}, types: map[[2]string]int{}}
	for i := range h.Contracts {
		p.headerReads.Add(1)
		if _, ok := x.contracts[h.Contracts[i].Name]; !ok {
			x.contracts[h.Contracts[i].Name] = i
		}
	}
	for i := range h.Funcs {
		p.headerReads.Add(1)
		k := [2]string{h.Funcs[i].Owner, h.Funcs[i].Name}
		x.funcs[k] = append(x.funcs[k], i)
	}
	for i := range h.Types {
		p.headerReads.Add(1)
		k := [2]string{h.Types[i].Owner, h.Types[i].Name}
		if _, ok := x.types[k]; !ok {
			x.types[k] = i
		}
	}
	if p.hx == nil {
		p.hx = map[int]*headerIndex{}
	}
	p.hx[file] = x
	return x
}
