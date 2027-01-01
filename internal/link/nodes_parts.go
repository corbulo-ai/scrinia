package link

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// partReader maps the merged structures' range parts on demand, each once.
type partReader struct {
	ctx   context.Context
	rd    store.Reader
	m     *Merged
	views map[[2]int]*portionView
	// nominal is what its nominal readers read (nominalReader)
	nominal *nominalRead
}

func newPartReader(ctx context.Context, rd store.Reader, m *Merged) *partReader {
	return &partReader{ctx: ctx, rd: rd, m: m, views: map[[2]int]*portionView{}}
}

// at returns the part of structure s holding key k: its view (nil when no part holds the key) or its absent reason.
func (pr *partReader) at(s structure, k model.KeyHash) (*portionView, model.Reason, error) {
	i := pr.m.part(s, k)
	if i < 0 {
		return nil, model.ReasonInvalid, nil
	}
	if r := pr.m.Absent[s][i]; r != model.ReasonInvalid {
		return nil, r, nil
	}
	if v, ok := pr.views[[2]int{int(s), i}]; ok {
		return v, model.ReasonInvalid, nil
	}
	v, err := openPortions(pr.ctx, pr.rd, pr.m.Parts[s][i])
	if err != nil {
		return nil, model.ReasonInvalid, err
	}
	pr.views[[2]int{int(s), i}] = v
	return v, model.ReasonInvalid, nil
}

// methodRun is the method-posting run of (match key, signature key): the rows of its posting key and of the match
// key's generic run (genericPostingKey); either part's absence makes the run's rows unknown.
func (pr *partReader) methodRun(match string, sig model.KeyHash) (postingRun, error) {
	var r postingRun
	for _, k := range []model.KeyHash{postingKey(match, sig), genericPostingKey(match)} {
		v, absent, err := pr.at(structMethods, k)
		if err != nil {
			return postingRun{}, err
		}
		if v == nil {
			if absent != model.ReasonInvalid {
				return postingRun{absent: absent}, nil
			}
			continue
		}
		lo, hi := store.KeyRange{Prefix: k, Depth: uint8(8 * len(k))}.Rows(v.methods.Key)
		if r.p == nil && k == postingKey(match, sig) {
			r.p, r.lo, r.hi = v.methods, lo, hi
		} else {
			r.g, r.glo, r.ghi = v.methods, lo, hi
		}
	}
	return r, nil
}

// run is the method-posting run of posting key k alone.
func (pr *partReader) run(k model.KeyHash) (postingRun, error) {
	v, absent, err := pr.at(structMethods, k)
	if err != nil || v == nil {
		return postingRun{absent: absent}, err
	}
	lo, hi := store.KeyRange{Prefix: k, Depth: uint8(8 * len(k))}.Rows(v.methods.Key)
	return postingRun{p: v.methods, lo: lo, hi: hi}, nil
}

// methodDigest is what a key holds of the method-posting run of k.
func (pr *partReader) methodDigest(k model.KeyHash) ([]byte, error) {
	v, absent, err := pr.at(structMethods, k)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return []byte("postings absent " + absent.String()), nil
	}
	lo, hi := store.KeyRange{Prefix: k, Depth: uint8(8 * len(k))}.Rows(v.methods.Key)
	d := rowsDigest(v, structMethods, lo, hi)
	return d[:], nil
}

// called reports whether some unit calls through the interface-method node of key k (a RequestCalled row of the
// merged node requests), or why that is unknown (the request range part is absent).
func (pr *partReader) called(k model.KeyHash) (bool, model.Reason, error) {
	v, absent, err := pr.at(structRequests, k)
	if err != nil || v == nil {
		return false, absent, err
	}
	lo, hi := store.KeyRange{Prefix: k, Depth: uint8(8 * len(k))}.Rows(v.reqs.Key)
	for i := lo; i < hi; i++ {
		if v.reqs.Kind[i] == model.RequestCalled {
			return true, model.ReasonInvalid, nil
		}
	}
	return false, model.ReasonInvalid, nil
}

// taken reports whether some unit takes the method of the node of key k as a value (a RequestCalled row under
// takenNodeKey(k)); an unknown status (the request range part is absent) counts as taken, so no candidate's caller
// set is closed by it.
func (pr *partReader) taken(k model.KeyHash) (bool, error) {
	t, absent, err := pr.called(takenNodeKey(k))
	return t || absent != model.ReasonInvalid, err
}

