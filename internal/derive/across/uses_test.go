package across

import (
	"testing"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestEveryUseIsDecided walks every op kind and operand slot of the model: a slot that holds a value has an entry in uses,
// and one that holds none has none. A new op kind so fails here until it is said what it does with each value it is given.
func TestEveryUseIsDecided(t *testing.T) {
	t.Parallel()
	kinds := 0
	for k := model.OpInvalid + 1; ; k++ {
		s, ok := model.OpSchemaOf(k)
		if !ok {
			break
		}
		kinds++
		for slot, o := range [4]model.OperandSlot{s.A, s.B, s.C, s.Extra} {
			value := o.Kind == model.OperandVal || o.Kind == model.OperandOptVal || o.Kind == model.OperandIncoming
			if decided := useOf(k, uint32(slot)) != useUndecided; decided != value {
				t.Errorf("%v operand %d (%s): holds a value %v, has an entry in uses %v", k, slot, o.Name, value, decided)
			}
		}
	}
	if kinds < len(uses)-1 {
		t.Errorf("%d op kinds in the model, %d in uses", kinds, len(uses)-1)
	}
}

// TestUndecidedUseGivesAway: a value in a slot with no entry is given away.
func TestUndecidedUseGivesAway(t *testing.T) {
	t.Parallel()
	if u := useOf(model.OpKind(len(uses)), 0); u != useUndecided {
		t.Fatalf("an op kind past the table is %v", u)
	}
}
