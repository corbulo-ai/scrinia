package pipeline

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// unitPortions settles, for publication unit u of the run named what ("below", "persist"), each build unit's portion
// (memgraph.PortionSettle) as a sub-unit "<what> portion <unit>" keyed by that build unit's own stored inputs and the
// run's code: a one-function edit remakes the edited unit's portion, every other is reused. Its
// inputs are its links' (link.UnitInputs) and its parts' derived and across blobs, which a portion reads too (an op a
// library rule makes a body run, why_ops): a catalogue rule change that changes them remakes the portion, where keyed
// by the links' inputs alone the portion an earlier rule made was reused (TestWarmRunMatchesColdAfterRuleChange).
func unitPortions(g *store.Generation, u run.Unit, what string, code [32]byte) memgraph.PortionSettle {
	return func(bu uint32, mk func() ([]byte, error)) ([]byte, bool, error) {
		man := &g.Manifest
		us := &man.Units
		name := fmt.Sprintf("%s portion %s [%s %s %s]", what, man.Strings.At(us.ImportPath[bu]), man.Strings.At(us.Config[bu]),
			man.Strings.At(us.Variant[bu]), man.Strings.At(us.Dir[bu]))
		key := run.KeyOf(append(append([][]byte{[]byte(what + " portion"), code[:]}, link.UnitInputs(g, bu)...), derivedInputs(g, bu)...)...)
		sub, err := u.Sub(run.UnitID{Step: model.StagePublish, Kind: run.UnitBuildUnit, Name: name}, key, mk)
		if err != nil {
			return nil, false, err
		}
		if sub.State == run.StateFailed {
			return nil, false, run.Fail(sub.Err.Class, sub.Err.Reason, "%s: %s", name, sub.Err.Message)
		}
		return sub.Output, sub.State == run.StateDone, nil
	}
}

// derivedInputs are the derived and across blobs of unit u's parts, each with why it is absent when it is.
func derivedInputs(g *store.Generation, u uint32) [][]byte {
	man := &g.Manifest
	p := &man.Parts
	first, n := man.Units.PartFirst[u], man.Units.PartCount[u]
	out := make([][]byte, 0, 4*int(n))
	for k := first; k < first+n; k++ {
		d, a := p.Derived[k], p.Across[k]
		out = append(out, append([]byte(nil), d[:]...), []byte(p.DerivedAbsent[k].String()), append([]byte(nil), a[:]...),
			[]byte(p.AcrossAbsent[k].String()))
	}
	return out
}