// status is whether the node of key k is called (an unknown call status, its request part absent, counts as called:
// the node's caller rows are kept; a node whose method is taken is called) and whether its method is taken.
func (pr *partReader) status(k model.KeyHash) (called, taken bool, err error) {
	c, absent, err := pr.called(k)
	if err != nil {
		return false, false, err
	}
	if taken, err = pr.taken(k); err != nil {
		return false, false, err
	}
	return c || absent != model.ReasonInvalid || taken, taken, nil
}

// calledDigest is what a key holds of whether the node of key k is called and whether its method is taken as a value.
func (pr *partReader) calledDigest(k model.KeyHash) ([]byte, error) {
	c, absent, err := pr.called(k)
	if err != nil {
		return nil, err
	}
	t, err := pr.taken(k)
	if err != nil {
		return nil, err
	}
	return []byte(fmt.Sprintf("called %v %v taken %v", c, absent, t)), nil
}

func (pr *partReader) close() error {
	var errs []error
	for _, v := range pr.views {
		errs = append(errs, v.close())
	}
	return errors.Join(errs...)
}

// hierPosting is one merged hierarchy-posting row as a virtual node reads it.
type hierPosting struct {
	kind   model.HierarchyKind
	id     unitID
	sub    model.KeyHash
	owner  model.KeyHash
	noBody bool
	hides  bool
	reason model.Reason
	order  uint32
	tkey   model.KeyHash
}

// hierarchyRows are the merged hierarchy postings of key k; absent is the reason their part is missing.
func (pr *partReader) hierarchyRows(k model.KeyHash) (rows []hierPosting, absent model.Reason, err error) {
	v, absent, err := pr.at(structHierarchy, k)
	if err != nil || v == nil {
		return nil, absent, err
	}
	p := v.hier
	lo, hi := store.KeyRange{Prefix: k, Depth: uint8(8 * len(k))}.Rows(p.Key)
	for i := lo; i < hi; i++ {
		rows = append(rows, hierPosting{kind: p.Kind[i], id: unitAt(&p.Units, &p.Strings, p.Unit[i]), sub: p.Sub[i], owner: p.Owner[i],
			noBody: p.NoBody[i] != 0, hides: p.Hides[i] != 0, reason: p.Reason[i], order: p.Order[i], tkey: p.TypeKey[i]})
	}
	return rows, model.ReasonInvalid, nil
}

