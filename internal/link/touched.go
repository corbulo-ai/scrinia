package link

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// touched is what a link unit reads of other units: the units of the paths its
// scan touches, in canonical unit order (its own among them), with their scans' heads and, when mapped, their scans
// (nil: the scan failed). A link unit resolves names in the export portions and method-set portions of these scans
// only.
type touched struct {
	paths    []string
	of       [][]int // per touched path, its units' positions in units
	units    []store.Unit
	index    []int // per touched unit, its position in the stage's units
	heads    []*store.ScanOutput
	scans    []*model.LinkScan
	self     int // the linked unit's position in units
	releases []func() error
}

// touchedOf collects unit i's touched units, those of its touch paths (touchPaths, with the catalogue cat), from the
// scans' results; byPath lists the units of each module path in canonical order (modules.units). mapped maps their
// scans too (close unmaps them); otherwise only the heads, which the key reads, are read.
func touchedOf(ctx context.Context, rd store.Reader, units []store.Unit, scans []run.Result, byPath map[string][]int, i int,
	mapped bool, cat *catalog.Catalog) (*touched, error) {
	t := &touched{self: -1}
	touches, err := scanTouches(ctx, rd, scans, byPath, i, cat)
	if err != nil {
		return nil, err
	}
	t.paths = touchPaths(touches, cat)
	var rows []int
	seen := map[int]bool{} // a unit declaring under several touched paths (its member files') is touched once
	for _, p := range t.paths {
		for _, r := range byPath[p] {
			if !seen[r] {
				seen[r] = true
				rows = append(rows, r)
			}
		}
	}
	sort.Ints(rows)
	pos := map[int]int{}
	for k, r := range rows {
		pos[r] = k
	}
	for _, p := range t.paths {
		var of []int
		for _, r := range byPath[p] {
			of = append(of, pos[r])
		}
		t.of = append(t.of, of)
	}
	for _, r := range rows {
		if r == i {
			t.self = len(t.units)
		}
		t.units, t.index = append(t.units, units[r]), append(t.index, r)
		if scans[r].State == run.StateFailed {
			t.heads, t.scans = append(t.heads, nil), append(t.scans, nil)
			continue
		}
		h, err := scanHead(scans[r].Output)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("%s: %w", scans[r].ID.Name, err), t.close())
		}
		t.heads = append(t.heads, h)
		if !mapped {
			t.scans = append(t.scans, nil)
			continue
		}
		sc, release, err := openScan(ctx, rd, scans[r].Output)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("%s: %w", scans[r].ID.Name, err), t.close())
		}
		t.scans, t.releases = append(t.scans, sc), append(t.releases, release)
	}
	if t.self < 0 {
		return nil, errors.Join(fmt.Errorf("%w: %s: its scan's touches omit its own path", store.ErrCorrupt, units[i].Name), t.close())
	}
	return t, nil
}

