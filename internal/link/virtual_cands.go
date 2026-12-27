package link

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// virtualCands are a virtual node's candidates, one row per (method, class of the subtree whose instances run it),
// the row's implementer the class's type key (DispatchCandidates.Recv): a narrowed call's types select by it. An
// instance of class X runs the method X declares in the chain from target, else the one its nearest base in the
// subtree runs, else (the subtree's root) target. A declaration without a body emits no code (an abstract member):
// the instance runs what is above it. A member hiding the target's accessor half runs no code there. A class with
// several bases in the subtree runs every method its bases run. An interface extending a class (its completeness row
// carries no type key) has no instance of its own and stands for none. A method some class of the subtree with no
// completeness row runs (a class written without a name) has no implementer row a narrowed
// type could be matched against, so it is stored with none, as a method no class runs: a narrowed call's types
// neither select nor exclude it (memgraph's narrowedTypes), so the call may run it.
func virtualCands(class, target model.KeyHash, order []model.KeyHash, bases map[model.KeyHash][]model.KeyHash,
	tkey map[model.KeyHash]model.KeyHash, contract map[model.KeyHash]bool, declares map[model.KeyHash][]hierPosting, methods []hierPosting) []nodeCand {
	// runs is what an instance of class x runs. The chain is walked with an explicit stack (its depth
	// is the class hierarchy's): a class is assembled once every base it inherits from is; a base on the stack is
	// a cyclic chain the type checker rejects and contributes nothing.
	memo := map[model.KeyHash][]model.KeyHash{}
	own := func(x model.KeyHash) ([]model.KeyHash, bool) {
		var out []model.KeyHash
		found := false
		for _, d := range declares[x] {
			switch {
			case d.hides:
				found = true
			case !d.noBody:
				found = true
				if !slices.Contains(out, d.sub) {
					out = append(out, d.sub)
				}
			}
		}
		return out, found
	}
	runs := func(root model.KeyHash) []model.KeyHash {
		if r, ok := memo[root]; ok {
			return r
		}
		type frame struct {
			x    model.KeyHash
			next int // the next base of x to visit
		}
		stack := []frame{{x: root}}
		on := map[model.KeyHash]bool{root: true}
		for len(stack) > 0 {
			f := &stack[len(stack)-1]
			out, found := own(f.x)
			if !found && f.next < len(bases[f.x]) {
				b := bases[f.x][f.next]
				f.next++
				if _, done := memo[b]; !done && !on[b] {
					on[b] = true
					stack = append(stack, frame{x: b})
				}
				continue
			}
			if !found {
				if f.x == class {
					out = append(out, target)
				}
				for _, base := range bases[f.x] {
					for _, m := range memo[base] { // a base still on the stack has no entry: a cycle contributes nothing
						if !slices.Contains(out, m) {
							out = append(out, m)
						}
					}
				}
			}
			memo[f.x] = out
			delete(on, f.x)
			stack = stack[:len(stack)-1]
		}
		return memo[root]
	}
	byMethod := map[model.KeyHash][]model.KeyHash{}
	untyped := map[model.KeyHash]bool{}
	for _, x := range order {
		k := tkey[x]
		if contract[x] && k == (model.KeyHash{}) {
			continue // an interface extending a class: no instance is of it alone
		}
		for _, m := range runs(x) {
			if k != (model.KeyHash{}) {
				byMethod[m] = append(byMethod[m], k)
			} else {
				untyped[m] = true
			}
		}
	}
	var cs candSet
	for _, m := range methods {
		impls := byMethod[m.sub]
		if untyped[m.sub] || len(impls) == 0 {
			cs.add(nodeCand{id: m.id, key: m.sub})
			continue
		}
		for _, k := range impls {
			cs.add(nodeCand{id: m.id, key: m.sub, impl: k})
		}
	}
	return cs.out
}