// virtualNode builds the virtual node n of class's method target from the hierarchy postings: its
// candidates are target when it has a body, and every method replacing it (through any chain of overrides) that a
// class in class's subtree (class itself, or a class inheriting from it at any depth) declares with a body — never a
// sibling's. The set is closed only when no class of the subtree can be extended from outside (each one's
// completeness row closed), no class of the generation whose code can name class has a base computed at run time
// (it may inherit from class), no class of the subtree has its value taken (a keyed HierarchyComputed row,
// classTaken), no method an instance of the subtree may run (target, the subtree's overrides) is replaced at run time
// (a method-keyed HierarchyComputed row, memberReplaced), no hierarchy part is absent, no class of the subtree hides
// the target's accessor half (a member declaring only the other half: a Hides override row) and the site states it
// closed; else Open with the first reason: the absent part's, OutsideCode, DynamicCode, UsedAsValue, the replaced method's,
// AccessorHalfHidden, the site's; else, last, the reason of a unit whose code the index does not see and that can name
// class (HierarchyHidden: a syntax gap that may hold a class declaration; hiddenReason, sameLanguage). Each
// class, method and override is read once (the declarations are finite; a cyclic chain the type checker rejects is
// met once).
//
// Which code can name class (lib: whether a unit is a library slice's): a library's code names no repository class —
// a repository class reaches it only as a value the repository takes (its class-taken row opens the node), and a
// repository class code outside the repository can name is Open OutsideCode by its own completeness row — so a
// computed base in a library unit (zero-keyed) opens the node of a library class only. Holding a library then never
// opens a repository class's node that is closed without it; the same holds of a library unit's hidden code. A class
// whose own row is not read (its part absent) is Open for that reason. mods states which units are a library's and
// each unit's language.
func (pr *partReader) virtualNode(n nodeRef, class, target model.KeyHash, mods *modules, work *int64) (builtNode, error) {
	lib := mods.library
	b := builtNode{ref: n, called: true}
	var absent, outside, computed, taken model.Reason
	rows := func(k model.KeyHash) ([]hierPosting, error) {
		rs, a, err := pr.hierarchyRows(k)
		if a != model.ReasonInvalid && absent == model.ReasonInvalid {
			absent = a
		}
		*work += int64(len(rs))
		return rs, err
	}
	zero, err := rows(model.KeyHash{})
	if err != nil {
		return b, err
	}
	var computedIn []unitID // the units declaring a class whose base is computed at run time
	for _, r := range zero {
		if r.kind == model.HierarchyComputed {
			computedIn = append(computedIn, r.id)
		}
	}
	// the subtree in breadth-first order, each class's bases within it and its type key (its completeness row's)
	subtree := map[model.KeyHash]bool{class: true}
	order := []model.KeyHash{class}
	bases := map[model.KeyHash][]model.KeyHash{}
	tkey := map[model.KeyHash]model.KeyHash{}
	contract := map[model.KeyHash]bool{}
	repoClass := false      // class's own completeness row is read, and its unit is the repository's
	var named []hierPosting // class's own rows: the units declaring it and its direct subclasses (sameLanguage)
	for q := 0; q < len(order); q++ {
		c := order[q]
		rs, err := rows(c)
		if err != nil {
			return b, err
		}
		if q == 0 {
			named = rs
		}
		for _, r := range rs {
			switch r.kind {
			case model.HierarchyContract:
				if r.sub == c {
					tkey[c] = r.tkey // zero: an interface's row (it extends a class), whose own instances are none
					contract[c] = true
					if c == class {
						repoClass = !lib(r.id)
					}
				}
				if r.reason != model.ReasonInvalid && outside == model.ReasonInvalid {
					outside = r.reason
				}
			case model.HierarchySub:
				bases[r.sub] = append(bases[r.sub], c)
				if !subtree[r.sub] {
					subtree[r.sub] = true
					order = append(order, r.sub)
				}
			case model.HierarchyComputed:
				// c's value is taken (classTaken): a class extending it may be made where the value goes
				if taken == model.ReasonInvalid {
					taken = r.reason
				}
			case model.HierarchyInvalid, model.HierarchyMethod, model.HierarchyOverride, model.HierarchyBase,
				model.HierarchyMember, model.HierarchySlot, model.HierarchyImpl, model.HierarchyHidden, model.HierarchyBefore:
			}
		}
	}
	for _, id := range computedIn {
		if !repoClass || !lib(id) {
			computed = model.ReasonDynamicCode
			break
		}
	}
	admits := sameLanguage(named, mods.langs)
	unseen := hiddenReason(zero, func(id unitID) bool { return (!repoClass || !lib(id)) && (admits == nil || admits(id)) })
	// the methods of the chain from target, in the order met, and what each class declares in it
	var methods []hierPosting // target (its own row) and every override with a body a class of the subtree declares
	declares := map[model.KeyHash][]hierPosting{}
	hidden, replaced := model.ReasonInvalid, model.ReasonInvalid
	seen := map[model.KeyHash]bool{target: true}
	ran := map[model.KeyHash]bool{target: true} // the methods an instance of the subtree may run: target and the subtree's overrides
	queue := []model.KeyHash{target}
	for len(queue) > 0 {
		m := queue[0]
		queue = queue[1:]
		rs, err := rows(m)
		if err != nil {
			return b, err
		}
		for _, r := range rs {
			switch r.kind {
			case model.HierarchyMethod:
				if m == target && !r.noBody {
					methods = append(methods, r)
				}
			case model.HierarchyComputed:
				// m is replaced at run time (memberReplaced): an instance running it may run what was stored
				if ran[m] && replaced == model.ReasonInvalid {
					replaced = r.reason
				}
			case model.HierarchyOverride:
				if r.hides {
					if subtree[r.owner] {
						hidden = model.ReasonAccessorHalfHidden // the owner's instances run no code here: no candidate stands for them
						declares[r.owner] = append(declares[r.owner], r)
					}
					continue
				}
				if seen[r.sub] {
					continue
				}
				seen[r.sub] = true
				queue = append(queue, r.sub)
				if subtree[r.owner] {
					ran[r.sub] = true
					declares[r.owner] = append(declares[r.owner], r)
					if !r.noBody {
						methods = append(methods, r)
					}
				}
			case model.HierarchyInvalid, model.HierarchyContract, model.HierarchySub, model.HierarchyBase,
				model.HierarchyMember, model.HierarchySlot, model.HierarchyImpl, model.HierarchyHidden, model.HierarchyBefore:
			}
		}
	}
	b.cands = virtualCands(class, target, order, bases, tkey, contract, declares, methods)
	for _, why := range []model.Reason{absent, outside, computed, taken, replaced, hidden, n.reason, unseen} {
		if why != model.ReasonInvalid {
			b.ref.compl, b.ref.reason = model.CompletenessOpen, why
			return b, nil
		}
	}
	b.ref.compl, b.ref.reason = model.CompletenessClosedSet, model.ReasonInvalid
	return b, nil
}
