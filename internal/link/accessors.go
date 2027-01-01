package link

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// accessorMember is what an accessor group reads of one member unit: its identity, its scan (its own fields and
// types), the links blobs whose rows touch it (its outgoing shards, then the incoming shards the incoming directory
// lists for it) and whether a unit that may have written rows into it failed (its rows are unknown).
type accessorMember struct {
	id     unitID
	scan   *model.LinkScan
	blobs  []store.Addr
	failed bool
}

// accessorInput is what one accessor group reads: its members, and the escape of a container outside the group (by
// its unit and type key, from the type-escape portion of the container's group; ok false when that group failed).
type accessorInput struct {
	members []accessorMember
	foreign func(container unitID, key model.KeyHash) (e typeEscape, ok bool, err error)
}

// fieldAcc is the evidence about one field or package variable: its rows and whether its address is taken.
type fieldAcc struct {
	writers, readers uint32
	addr             bool
}

func acc(m map[model.KeyHash]*fieldAcc, k model.KeyHash) *fieldAcc {
	a := m[k]
	if a == nil {
		a = &fieldAcc{}
		m[k] = a
	}
	return a
}

// typeEscape is how a type is reached outside its field rows: by reflection (its fields can be read), through a
// pointer (reflection can set its writable fields), by unsafe access (read and written), or unknown (failed: a
// container's escape could not be read).
type typeEscape struct {
	reflection, pointer, unsafe, failed bool
	unseen                              unseenEscape
	stored                              model.Reason // why a whole value of it may be stored unseen (AuxWholeStored); ReasonInvalid: none is
}

// unseenEscape is how a call that resolves to nothing reaches a type: not at all (reason ReasonInvalid), by value,
// through a pointer.
type unseenEscape struct {
	reason  model.Reason
	pointer bool
}

// join is both escapes: the smaller reason of the two that are there, so the order they are met in decides nothing.
func (u unseenEscape) join(v unseenEscape) unseenEscape {
	return unseenEscape{reason: firstReason(u.reason, v.reason), pointer: u.pointer || v.pointer}
}

// firstReason is the smaller of two reasons that are there (ReasonInvalid: none is).
func firstReason(a, b model.Reason) model.Reason {
	if a == model.ReasonInvalid || b != model.ReasonInvalid && b < a {
		return b
	}
	return a
}

// join adds the escapes of a container reaching a held type: everything that reaches the container reaches it, and
// reflection reaches it through a pointer when it reaches the container so, or the type is held through an
// indirection, unless the container holds it through a field reflection cannot set (h.readOnly: reflection then
// only reads it). It reports whether e grew.
func (e *typeEscape) join(c typeEscape, h held) bool {
	n := typeEscape{reflection: e.reflection || c.reflection, unsafe: e.unsafe || c.unsafe, failed: e.failed || c.failed,
		pointer: e.pointer || !h.readOnly && c.reflection && (c.pointer || h.indirect),
		unseen:  e.unseen, stored: e.stored}
	if !h.indirect {
		n.stored = firstReason(n.stored, c.stored)
	}
	if c.unseen.reason != model.ReasonInvalid {
		n.unseen = n.unseen.join(unseenEscape{reason: c.unseen.reason, pointer: c.unseen.pointer || h.indirect || h.arg})
	}
	grew := n != *e
	*e = n
	return grew
}

// held is one containment row: the held type, whether it is held through an indirection, whether as a type argument
// (AuxTypeArg: perhaps through one), and whether through a
// field reflection cannot set (AuxReflectReadOnly).
type held struct {
	key      model.KeyHash
	indirect bool
	arg      bool
	readOnly bool
}