// scanTouches are the packages unit i's link resolves names in, by its scan (its scan must not have failed): the
// touches it lists and the packages declaring the members it resolves through types' method sets
// (memberPackages), the methods catalogue cat's rules of its callees have the library call on its operands among
// them (operandMembers).
func scanTouches(ctx context.Context, rd store.Reader, scans []run.Result, byPath map[string][]int, i int, cat *catalog.Catalog) ([]string, error) {
	var touches []string
	members := map[string]map[[2]string]bool{} // per package, its (type, member) pairs
	err := withScan(ctx, rd, scans[i].Output, func(sc *model.LinkScan) error {
		for _, p := range sc.Refs.Touches {
			touches = append(touches, sc.Strings.At(p))
		}
		r := &sc.Refs
		if len(r.MemberType) != len(r.MemberPkg) || len(r.MemberName) != len(r.MemberPkg) {
			return fmt.Errorf("%w: a link scan's member columns differ", store.ErrCorrupt)
		}
		if n := len(r.OperandCalleePkg); len(r.OperandCalleeRecv) != n || len(r.OperandCalleeName) != n || len(r.OperandPkg) != n ||
			len(r.OperandType) != n {
			return fmt.Errorf("%w: a link scan's operand callee columns differ", store.ErrCorrupt)
		}
		operandMembers(sc, cat, members)
		for k := range r.MemberPkg {
			p := sc.Strings.At(r.MemberPkg[k])
			if members[p] == nil {
				members[p] = map[[2]string]bool{}
			}
			members[p][[2]string{sc.Strings.At(r.MemberType[k]), sc.Strings.At(r.MemberName[k])}] = true
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", scans[i].ID.Name, err)
	}
	inherited, err := memberPackages(ctx, rd, scans, byPath, members)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", scans[i].ID.Name, err)
	}
	return append(touches, inherited.pkgs...), nil
}

// memberRead is what memberPackages found and read: the packages, and the method-set rows (type rows and method
// rows) it read finding them, its work.
type memberRead struct {
	pkgs []string
	rows int
}

// everyMember is the member name of a (type, member) pair that stands for every member of the type's method set: a
// type converted to an interface, whose methods link posts (convertedLibraryInterface, methodPostings).
const everyMember = ""

// memberPackages are the packages declaring the members (type, member name, or everyMember) of each package's types'
// method sets, as the units declaring the types list them (byPath: the units of each module path). Link resolves a super call,
// and a method call naming a member the receiver's type does not declare, through the type's method set, which holds
// the members it inherits: a class of another module may inherit them from a module the unit names nothing of
// (TypeScript's `class Hono extends HonoBase` of hono-base.ts, extended in a test; a call of an inherited method on
// a value of a class whose base is another module's). A unit whose scan failed lists none: its method sets are not
// in the record. Each wanted type's row is found by search of the scan's stored order (ScanMethodSets.ByType,
// methodSetRow), so the work is the wanted types' rows, never the package's every type: every link unit touching the
// package runs this three to five times (its Key, its Work, the parameter classes and the failed-node and
// failed-call marks).
//
// The read is transitive: a member a class's method sets lack is read on through its extends base
// (ScanMethodSets.BasePkg), whose package is touched too (memberOf reads the same chain), to the class declaring or
// inheriting it, whatever the depth — never past a set that may hold methods it does not list (SurfaceOpenMethods),
// where memberChain stops.
func memberPackages(ctx context.Context, rd store.Reader, scans []run.Result, byPath map[string][]int,
	members map[string]map[[2]string]bool) (memberRead, error) {
	var out memberRead
	seen := map[string]map[[2]string]bool{} // per package, the (type, member) pairs read there
	for len(members) > 0 {
		pkgs := make([]string, 0, len(members))
		for p := range members {
			pkgs = append(pkgs, p)
		}
		sort.Strings(pkgs)
		next := map[string]map[[2]string]bool{}
		for _, p := range pkgs {
			want := map[[2]string]bool{}
			for m := range members[p] {
				if !seen[p][m] {
					want[m] = true
				}
			}
			if len(want) == 0 {
				continue
			}
			if seen[p] == nil {
				seen[p] = map[[2]string]bool{}
			}
			for m := range want {
				seen[p][m] = true
			}
			wantTypes := map[string]bool{}
			for m := range want {
				wantTypes[m[0]] = true
			}
			types := sortedKeys(wantTypes)
			found := map[[2]string]bool{}
			typed := map[string]bool{} // the types of p some scan lists
			bases := map[string][2]string{}
			for _, r := range byPath[p] {
				if scans[r].State == run.StateFailed {
					continue
				}
				err := withScan(ctx, rd, scans[r].Output, func(sc *model.LinkScan) error {
					ms := &sc.Methods
					for _, typ := range types {
						row, probes, ok, err := methodSetRow(sc, p, typ)
						out.rows += probes
						if err != nil {
							return err
						}
						if !ok {
							continue
						}
						typed[typ] = true
						// a set that may hold methods it does not list ends the chain (memberChain reads no base past it)
						if int(row) < len(ms.BasePkg) && ms.BasePkg[row] != model.NoStr && ms.Flags[row]&model.SurfaceOpenMethods == 0 {
							bases[typ] = [2]string{sc.Strings.At(ms.BasePkg[row]), sc.Strings.At(ms.BaseName[row])}
						}
						every := want[[2]string{typ, everyMember}]
						for _, sp := range [][2]uint32{{ms.ValueFirst[row], ms.ValueCount[row]}, {ms.PtrFirst[row], ms.PtrCount[row]}} {
							for j := sp[0]; j < sp[0]+sp[1]; j++ {
								out.rows++
								m := [2]string{typ, sc.Strings.At(ms.DeclName[j])}
								if every {
									found[[2]string{typ, everyMember}] = true
								} else if !want[m] {
									continue
								}
								found[m] = true
								if d := sc.Strings.At(ms.DeclPkg[j]); d != "" {
									out.pkgs = append(out.pkgs, d)
								}
							}
						}
					}
					return nil
				})
				if err != nil {
					return memberRead{}, fmt.Errorf("%s: %w", scans[r].ID.Name, err)
				}
			}
			for m := range want {
				b, ok := bases[m[0]]
				if found[m] || !typed[m[0]] || !ok {
					continue
				}
				out.pkgs = append(out.pkgs, b[0]) // the base's package: memberOf reads the base's method sets there
				if next[b[0]] == nil {
					next[b[0]] = map[[2]string]bool{}
				}
				next[b[0]][[2]string{b[1], m[1]}] = true
			}
		}
		members = next
	}
	return out, nil
}

// classBases are the extends bases (import path, owner-qualified name) of the classes the files declare, by the
// class's (module path, owner-qualified name) as a symbol names it: a class's method-set row names its base
// (ScanMethodSets.BasePkg), and a super call's member is read on its class's base (typeRelation records a base under
// the same names).
func classBases(files map[uint32]*model.FileFragment) map[[2]string][2]string {
	out := map[[2]string][2]string{}
	for _, fr := range files {
		d := &fr.Decls
		tab := fileTables(fr)
		for di, k := range d.Kind {
			if k != model.DeclBase {
				continue
			}
			if bk := model.BaseKind(d.Sub[di]); bk != model.BaseExtends && bk != model.BaseRequires {
				continue
			}
			p := d.Parent[di]
			if p == model.NoDecl || int(p) >= len(d.Kind) || d.Kind[p] != model.DeclTypeDecl {
				continue
			}
			cls := [2]string{fr.Strings.At(fr.Header.Package), joinOwner(tab.str(d.Recv[p]), tab.str(d.Name[p]))}
			if _, dup := out[cls]; dup {
				continue // one extends base per class; the first stated
			}
			if s := baseSym(fr, d.Type[di]); s != model.NoSym {
				b := tab.sym(s)
				out[cls] = [2]string{b.pkg, joinOwner(b.recv, b.name)}
			}
		}
	}
	return out
}

// close unmaps the touched units' scans.
func (t *touched) close() error {
	var errs []error
	for _, r := range t.releases {
		errs = append(errs, r())
	}
	t.releases = nil
	return errors.Join(errs...)
}

// key is what the link unit's key holds of its touched units: per touched path, each unit's identity and the
// digests of its export and method-set portions (or that its scan failed). A path without units is a library's.
func (t *touched) key() [][]byte {
	var out [][]byte
	for k, p := range t.paths {
		out = append(out, []byte("path "+p))
		for _, at := range t.of[k] {
			up, c, v, d := t.units[at].Identity()
			out = append(out, []byte("unit "+up+"\x00"+c+"\x00"+v+"\x00"+d))
			h := t.heads[at]
			if h == nil {
				out = append(out, []byte("scan failed"))
				continue
			}
			out = append(out, h.Exports[:], h.Methods[:])
		}
	}
	return out
}
