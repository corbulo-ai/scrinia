package derive

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The never-returns facts a unit writes and its readers read: its export, the per-part facts, their digests.

func sortedKeys(set NoReturn) []model.KeyHash {
	ks := make([]model.KeyHash, 0, len(set))
	for k := range set {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return bytes.Compare(ks[i][:], ks[j][:]) < 0 })
	return ks
}

// export is the export of found: one row per callable of fns whose key found holds, sorted by key then
// declaration.
func export(found NoReturn, fns []*scanFn) *model.NoReturnExport {
	var rows []*scanFn
	for _, f := range fns {
		if _, ok := found[f.id]; ok {
			rows = append(rows, f)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if c := bytes.Compare(rows[i].id[:], rows[j].id[:]); c != 0 {
			return c < 0
		}
		return bytes.Compare(rows[i].decl[:], rows[j].decl[:]) < 0
	})
	e := &model.NoReturnExport{}
	for _, f := range rows {
		e.Key, e.Decl, e.Kind = append(e.Key, f.id), append(e.Decl, f.decl), append(e.Kind, found[f.id])
		e.Cond, e.Conj = conjSpans(e.Cond, e.Conj, f.conj)
	}
	rec, always := NoReturn{}, NoReturn{}
	for _, f := range fns {
		if f.rec {
			rec[f.id] = model.LeaveInvalid
		}
		if f.always {
			always[f.id] = model.LeaveInvalid
		}
	}
	e.Recover, e.RecoverAlways = sortedKeys(rec), sortedKeys(always)
	return e
}

// ReadExports views the exports of a never-returns unit's output: one per member of its group, in member order.
func ReadExports(out []byte) ([]*model.NoReturnExport, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	var es []*model.NoReturnExport
	for i, e := range b.Entries() {
		if e.Kind != store.SecNoReturnExport {
			continue
		}
		if int(e.File) != len(es) {
			return nil, fmt.Errorf("%w: a never-returns export of member %d after %d members", store.ErrCorrupt, e.File, len(es))
		}
		var x model.NoReturnExport
		if err := b.View(i, store.SecNoReturnExport, &x); err != nil {
			return nil, err
		}
		es = append(es, &x)
	}
	if len(es) == 0 {
		return nil, fmt.Errorf("%w: a never-returns unit without its export", store.ErrCorrupt)
	}
	return es, nil
}

// imported is a named unit's export as its importers read it: the never-returning callees by key, and their
// conditions (a key several rows share has all of theirs); its package key and its callables that call recover.
type imported struct {
	set     NoReturn
	conds   Conds
	pkg     model.KeyHash
	recover map[model.KeyHash]bool
	always  map[model.KeyHash]bool // among recover: stops every panic when deferred
}

// readExport views the export of member pos of a never-returns unit, the unit of package key pkg, as a set by key.
func readExport(out []byte, pos int, pkg model.KeyHash) (imported, error) {
	b, err := store.Parse(out)
	if err != nil {
		return imported{}, err
	}
	i, ok := b.Find(store.SecNoReturnExport, uint32(pos), 0)
	if !ok {
		return imported{}, fmt.Errorf("%w: a never-returns unit without the export of member %d", store.ErrCorrupt, pos)
	}
	var e model.NoReturnExport
	if err := b.View(i, store.SecNoReturnExport, &e); err != nil {
		return imported{}, err
	}
	im := imported{set: NoReturn{}, conds: Conds{}, pkg: pkg, recover: map[model.KeyHash]bool{}, always: map[model.KeyHash]bool{}}
	for j, k := range e.Key {
		im.set[k] = mix(im.set[k], e.Kind[j])
		if c := conjAt(e.Cond[j], e.Conj); len(c) > 0 {
			im.conds[k] = unionConj(im.conds[k], c)
		}
	}
	for _, k := range e.Recover {
		im.recover[k] = true
	}
	for _, k := range e.RecoverAlways {
		im.always[k] = true
	}
	return im, nil
}

// exportDigest is the digest of the export section of member pos of a never-returns unit: what its importers' keys
// hold, so a change of the unit that leaves this export alone redoes none of them.
func exportDigest(out []byte, pos int) (run.Key, error) {
	b, err := store.Parse(out)
	if err != nil {
		return run.Key{}, err
	}
	i, ok := b.Find(store.SecNoReturnExport, uint32(pos), 0)
	if !ok {
		return run.Key{}, fmt.Errorf("%w: a never-returns unit without the export of member %d", store.ErrCorrupt, pos)
	}
	sec, err := b.Section(i)
	if err != nil {
		return run.Key{}, err
	}
	return run.KeyOf(sec), nil
}