// accessorSets computes the group's members' field accessor sets (model.FieldAccessorSets, one per member) and its
// type-escape portion from the members' scans and the rows of their links blobs (row 0 of every blob's unit table
// is the member itself): field write and read rows count (a member copy's every-member row on each field of its
// type) and an address taken opens; owner-escape rows open the
// owner type's fields (reflection: readers, and through a pointer the writers of reflectively writable fields;
// unsafe: both), and a containment row from a containing type passes on whatever reaches the container: a
// container in the group by propagation inside it, one outside it by its group's type-escape row (exact). Its work (returned: one unit per export, row and propagation step) is
// proportional to the group's own exports and rows.
func accessorSets(ctx context.Context, rd store.Reader, in accessorInput) ([]*model.FieldAccessorSets, *model.TypeEscapes, int64, error) {
	var work int64
	inGroup := map[unitID]bool{}
	for _, m := range in.members {
		inGroup[m.id] = true
	}
	escapes := map[model.KeyHash]*typeEscape{}
	esc := func(k model.KeyHash) *typeEscape {
		e := escapes[k]
		if e == nil {
			e = &typeEscape{}
			escapes[k] = e
		}
		return e
	}
	contains := map[model.KeyHash][]held{} // container type in the group → types of the group it holds
	fields := make([]map[model.KeyHash]*fieldAcc, len(in.members))
	every := make([]map[model.KeyHash]*fieldAcc, len(in.members)) // type key → its member copies' rows (AuxEveryMember)
	for mi, mem := range in.members {
		ex := &mem.scan.Exports
		work += int64(len(ex.Key))
		fields[mi], every[mi] = map[model.KeyHash]*fieldAcc{}, map[model.KeyHash]*fieldAcc{}
		for i := range ex.Key {
			// a field, or a package variable (a constant is a literal: it has no accessors)
			if ex.Kind[i] == model.DeclField || ex.Kind[i] == model.DeclVariable && model.VariableKind(ex.Sub[i]) == model.VariableGlobal {
				fields[mi][ex.Key[i]] = &fieldAcc{}
			}
		}
		for _, a := range mem.blobs {
			if err := ctx.Err(); err != nil {
				return nil, nil, 0, err
			}
			n, err := memberRows(ctx, rd, a, fields[mi], every[mi], inGroup, in.foreign, esc, contains)
			if err != nil {
				return nil, nil, 0, err
			}
			work += n
		}
	}
	work += propagate(escapes, contains)
	out := make([]*model.FieldAccessorSets, len(in.members))
	for mi, mem := range in.members {
		out[mi] = memberSets(mem, fields[mi], every[mi], escapes)
	}
	return out, escapePortion(escapes), work, nil
}

