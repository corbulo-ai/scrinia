package rust

import (
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// resolveRecord is one resolve unit's result in the store layout: the crate target, its member files with their
// module paths, conditions and ownership, the units it compiles after, its module failures, the package's
// unreached files and features (in the package's first unit), and its counters. Enumerations are stored by name.
type resolveRecord struct {
	Head struct {
		Unit, ID, Kind, Target, Root, Edition, Package, Variant model.StrIx
	}
	Members struct {
		Path, ModPath, Cond []model.StrIx
		Owned               []uint8
	}
	Deps  struct{ Unit []model.StrIx }
	Fails struct {
		Path, Name, Reason []model.StrIx
		Line               []uint32
	}
	Unreached struct{ Path, Reason []model.StrIx }
	Features  struct{ Name, Enables []model.StrIx }
	Counts    struct {
		Key []model.StrIx
		N   []int64
	}
	Strings model.Strings
}

// recordBuilder fills a resolveRecord.
type recordBuilder struct {
	r  *resolveRecord
	in *model.Interner
}

func newRecordBuilder() *recordBuilder {
	r := &resolveRecord{}
	return &recordBuilder{r: r, in: model.NewInterner(&r.Strings)}
}

func (b *recordBuilder) s(x string) model.StrIx { return b.in.Intern(x) }

// count adds a counter.
func (b *recordBuilder) count(key string, n int64) {
	b.r.Counts.Key, b.r.Counts.N = append(b.r.Counts.Key, b.s(key)), append(b.r.Counts.N, n)
}

// Counter keys of the record: a translated row, a pending row, a module failure by reason, an unread attribute.
const (
	countRow     = "row "
	countPending = "pending "
	countModFail = "module failures: "
	countUnread  = "cfg or path attributes not decomposed"
	// countStubVersion: the stub crates the unit reads at a version other than its Cargo.lock's (chooseStub's
	// proximity choice; their uses are Open StubVersion)
	countStubVersion = "stub crates read at another version than the locked one"
)

func rowKey(prefix string, no uint16) string { return prefix + strconv.Itoa(int(no)) }

// record fills unit i's record.
func (p *plan) record(i int) *recordBuilder {
	u := p.units[i]
	b := newRecordBuilder()
	h := &b.r.Head
	h.Unit, h.ID, h.Kind, h.Target = b.s(u.name), b.s(u.id), b.s(kindNames[u.target.kind]), b.s(u.target.name)
	h.Root, h.Edition, h.Package, h.Variant = b.s(u.target.root), b.s(u.pkg.edition), b.s(u.pkg.name), b.s(u.variant())
	for _, m := range u.members {
		x := &b.r.Members
		x.Path, x.ModPath = append(x.Path, b.s(p.files[m.file].Path)), append(x.ModPath, b.s(m.modPath))
		x.Cond, x.Owned = append(x.Cond, b.s(m.cond.String())), append(x.Owned, b2u(m.owned))
	}
	for _, d := range u.deps {
		b.r.Deps.Unit = append(b.r.Deps.Unit, b.s(p.units[d].name))
	}
	for _, f := range u.fails {
		x := &b.r.Fails
		x.Path, x.Name, x.Reason = append(x.Path, b.s(p.files[f.file].Path)), append(x.Name, b.s(f.name)), append(x.Reason, b.s(f.reason))
		x.Line = append(x.Line, f.line)
	}
	if len(u.pkg.units) > 0 && u.pkg.units[0] == i {
		for _, r := range p.unreached {
			if r.pkg == u.pkg {
				b.r.Unreached.Path, b.r.Unreached.Reason = append(b.r.Unreached.Path, b.s(p.files[r.file].Path)), append(b.r.Unreached.Reason, b.s(r.reason))
			}
		}
		fs := u.pkg.m.file.Features
		for _, n := range sortedNames(fs) {
			b.r.Features.Name, b.r.Features.Enables = append(b.r.Features.Name, b.s(n)), append(b.r.Features.Enables, b.s(fmt.Sprint(fs[n])))
		}
	}
	return b
}

// viewRecord reads a resolve unit's record from its output.
func viewRecord(out []byte) (*resolveRecord, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(secResolve)
	if !ok {
		return nil, fmt.Errorf("%w: no resolve section", store.ErrCorrupt)
	}
	var r resolveRecord
	if err := b.View(i, secResolve, &r); err != nil {
		return nil, err
	}
	if len(r.Counts.Key) != len(r.Counts.N) || len(r.Members.Path) != len(r.Members.Owned) || len(r.Fails.Path) != len(r.Fails.Line) {
		return nil, fmt.Errorf("%w: resolve record columns differ", store.ErrCorrupt)
	}
	return &r, nil
}

// str reads an interned string of the record.
func (r *resolveRecord) str(x model.StrIx) (string, error) {
	if int(x) >= r.Strings.Len() {
		return "", fmt.Errorf("%w: string %d outside %d", store.ErrCorrupt, x, r.Strings.Len())
	}
	return r.Strings.At(x), nil
}
