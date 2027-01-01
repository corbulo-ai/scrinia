package link

import (
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// nominalRequest builds the node of nominal request q of r.
// langs are the languages of the generation's units (unitLangs).
func (pr *partReader) nominalRequest(r *model.NodeRequests, q int, langs map[unitID]model.LanguageID, work *int64) (builtNode, error) {
	kind := model.DispatchVirtual
	if r.Kind[q] == model.RequestNominal {
		kind = model.DispatchInterface
	}
	n := nodeRef{kind: kind, key: r.Key[q], pkg: optAt(&r.Strings, r.Pkg[q]), typ: optAt(&r.Strings, r.Type[q]),
		name: optAt(&r.Strings, r.Name[q]), match: optAt(&r.Strings, r.Match[q]), compl: r.Compl[q], reason: r.Reason[q]}
	return pr.nominalNode(n, r.Kind[q] == model.RequestNominalSuper, r.Class[q], r.Target[q], langs, work)
}

// nominalNode builds the node n of a call naming member target through nominal class cls (model.DeclNominal) from the
// hierarchy postings, generation-wide. Target's own member row gives its match key and owner. A type's
// linearisation is C3 over its HierarchyBase rows (the language's precedence, most specific first), each type's
// read once. Its candidates are, per instance (a type of cls's subtree, cls included, that is instantiated itself)
// the member its linearisation gives for target's slot — the first type in it declaring a member of the match key,
// after cls in a super call — and, per implementation of target's owner (HierarchyImpl) when the owner is in the
// subtree and the call is no super call, the implementation's member of target's name, else target itself (a
// default body). A member without a body is no candidate.
//
// The set is closed only when it is all known: Open with the first reason of an absent hierarchy part, a type of the
// subtree that code outside the repository can name (OutsideCode: it may declare a subtype), a base whose own bases
// and members are not known, a linearisation C3 cannot form (TypeCheckError: the language refuses the type), two
// members of one type in one slot (NotBuilt: overloads the match key does not tell apart), a class whose own
// linearisation does not name target (MissingType: the language's choice and the declarations disagree), or the
// site's; else, last, the reason of a unit whose code may declare what the index does not see and can name cls
// (HierarchyHidden: an unexpanded macro, a syntax gap; nominalReader.openHidden), a fact of another unit that the
// node's own reasons, when it has any, state first.
func (pr *partReader) nominalNode(n nodeRef, super bool, cls, target model.KeyHash, langs map[unitID]model.LanguageID, work *int64) (builtNode, error) {
	return buildNominal(pr.nominalReader(langs, work), n, super, cls, target)
}

// buildNominal is nominalNode over the rows r reads.
func buildNominal(r *nominalReader, n nodeRef, super bool, cls, target model.KeyHash) (builtNode, error) {
	b := builtNode{ref: n, called: true}
	var cs candSet
	finish := func() (builtNode, error) {
		b.cands = cs.out
		for _, why := range []model.Reason{r.why, n.reason, r.hidden} {
			if why != model.ReasonInvalid {
				b.ref.compl, b.ref.reason = model.CompletenessOpen, why
				return b, r.err
			}
		}
		b.ref.compl, b.ref.reason = model.CompletenessClosedSet, model.ReasonInvalid
		return b, r.err
	}
	var match, owner model.KeyHash
	var tNoBody bool
	var tID unitID
	found := false
	for _, x := range r.at(target) {
		if x.kind == model.HierarchyMember {
			match, owner, tNoBody, tID, found = x.sub, x.owner, x.noBody, x.id, true
			break
		}
	}
	library, stated := false, false
	switch {
	case found:
	case n.match != "" && (!r.repoType(cls) || target == statedTarget(n.match)):
		// a library's member (model.SymNominal, a catalogued callback's method): no row of the generation declares
		// it; its slot is the one the language states (any one of its slots: a subtype's member that replaces it
		// fills them all), and its own body is the library's, no candidate here. Called through a repository
		// class (a callback on an operand of the class's type, its target the stated slots' own key: link
		// nominalCallback), the class's own instances run it too.
		first, _, _ := strings.Cut(n.match, "\n")
		match, owner, tNoBody, stated, library = statedMatch(first), cls, true, true, !r.repoType(cls)
	default:
		r.open(model.ReasonMissingType)
		return finish()
	}
	r.openHidden(cls)       // a unit's code the index does not see may declare a subtype or an implementation
	var after model.KeyHash // a super call starts after cls
	if super {
		after = cls
	}
	if m, ok := r.resolve(cls, after, match); !stated && (!ok || m.sub != target) {
		r.open(model.ReasonMissingType)
	}
	// the subtree of cls: its instances and their completeness
	subtree := []model.KeyHash{cls}
	in := map[model.KeyHash]bool{cls: true}
	mixed, instances := false, false // cls is a module of a language that mixes them in (DeclMixesIn); one of its types has instances
	for k := 0; k < len(subtree); k++ {
		c := subtree[k]
		instance := true
		var impl model.KeyHash // the type key of c's instances: zero where its completeness row states none
		for _, x := range r.at(c) {
			switch x.kind {
			case model.HierarchyContract:
				if x.reason != model.ReasonInvalid {
					r.open(x.reason)
				}
				instance = instance && !x.noBody
				impl = x.tkey
				mixed = mixed || c == cls && x.order != 0 && x.noBody
			case model.HierarchySub:
				if x.reason != model.ReasonInvalid {
					r.open(x.reason) // a subtype the language does not establish
				}
				if !in[x.sub] {
					in[x.sub] = true
					subtree = append(subtree, x.sub)
				}
			case model.HierarchyInvalid, model.HierarchyMethod, model.HierarchyOverride, model.HierarchyComputed, model.HierarchyBase,
				model.HierarchyMember, model.HierarchySlot, model.HierarchyImpl, model.HierarchyHidden, model.HierarchyBefore:
			}
		}
		if !instance || library && c == cls { // a library type's own instances are outside code's (the node is Open)
			continue
		}
		instances = true
		switch m, ok := r.resolve(c, after, match); {
		case ok && !m.noBody:
			cs.add(nodeCand{id: m.id, key: m.sub, impl: impl})
		case ok:
			// an instance whose linearisation gives the slot's member without a body runs one the slot key does not
			// tell (Java: a base's method of other erased parameters, implementing it through a bridge)
			r.open(model.ReasonMissingType)
		}
	}
	if mixed && !instances {
		// no class of the program has the module: one that code outside mixes it into runs what the module's own order gives, unless it has
		// a method of the name itself
		if m, ok := r.resolve(cls, after, match); ok && !m.noBody {
			cs.add(nodeCand{id: m.id, key: m.sub})
			r.open(model.ReasonOutsideCode)
		}
	}
	if !super && in[owner] {
		byName := memberMatch(n.name, model.KeyHash{})
		for _, x := range r.at(owner) {
			if x.kind != model.HierarchyImpl {
				continue
			}
			if x.reason != model.ReasonInvalid {
				r.open(x.reason) // an implementation the language does not establish
			}
			ms := r.slot(x.sub, byName)
			switch {
			case len(ms) > 1:
				r.open(model.ReasonNotBuilt)
			case len(ms) == 1 && !ms[0].noBody:
				cs.add(nodeCand{id: ms[0].id, key: ms[0].sub})
			case len(ms) == 0 && !tNoBody:
				cs.add(nodeCand{id: tID, key: target})
			}
		}
	}
	return finish()
}

// nominalRead is what the nodes of one range read of the type hierarchy, once for all of them: a node is of one class, and the
// classes of a program share their bases (every Rails model linearises the same hundred modules).
type nominalRead struct {
	rows   map[model.KeyHash][]hierPosting
	absent map[model.KeyHash]model.Reason // per key read whose part is absent, the part's reason
	lins   map[model.KeyHash]nominalLin
}

// nominalLin is a type's linearisation with what each node that uses it is opened by: the first reason of an absent part read
// for it, and why its own bases leave it not all known.
type nominalLin struct {
	types       []model.KeyHash
	absent, why model.Reason
	// sure is, for a type whose bases are mixed in (DeclMixesIn), how many of the first types keep their place whatever the bases of those that
	// aren't read: nothing is taken in before what is there already. 0 for any other, all of whose types are open for why
	sure int
}

func newNominalRead() *nominalRead {
	return &nominalRead{rows: map[model.KeyHash][]hierPosting{}, absent: map[model.KeyHash]model.Reason{}, lins: map[model.KeyHash]nominalLin{}}
}

// nominalReader is a reader for one answer over what pr's nominal readers read so far.
func (pr *partReader) nominalReader(langs map[unitID]model.LanguageID, work *int64) *nominalReader {
	if pr.nominal == nil {
		pr.nominal = newNominalRead()
	}
	return &nominalReader{nominalRead: pr.nominal, pr: pr, work: work, langs: langs}
}

// nominalReader reads hierarchy rows by key for one node, charging the work of what was not read before, and computes
// linearisations; the first reason the answer is not all known is kept (why), the first read error stops it (err).
type nominalReader struct {
	*nominalRead
	pr     *partReader
	work   *int64
	langs  map[unitID]model.LanguageID // the generation's units' languages (unitLangs); nil: none known
	why    model.Reason
	hidden model.Reason // the first reason of a hidden unit that can name a type read (openHidden), ranked after why
	err    error
}

// reason is why the answer is not all known: the first reason of the type's own rows, else a hidden unit's.
func (r *nominalReader) reason() model.Reason {
	if r.why != model.ReasonInvalid {
		return r.why
	}
	return r.hidden
}

// openHidden keeps (hidden) the reason of the first unit whose code the index does not see (a HierarchyHidden row)
// that can name nominal type k (hiddenReason, sameLanguage over the rows naming k: k's declaring unit's, a
// subtype's, an implementation's). The reason ranks after the type's own (reason): it opens an answer that is
// otherwise all known, and names a node otherwise open for its own reasons by those.
func (r *nominalReader) openHidden(k model.KeyHash) {
	zero := r.at(model.KeyHash{})
	if r.hidden == model.ReasonInvalid && hiddenReason(zero, nil) != model.ReasonInvalid {
		r.hidden = hiddenReason(zero, sameLanguage(r.at(k), r.langs))
	}
}

// hiddenReason is the reason of the first HierarchyHidden row of zero (the hierarchy rows of the zero key) whose unit
// admits keeps (nil: every unit): code the index does not see there may declare a type, a subtype or a method.
func hiddenReason(zero []hierPosting, admits func(unitID) bool) model.Reason {
	for _, x := range zero {
		if x.kind == model.HierarchyHidden && (admits == nil || admits(x.id)) {
			return x.reason
		}
	}
	return model.ReasonInvalid
}

// sameLanguage admits the hidden units that can name a type the hierarchy rows named name (the type's declaring
// unit's, a subtype's, an implementation's): a unit of the language of one of those units. A type, implementation or
// base is declared in its own language's code, and no language the index reads declares one of another language's
// type (a C file no Java subtype), so hidden code of another language takes no part in the type's hierarchy.
// When no row names the type (a library's type no repository code extends), or a naming unit's language is not
// known, it admits every unit (nil); a hidden unit whose language is not known is admitted: code of the type's
// language may be among it.
func sameLanguage(named []hierPosting, langs map[unitID]model.LanguageID) func(unitID) bool {
	var ls []model.LanguageID
	for _, x := range named {
		l, ok := langs[x.id]
		if !ok {
			return nil
		}
		if !slices.Contains(ls, l) {
			ls = append(ls, l)
		}
	}
	if len(ls) == 0 {
		return nil
	}
	return func(id unitID) bool {
		l, ok := langs[id]
		return !ok || slices.Contains(ls, l)
	}
}

// repoType reports whether type k is a repository's nominal type: one whose completeness row the generation holds.
func (r *nominalReader) repoType(k model.KeyHash) bool {
	for _, x := range r.at(k) {
		if x.kind == model.HierarchyContract {
			return true
		}
	}
	return false
}

func (r *nominalReader) open(why model.Reason) {
	if r.why == model.ReasonInvalid {
		r.why = why
	}
}

// at are the hierarchy rows of key k; a key whose part is absent opens the answer each time it is read.
func (r *nominalReader) at(k model.KeyHash) []hierPosting {
	if rs, ok := r.rows[k]; ok {
		if why := r.absent[k]; why != model.ReasonInvalid {
			r.open(why)
		}
		return rs
	}
	if r.err != nil {
		return nil
	}
	rs, absent, err := r.pr.hierarchyRows(k)
	if err != nil {
		r.err = err
		return nil
	}
	if absent != model.ReasonInvalid {
		r.open(absent)
		r.absent[k] = absent
	}
	*r.work += int64(len(rs)) + 1
	r.rows[k] = rs
	return rs
}

// slot are the members type y declares under match key match.
func (r *nominalReader) slot(y, match model.KeyHash) []hierPosting {
	var out []hierPosting
	for _, x := range r.at(slotKey(y, match)) {
		if x.kind == model.HierarchySlot {
			out = append(out, x)
		}
	}
	return out
}

// resolve is the member type x's linearisation gives for match key match: the one the first type declaring a member
// of it declares (after type after, when not zero); two members of one type in the slot open the answer and give
// none.
func (r *nominalReader) resolve(x, after, match model.KeyHash) (hierPosting, bool) {
	lin := r.linearise(x)
	beyond := func(i int) { r.beyond(x, i) }
	start := 0
	if after != (model.KeyHash{}) {
		start = len(lin)
		for i, y := range lin {
			if y == after {
				start = i + 1
				break
			}
		}
	}
	for i, y := range lin[start:] {
		ms := r.slot(y, match)
		if len(ms) > 0 {
			beyond(start + i)
		}
		switch {
		case len(ms) > 1:
			r.open(model.ReasonNotBuilt)
			return hierPosting{}, false
		case len(ms) == 1:
			return ms[0], true
		}
	}
	beyond(len(lin))
	return hierPosting{}, false
}

// beyond opens the answer when type i of x's linearisation stands at or behind one whose own bases aren't known.
func (r *nominalReader) beyond(x model.KeyHash, i int) {
	if l := r.lins[x]; l.sure > 0 && i >= l.sure {
		r.open(l.why)
	}
}

// linearise is type x's linearisation, x first but for what stands before it (HierarchyBefore), by C3, or as they are mixed in (DeclMixesIn), over its declared bases in their order (model.Linearise). A base
// whose bases are not known stands alone (its reason opens the answer); a cycle or bases C3 cannot merge open it
// (TypeCheckError) and leave x alone.
func (r *nominalReader) linearise(x model.KeyHash) []model.KeyHash {
	if l, ok := r.lins[x]; ok {
		if l.absent != model.ReasonInvalid {
			r.open(l.absent)
		}
		if l.why != model.ReasonInvalid && l.sure == 0 {
			r.open(l.why)
		}
		return l.types
	}
	why, absent := model.ReasonInvalid, model.ReasonInvalid
	alone := map[model.KeyHash]bool{} // the bases whose own bases are not known
	named := map[model.KeyHash]bool{} // the types whose last base is one that something names
	lost := false                     // one that nothing names stands before others
	of := func(k model.KeyHash, kind model.HierarchyKind) []model.KeyHash {
		var rows []hierPosting
		for _, b := range r.at(k) {
			if b.kind == kind {
				rows = append(rows, b)
			}
		}
		if absent == model.ReasonInvalid {
			absent = r.absent[k]
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].order < rows[j].order })
		if kind == model.HierarchyBase {
			named[k] = len(rows) > 0 && rows[len(rows)-1].sub != model.KeyHash{}
		}
		var out []model.KeyHash
		for _, b := range rows {
			if b.reason != model.ReasonInvalid {
				if why == model.ReasonInvalid {
					why = b.reason
				}
				if b.sub == (model.KeyHash{}) {
					lost = lost || kind == model.HierarchyBefore || b.order != rows[len(rows)-1].order // where it stands isn't told, but for a superclass
					continue                                                                           // nothing names the base
				}
				alone[b.sub] = true
			}
			out = append(out, b.sub)
		}
		return out
	}
	bases := func(k model.KeyHash) []model.KeyHash { return of(k, model.HierarchyBase) }
	before := func(k model.KeyHash) []model.KeyHash { return of(k, model.HierarchyBefore) }
	mixed := func(k model.KeyHash) (mixed, derived bool) { // asked once its bases are
		for _, b := range r.at(k) {
			if b.kind == model.HierarchyContract && b.sub == k {
				return b.order != 0, !b.noBody && named[k]
			}
		}
		return false, false
	}
	out, _, ok := model.LineariseIn(x, bases, before, mixed, func(k model.KeyHash) bool { return !alone[k] }, nil)
	if !ok {
		why, out = model.ReasonTypeCheckError, []model.KeyHash{x} // a cycle, or C3 cannot merge: the language refuses such a type
	}
	*r.work += int64(len(out))
	sure := 0
	if in, _ := mixed(x); in && ok && !lost {
		for sure < len(out) && !alone[out[sure]] {
			sure++
		}
	}
	if why != model.ReasonInvalid && sure == 0 {
		r.open(why)
	}
	if r.err == nil {
		r.lins[x] = nominalLin{types: out, absent: absent, why: why, sure: sure}
	}
	return out
}