// memberRows reads the rows of links blob a of a member into its fields and the group's escapes and containment;
// it returns the rows read.
func memberRows(ctx context.Context, rd store.Reader, a store.Addr, fields, every map[model.KeyHash]*fieldAcc, inGroup map[unitID]bool,
	foreign func(unitID, model.KeyHash) (typeEscape, bool, error), esc func(model.KeyHash) *typeEscape, contains map[model.KeyHash][]held) (int64, error) {
	m, err := rd.Source.Open(ctx, rd.Project, a)
	if err != nil {
		return 0, &run.ToolError{Err: err}
	}
	var t model.LinkTable
	i, ok := m.First(store.SecLinks)
	if !ok {
		return 0, errors.Join(fmt.Errorf("%w: links blob without its table", store.ErrCorrupt), m.Close())
	}
	if err := m.View(i, store.SecLinks, &t); err != nil {
		return 0, errors.Join(err, m.Close())
	}
	if err := store.CheckLinks(&t); err != nil {
		return 0, errors.Join(err, m.Close())
	}
	ed := &t.Edges
	for k, kind := range ed.Kind {
		switch {
		case kind == model.EdgeVFieldWrite && ed.Dst[k].Unit == 0 && ed.Aux[k]&model.AuxEveryMember != 0:
			acc(every, t.Keys[ed.Dst[k].Key]).writers++ // a member copy into the type: a writer of each of its fields
		case kind == model.EdgeVFieldRead && ed.Src[k].Unit == 0 && ed.Aux[k]&model.AuxEveryMember != 0:
			acc(every, t.Keys[ed.Src[k].Key]).readers++
		case kind == model.EdgeVFieldWrite && ed.Dst[k].Unit == 0:
			if f := fields[t.Keys[ed.Dst[k].Key]]; f != nil {
				f.writers++
			}
		case kind == model.EdgeVFieldRead && ed.Src[k].Unit == 0:
			if f := fields[t.Keys[ed.Src[k].Key]]; f != nil {
				f.readers++
				f.addr = f.addr || ed.Aux[k]&model.AuxAddress != 0
			}
		case (kind == model.EdgeVGlobalWrite || kind == model.EdgeVGlobalInit) && ed.Dst[k].Unit == 0:
			// a package variable's write, initialiser, or address taken (a write row marked AuxAddress)
			if f := fields[t.Keys[ed.Dst[k].Key]]; f != nil {
				f.writers++
				f.addr = f.addr || ed.Aux[k]&model.AuxAddress != 0
			}
		case kind == model.EdgeVGlobalRead && ed.Src[k].Unit == 0:
			if f := fields[t.Keys[ed.Src[k].Key]]; f != nil {
				f.readers++
			}
		case kind == model.EdgeTOwnerEscape && ed.Dst[k].Unit == 0:
			dst := t.Keys[ed.Dst[k].Key]
			pointer := ed.Aux[k]&model.AuxThroughPointer != 0
			switch {
			case ed.Aux[k]&model.AuxContained == 0 && ed.Reason[k] == model.ReasonUnsafeAccess:
				esc(dst).unsafe = true
			case ed.Aux[k]&model.AuxUnseen != 0:
				e := esc(dst)
				e.unseen = e.unseen.join(unseenEscape{reason: ed.Reason[k], pointer: pointer})
				if ed.Aux[k]&model.AuxWholeStored != 0 {
					e.stored = firstReason(e.stored, ed.Reason[k])
				}
			case ed.Aux[k]&model.AuxWholeStored != 0:
				e := esc(dst)
				e.stored = firstReason(e.stored, ed.Reason[k])
			case ed.Aux[k]&model.AuxContained == 0:
				e := esc(dst)
				e.reflection, e.pointer = true, e.pointer || pointer
			default:
				src := t.Keys[ed.Src[k].Key]
				cid := unitAt(&t.Units, &t.Strings, ed.Src[k].Unit)
				h := held{key: dst, indirect: pointer, arg: ed.Aux[k]&model.AuxTypeArg != 0, readOnly: ed.Aux[k]&model.AuxReflectReadOnly != 0}
				if ed.Src[k].Unit == 0 || inGroup[cid] {
					contains[src] = append(contains[src], h)
					continue
				}
				// A container outside the group: its escape is its group's, read by lookup.
				ce, ok, err := foreign(cid, src)
				if err != nil {
					return 0, errors.Join(err, m.Close())
				}
				if !ok {
					ce = typeEscape{failed: true}
				}
				esc(dst).join(ce, h)
			}
		}
	}
	return int64(len(ed.Kind)), m.Close()
}