// partFacts reads the facts of part k of member pos from a never-returns unit's output.
func partFacts(out []byte, pos, k int) (*model.NoReturnPartFacts, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.Find(store.SecNoReturnPartFacts, uint32(pos), uint32(k))
	if !ok {
		return nil, fmt.Errorf("%w: a never-returns unit without the facts of part %d of member %d", store.ErrCorrupt, k, pos)
	}
	var f model.NoReturnPartFacts
	if err := b.View(i, store.SecNoReturnPartFacts, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

// facts is what a part's calls name: the callees that never return, with the conditions of those that have one,
// and those whose status is unknown; and per named callee it defers whose recover status is known, whether it
// calls recover itself; and the callees it calls that catch the panics raised inside their call.
type facts struct {
	known   NoReturn
	unknown Unknown
	cond    Conds
	recover map[model.KeyHash]bool
	always  map[model.KeyHash]bool // among the callees recover holds true for: stops every panic when deferred
	catches Catches
}

// newFacts is an empty fact set.
func newFacts() facts {
	return facts{known: NoReturn{}, unknown: Unknown{}, cond: Conds{}, recover: map[model.KeyHash]bool{}, always: map[model.KeyHash]bool{},
		catches: Catches{}}
}

// factSet reads a part's facts.
func factSet(f *model.NoReturnPartFacts) facts {
	fs := newFacts()
	for _, k := range f.Recover {
		fs.recover[k] = true
	}
	for _, k := range f.RecoverAlways {
		fs.always[k] = true
	}
	for _, k := range f.NoRecover {
		fs.recover[k] = false
	}
	for j, k := range f.Key {
		if f.Kind[j] == model.LeaveInvalid {
			fs.unknown[k] = f.Reason[j]
			continue
		}
		fs.known[k] = f.Kind[j]
		if c := conjAt(f.Cond[j], f.Conj); len(c) > 0 {
			fs.cond[k] = c
		}
	}
	return fs
}

// partRecord is fs as part k's NoReturnPartFacts, with its digest.
func (fs facts) partRecord(k int) (*model.NoReturnPartFacts, error) {
	part, err := model.U32(k, "parts")
	if err != nil {
		return nil, err
	}
	pf := &model.NoReturnPartFacts{Part: part}
	all := NoReturn{}
	for c, x := range fs.known {
		all[c] = x
	}
	for c := range fs.unknown {
		all[c] = model.LeaveInvalid
	}
	for _, c := range sortedKeys(all) {
		pf.Key, pf.Kind, pf.Reason = append(pf.Key, c), append(pf.Kind, all[c]), append(pf.Reason, fs.unknown[c])
		pf.Cond, pf.Conj = conjSpans(pf.Cond, pf.Conj, fs.cond[c])
	}
	pf.Recover, pf.NoRecover = fs.recoverKeys()
	pf.RecoverAlways = fs.alwaysKeys()
	c, err := fs.canonical()
	if err != nil {
		return nil, err
	}
	pf.Digest = model.Hash(run.KeyOf(c))
	return pf, nil
}

// recoverKeys are the deferred callees known to call recover and those known not to, each sorted.
func (fs facts) recoverKeys() (calls, none []model.KeyHash) {
	yes, no := NoReturn{}, NoReturn{}
	for k, r := range fs.recover {
		if r {
			yes[k] = model.LeaveInvalid
		} else {
			no[k] = model.LeaveInvalid
		}
	}
	return sortedKeys(yes), sortedKeys(no)
}

// alwaysKeys are the deferred callees known to stop every panic, sorted.
func (fs facts) alwaysKeys() []model.KeyHash {
	yes := NoReturn{}
	for k, a := range fs.always {
		if a && fs.recover[k] {
			yes[k] = model.LeaveInvalid
		}
	}
	return sortedKeys(yes)
}

// named is the part of the facts the bodies name: the facts of their static callees and their deferred static
// callees, which is all a function group's derivation reads of them. A group derives from these alone and is keyed
// on their digest (named(...).canonical()), so its cached output, shared by every group of the same key in any part,
// holds nothing of the facts of callees it does not call.
func (fs facts) named(bodies []*model.Body) facts {
	named := newFacts()
	for _, b := range bodies {
		for i := range b.Ops.Kind {
			if d, ok := deferredStatic(b, i); ok {
				if r, known := fs.recover[d]; known {
					named.recover[d] = r
					named.always[d] = fs.always[d]
				}
			}
			c, ok := StaticCallee(b, i)
			if !ok {
				continue
			}
			if fs.catches[c] {
				named.catches[c] = true
			}
			if x := fs.known[c]; x != model.LeaveInvalid {
				named.known[c] = x
				if cd, ok := fs.cond[c]; ok {
					named.cond[c] = cd
				}
			}
			if r, unk := fs.unknown[c]; unk {
				named.unknown[c] = r
			}
		}
	}
	return named
}

// canonical is a canonical encoding of the facts: the known keys in order with their kinds, then the conditions in
// key order, then the unknown keys with their reasons. A condition of more than 65,535 conjuncts does not fit its
// length prefix and fails with model.ErrTooLarge.
func (fs facts) canonical() ([]byte, error) {
	b := fs.known.canonical()
	conds := NoReturn{}
	for c := range fs.cond {
		conds[c] = model.LeaveInvalid
	}
	for _, c := range sortedKeys(conds) {
		b = append(b, c[:]...)
		n, err := model.U16(len(fs.cond[c]), "condition conjuncts")
		if err != nil {
			return nil, err
		}
		b = binary.BigEndian.AppendUint16(b, n)
		for _, x := range fs.cond[c] {
			b = append(b, x[:]...)
		}
	}
	all := NoReturn{}
	for c := range fs.unknown {
		all[c] = model.LeaveInvalid
	}
	for _, c := range sortedKeys(all) {
		b = append(b, c[:]...)
		b = append(b, 0, byte(fs.unknown[c]))
	}
	calls, none := fs.recoverKeys()
	for _, ks := range [][]model.KeyHash{calls, none, fs.alwaysKeys()} {
		n, err := model.U32(len(ks), "recover keys")
		if err != nil {
			return nil, err
		}
		b = binary.BigEndian.AppendUint32(b, n)
		for _, k := range ks {
			b = append(b, k[:]...)
		}
	}
	if len(fs.catches) > 0 {
		b = append(b, fs.catches.canonical()...)
	}
	return b, nil
}

// canonical is a canonical encoding of a set: its keys in order, each with its kind.
func (set NoReturn) canonical() []byte {
	var s bytes.Buffer
	for _, k := range sortedKeys(set) {
		s.Write(k[:])
		s.WriteByte(byte(set[k]))
	}
	return s.Bytes()
}
