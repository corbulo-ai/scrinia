package solidity

import (
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// resolveRecord is one resolve unit's result in the store layout: the unit, its project, its member files with
// what their version pragmas decide of arithmetic, the units it follows, where each member's imports lead, and its
// counters. Enumerations are stored by name.
type resolveRecord struct {
	Head struct {
		Unit, Project, Kind model.StrIx
	}
	Members struct {
		Path, Arith []model.StrIx
	}
	Deps    struct{ Unit []model.StrIx }
	Imports struct {
		File, Spec, Target, Via, Reason []model.StrIx
		Line                            []uint32
	}
	Counts struct {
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

func (b *recordBuilder) s(x string) model.StrIx { return b.in.Intern(x) }

// count adds a counter.
func (b *recordBuilder) count(key string, n int64) {
	b.r.Counts.Key, b.r.Counts.N = append(b.r.Counts.Key, b.s(key)), append(b.r.Counts.N, n)
}

// Counter keys of the record: a translated row, a pending row (of the declarations), a translated or pending row
// of the bodies, an unread directive.
const (
	countRow         = "row "
	countPending     = "pending "
	countBodyRow     = "body row "
	countBodyPending = "body pending "
	countUnread      = "directives not read"
)

func rowKey(prefix string, no uint16) string { return prefix + strconv.Itoa(int(no)) }

// record fills unit i's record.
func (p *plan) record(i int) *recordBuilder {
	u := p.units[i]
	r := &resolveRecord{}
	b := &recordBuilder{r: r, in: model.NewInterner(&r.Strings)}
	pr := p.projectOf(u.files[0])
	r.Head.Unit, r.Head.Project, r.Head.Kind = b.s(u.name), b.s(pr.label()), b.s(projKindNames[pr.kind])
	for _, f := range u.files {
		r.Members.Path, r.Members.Arith = append(r.Members.Path, b.s(p.files[f].Path)), append(r.Members.Arith, b.s(arithNames[p.headers[f].Arith]))
		for k, im := range p.headers[f].Imports {
			o := p.outcomes[f][k]
			x := &r.Imports
			target, via, reason := "", "", ""
			if o.file >= 0 {
				target, via = p.files[o.file].Path, methodNames[o.via]
				if o.via == viaStub {
					via = o.detail
				}
			} else {
				reason = o.reason.String()
			}
			x.File, x.Spec, x.Target = append(x.File, b.s(p.files[f].Path)), append(x.Spec, b.s(im.Spec)), append(x.Target, b.s(target))
			x.Via, x.Reason, x.Line = append(x.Via, b.s(via)), append(x.Reason, b.s(reason)), append(x.Line, im.Line)
		}
	}
	for _, d := range u.deps {
		r.Deps.Unit = append(r.Deps.Unit, b.s(p.units[d].name))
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
	x := &r.Imports
	n := len(x.File)
	if len(r.Counts.Key) != len(r.Counts.N) || len(r.Members.Path) != len(r.Members.Arith) || len(x.Spec) != n ||
		len(x.Target) != n || len(x.Via) != n || len(x.Reason) != n || len(x.Line) != n {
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