// memberSets are one member's accessor sets of its fields and package variables, sorted by declaration key: a set is
// closed only when the declaration cannot be named outside the repository, no unit that may access it failed, its
// address is never taken, (a field) no reflection, unsafe access, unresolved call or generic whole store reaches its
// owner, and its owner is no class or
// interface: such an owner's fields are reached through any value of a matching shape (structural typing), whose
// accesses name another type's member, so their sets stay Open (ReasonUncheckedType) until the shared design of
// structural member access is built. A class its language states is reached only by declaration
// (ExportNominalMembers: a Solidity contract's storage, a C++ class whose private fields only its own resolved code
// names) is no such owner, nor is a field it states so (a JavaScript #private field). A field its language states
// unresolved code may name (ExportNamedUnseen: a C++ aggregate's field a template's dependent access names) is open
// for the same reason, whatever its owner.
func memberSets(mem accessorMember, fields, every map[model.KeyHash]*fieldAcc, escapes map[model.KeyHash]*typeEscape) *model.FieldAccessorSets {
	ex := &mem.scan.Exports
	str := func(x model.StrIx) string { return mem.scan.Strings.At(x) }
	typeOf := map[string]model.KeyHash{} // owner name (as field rows spell it) → type key
	shaped := map[string]bool{}          // owner name → a class, an interface or an alias of a shape (its fields are reached by shape)
	for i := range ex.Key {
		if ex.Kind[i] == model.DeclTypeDecl {
			owner := str(ex.Name[i])
			if r := str(ex.Recv[i]); r != "" {
				owner = r + "." + owner
			}
			typeOf[owner] = ex.Key[i]
			switch model.TypeDeclKind(ex.Sub[i]) {
			case model.TypeDeclClass, model.TypeDeclInterface, model.TypeDeclAlias: // an alias has fields where it names a shape
				shaped[owner] = ex.Flags[i]&model.ExportNominalMembers == 0
			case model.TypeDeclInvalid, model.TypeDeclStruct, model.TypeDeclDefined, model.TypeDeclEnum, model.TypeDeclEvent, model.TypeDeclError:
			}
		}
	}
	keys := make([]model.KeyHash, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return bytes.Compare(keys[i][:], keys[j][:]) < 0 })
	flags, owner, byShape := map[model.KeyHash]uint32{}, map[model.KeyHash]model.KeyHash{}, map[model.KeyHash]bool{}
	for i := range ex.Key {
		switch ex.Kind[i] {
		case model.DeclField:
			flags[ex.Key[i]] = ex.Flags[i]
			owner[ex.Key[i]] = typeOf[str(ex.Recv[i])]
			// a field its language states reached only by declaration (a #private field) is no shape's member
			byShape[ex.Key[i]] = shaped[str(ex.Recv[i])] && ex.Flags[i]&model.ExportNominalMembers == 0
		case model.DeclVariable:
			flags[ex.Key[i]] = ex.Flags[i] // a package variable has no owner type
		case model.DeclInvalid, model.DeclImport, model.DeclTypeDecl, model.DeclTypeParam, model.DeclCallable, model.DeclParam,
			model.DeclResult, model.DeclNamespace, model.DeclBase, model.DeclVariant: // no storage of their own
		}
	}
	fs := &model.FieldAccessorSets{}
	for _, k := range keys {
		f := fields[k]
		e := escapes[owner[k]]
		if e == nil {
			e = &typeEscape{}
		}
		side := func(readers bool) (model.Completeness, model.Reason) {
			switch {
			case flags[k]&model.ExportBodyNotImported != 0:
				return model.CompletenessOpen, model.ReasonLibraryBodyNotImported
			case flags[k]&model.ExportOutside != 0 && (readers || byShape[k] || flags[k]&model.ExportNotSetOutside == 0):
				// (what no code outside can write once the object is made keeps its writers: Java's public final field)
				return model.CompletenessOpen, model.ReasonOutsideCode
			case mem.failed || e.failed:
				return model.CompletenessOpen, model.ReasonInternalFailure
			case f.addr:
				return model.CompletenessOpen, model.ReasonNoPointsTo
			case e.unsafe:
				return model.CompletenessOpen, model.ReasonUnsafeAccess
			case readers && e.reflection, !readers && e.pointer && flags[k]&model.ExportReflectWritable != 0:
				return model.CompletenessOpen, model.ReasonReflection
			case !readers && e.stored != model.ReasonInvalid:
				return model.CompletenessOpen, e.stored
			case e.unseen.reason != model.ReasonInvalid && (readers || e.unseen.pointer && flags[k]&model.ExportNotSetOutside == 0):
				return model.CompletenessOpen, e.unseen.reason
			case byShape[k], flags[k]&model.ExportNamedUnseen != 0: // reached by shape, or named by unresolved code
				return model.CompletenessOpen, model.ReasonUncheckedType
			case flags[k]&model.ExportGeneratedAccess != 0:
				// code a generator writes from the field's type (a derive not expanded into bodies) reads and writes it
				return model.CompletenessOpen, model.ReasonGeneratedCodeAbsent
			}
			return model.CompletenessClosedSet, model.ReasonInvalid
		}
		wc, wr := side(false)
		rc, rr := side(true)
		w, r := f.writers, f.readers
		if c := every[owner[k]]; c != nil {
			w, r = w+c.writers, r+c.readers
		}
		fs.Key, fs.Writers, fs.Readers = append(fs.Key, k), append(fs.Writers, w), append(fs.Readers, r)
		fs.WritersCompl, fs.WritersReason = append(fs.WritersCompl, wc), append(fs.WritersReason, wr)
		fs.ReadersCompl, fs.ReadersReason = append(fs.ReadersCompl, rc), append(fs.ReadersReason, rr)
	}
	return fs
}

