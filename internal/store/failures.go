package store

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// FailureTable is every unit of the run that failed alone, whatever its step: a unit that failed
// before publishing (a file's parse, a build unit's resolve, a data file), a part, a link, nodes, accessor or calls
// unit of a published unit, a merge or node range. One row per failed run unit, sorted by step, unit name and
// message. A row names what its failure leaves absent: Files, the checkout paths of the files whose facts the unit
// would have published (a file unit, a build unit that failed before publishing: a file row of such a path is
// unpublished, or its facts under that unit's configuration are missing); Units, the published units whose
// portions it leaves absent (rows of UnitTable; a never-returns unit's: its build units). A row naming neither is a
// unit of the generation as a whole (a merge or node range, which its Unit name names with its key range).
type FailureTable struct {
	Stage     []model.Stage
	Class     []run.Class
	Reason    []model.Reason
	Unit      []model.StrIx // the run unit's name (a path, an import path with its configuration, a part or a key range)
	Message   []model.StrIx // what happened
	FileFirst []uint32      // the row's files: Files[FileFirst:FileFirst+FileCount]
	FileCount []uint32
	UnitFirst []uint32 // the row's published units: Units[UnitFirst:UnitFirst+UnitCount]
	UnitCount []uint32
	Files     []model.StrIx // checkout paths, per row in path order
	Units     []uint32      // rows of UnitTable, per row ascending
}

// Failure is one run unit that failed alone, as publication records it in the manifest's failure
// table (FailureTable): its step, class, reason and message, the run unit's name, and what its failure leaves
// absent — Files, the checkout paths of the files it would have published (a unit that failed before publishing),
// or Units, the published units whose portions it leaves absent (indices of the publication's units, which are the
// generation's unit rows). A failure naming neither is a unit of the generation as a whole (a merge or node range).
type Failure struct {
	Stage   model.Stage
	Class   run.Class
	Reason  model.Reason
	Unit    string
	Message string
	Files   []string
	Units   []int
}

// FailureOf is the failure of failed run result r, naming files and units.
func FailureOf(r run.Result, files []string, units []int) Failure {
	return Failure{Stage: r.ID.Step, Class: r.Err.Class, Reason: r.Err.Reason, Unit: r.ID.Name, Message: r.Err.Message,
		Files: files, Units: units}
}

// keyText is the failure's bytes in the generation unit's key.
func (f Failure) keyText() []byte {
	return fmt.Appendf(nil, "failure %d %d %d %q %q %q %v", f.Stage, f.Class, f.Reason, f.Unit, f.Message, f.Files, f.Units)
}

// failureLess orders the failure table: by step, unit name and message.
func failureLess(a, b Failure) bool {
	switch {
	case a.Stage != b.Stage:
		return a.Stage < b.Stage
	case a.Unit != b.Unit:
		return a.Unit < b.Unit
	default:
		return a.Message < b.Message
	}
}

// failureTable writes failures into t, sorted (failureLess), each row's files in path order and units ascending;
// a unit index past the publication's nunits units, or a failure with no class or reason, is refused.
func failureTable(failures []Failure, nunits int, mi *model.Interner, t *FailureTable) error {
	fs := append([]Failure(nil), failures...)
	sort.SliceStable(fs, func(i, j int) bool { return failureLess(fs[i], fs[j]) })
	for _, f := range fs {
		if f.Class == run.ClassInvalid || f.Reason == model.ReasonInvalid || f.Stage == model.StageInvalid {
			return fmt.Errorf("failure of %s has no step, class or reason", f.Unit)
		}
		ff, err := u32(len(t.Files), "failure files")
		if err != nil {
			return err
		}
		uf, err := u32(len(t.Units), "failure units")
		if err != nil {
			return err
		}
		files := append([]string(nil), f.Files...)
		sort.Strings(files)
		for _, p := range files {
			t.Files = append(t.Files, mi.Intern(p))
		}
		units := append([]int(nil), f.Units...)
		sort.Ints(units)
		for _, u := range units {
			if u < 0 || u >= nunits {
				return fmt.Errorf("failure of %s names unit %d of %d", f.Unit, u, nunits)
			}
			row, err := u32(u, "units")
			if err != nil {
				return err
			}
			t.Units = append(t.Units, row)
		}
		fc, err := u32(len(files), "failure files")
		if err != nil {
			return err
		}
		uc, err := u32(len(units), "failure units")
		if err != nil {
			return err
		}
		t.Stage, t.Class, t.Reason = append(t.Stage, f.Stage), append(t.Class, f.Class), append(t.Reason, f.Reason)
		t.Unit, t.Message = append(t.Unit, mi.Intern(f.Unit)), append(t.Message, mi.Intern(f.Message))
		t.FileFirst, t.FileCount = append(t.FileFirst, ff), append(t.FileCount, fc)
		t.UnitFirst, t.UnitCount = append(t.UnitFirst, uf), append(t.UnitCount, uc)
	}
	return nil
}

// FailureRow is one row of a generation's failure table, read back.
type FailureRow struct {
	Stage   model.Stage
	Class   run.Class
	Reason  model.Reason
	Unit    string
	Message string
	Files   []string
	Units   []uint32
}

// Failures returns the rows of the generation's failure table, in their stored order; a table whose columns differ
// or name a missing string or unit is corrupt.
func (g *Generation) Failures() ([]FailureRow, error) {
	t, s := &g.Manifest.Failures, &g.Manifest.Strings
	n := len(t.Stage)
	if len(t.Class) != n || len(t.Reason) != n || len(t.Unit) != n || len(t.Message) != n || len(t.FileFirst) != n ||
		len(t.FileCount) != n || len(t.UnitFirst) != n || len(t.UnitCount) != n {
		return nil, corrupt("failure table columns differ")
	}
	str := func(x model.StrIx) (string, error) {
		if int(x) >= s.Len() {
			return "", corrupt("failure table names a missing string")
		}
		return s.At(x), nil
	}
	nunits, err := u32(len(g.Manifest.Units.ImportPath), "units")
	if err != nil {
		return nil, err
	}
	out := make([]FailureRow, n)
	for i := range out {
		r := FailureRow{Stage: t.Stage[i], Class: t.Class[i], Reason: t.Reason[i]}
		var err error
		if r.Unit, err = str(t.Unit[i]); err != nil {
			return nil, err
		}
		if r.Message, err = str(t.Message[i]); err != nil {
			return nil, err
		}
		if uint64(t.FileFirst[i])+uint64(t.FileCount[i]) > uint64(len(t.Files)) ||
			uint64(t.UnitFirst[i])+uint64(t.UnitCount[i]) > uint64(len(t.Units)) {
			return nil, corrupt("failure row %d names files or units past the table", i)
		}
		for _, x := range t.Files[t.FileFirst[i] : t.FileFirst[i]+t.FileCount[i]] {
			p, err := str(x)
			if err != nil {
				return nil, err
			}
			r.Files = append(r.Files, p)
		}
		for _, u := range t.Units[t.UnitFirst[i] : t.UnitFirst[i]+t.UnitCount[i]] {
			if u >= nunits {
				return nil, corrupt("failure row %d names unit %d of %d", i, u, nunits)
			}
			r.Units = append(r.Units, u)
		}
		out[i] = r
	}
	return out, nil
}
