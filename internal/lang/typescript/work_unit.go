package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

func reasonName(r model.Reason) string {
	if r == model.ReasonInvalid {
		return ""
	}
	return r.String()
}

// unitFragment is the fragment of the build unit of module path (D4: one per file). Module initialisation is per
// file (each module's init callable); this stage records the unit's identity only.
func (p *plan) unitFragment(path string) ([]byte, error) {
	frag, err := translate.NewUnit(ID, path, path).Finish()
	if err != nil {
		return nil, err
	}
	b := store.NewBuilder(store.KindFragment, p.lang.stamps())
	if err := b.Add(store.SecUnit, 0, 0, frag); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// newUnitFile is owned file ord of a unit, with its content's size and line counts, for its publication record.
func newUnitFile(file lang.File, ord int, content []byte) (*lang.UnitFile, error) {
	o, err := lang.Offset32(ord)
	if err != nil {
		return nil, err
	}
	size, err := lang.Offset32(len(content))
	if err != nil {
		return nil, err
	}
	lines, err := lang.Offset32(len(lang.LineStarts(content)))
	if err != nil {
		return nil, err
	}
	return &lang.UnitFile{File: file, Ord: o, Size: size, Lines: lines, NonBlank: lang.NonBlankLines(content),
		Names: map[uint32]string{}, LineOf: map[uint32]uint32{}}, nil
}

// settleSub adds a settled translate sub-unit of file fw. A failed sub-unit counts one translate failure in total
// and contributes no sections; settleSub reports whether res succeeded.
func settleSub(fw *lang.UnitFile, res run.Result, total *lang.Counters) bool {
	if res.State == run.StateFailed {
		total.Calls[lang.TranslateFailures]++
		fw.Failed = append(fw.Failed, res)
		return false
	}
	fw.Subs = append(fw.Subs, res)
	return true
}