// escapePortion is the group's type-escape portion: every type reflection or unsafe access reaches, by key.
func escapePortion(escapes map[model.KeyHash]*typeEscape) *model.TypeEscapes {
	keys := make([]model.KeyHash, 0, len(escapes))
	for k, e := range escapes {
		if *e != (typeEscape{}) {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return bytes.Compare(keys[i][:], keys[j][:]) < 0 })
	te := &model.TypeEscapes{}
	for _, k := range keys {
		e := escapes[k]
		te.Key = append(te.Key, k)
		te.Reflection, te.Pointer = append(te.Reflection, boolByte(e.reflection)), append(te.Pointer, boolByte(e.pointer))
		te.Unsafe, te.Failed = append(te.Unsafe, boolByte(e.unsafe)), append(te.Failed, boolByte(e.failed))
		te.Unseen, te.Written = append(te.Unseen, e.unseen.reason), append(te.Written, boolByte(e.unseen.pointer))
		te.Stored = append(te.Stored, e.stored)
	}
	return te
}

// escapeOf looks up type key k in a type-escape portion.
func escapeOf(te *model.TypeEscapes, k model.KeyHash) typeEscape {
	i := sort.Search(len(te.Key), func(i int) bool { return bytes.Compare(te.Key[i][:], k[:]) >= 0 })
	if i == len(te.Key) || te.Key[i] != k {
		return typeEscape{}
	}
	return typeEscape{reflection: te.Reflection[i] == 1, pointer: te.Pointer[i] == 1, unsafe: te.Unsafe[i] == 1, failed: te.Failed[i] == 1,
		unseen: unseenEscape{reason: te.Unseen[i], pointer: te.Written[i] == 1}, stored: te.Stored[i]}
}

// propagate passes each type's escapes on to the types it holds, transitively (a worklist over the containment
// rows: each type is re-queued only when its escape grows, so the work is linear in rows). It returns its steps.
func propagate(escapes map[model.KeyHash]*typeEscape, contains map[model.KeyHash][]held) int64 {
	var steps int64
	var work []model.KeyHash
	for k := range escapes {
		work = append(work, k)
	}
	sort.Slice(work, func(i, j int) bool { return bytes.Compare(work[i][:], work[j][:]) < 0 })
	for len(work) > 0 {
		k := work[len(work)-1]
		work = work[:len(work)-1]
		e := escapes[k]
		for _, h := range contains[k] {
			steps++
			he := escapes[h.key]
			if he == nil {
				he = &typeEscape{}
				escapes[h.key] = he
			}
			if he.join(*e, h) {
				work = append(work, h.key)
			}
		}
	}
	return steps
}

// putBlob stores a blob under its address unless the store has it.
func putBlob(ctx context.Context, rd store.Reader, blob []byte) (a store.Addr, wrote bool, err error) {
	a = store.AddrOf(blob)
	ok, err := rd.Source.Has(ctx, rd.Project, a)
	if err != nil {
		return a, false, &run.ToolError{Err: err}
	}
	if !ok {
		if err := rd.Source.Put(ctx, rd.Project, a, bytes.NewReader(blob)); err != nil {
			return a, false, &run.ToolError{Err: err}
		}
	}
	return a, !ok, nil
}

// accessorBlob encodes a unit's field accessor sets as its accessor unit's output, the blob publication stores
// (section SecFieldSets of a KindLinks blob).
func accessorBlob(fs *model.FieldAccessorSets) ([]byte, error) {
	b := store.NewBuilder(store.KindLinks, store.NewStamps(0))
	if err := b.Add(store.SecFieldSets, 0, 0, fs); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// setCounts adds a unit's field sets to c: closed or open by reason, per side.
func setCounts(c run.Counts, fs *model.FieldAccessorSets) {
	for i := range fs.Key {
		for _, s := range []struct {
			id     run.Counter
			compl  model.Completeness
			reason model.Reason
		}{{run.CountWriterSets, fs.WritersCompl[i], fs.WritersReason[i]}, {run.CountReaderSets, fs.ReadersCompl[i], fs.ReadersReason[i]}} {
			d := "closed"
			if s.compl != model.CompletenessClosedSet {
				d = "open " + s.reason.String()
			}
			c.Add(s.id, d, 1)
		}
	}
}
