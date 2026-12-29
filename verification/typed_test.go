package verification

import (
	"strings"
	"testing"
)

// What the document does not ask, null, the empty list and false are four things.
func TestTyped(t *testing.T) {
	type use struct {
		ResultUsed member[bool]  `json:"resultUsed"`
		MayPanic   member[[]any] `json:"mayPanic"`
		Effect     member[[]any] `json:"effect"`
		Writes     member[[]any] `json:"writes"`
	}
	const all = `{"resultUsed": false, "mayPanic": [], "effect": null, "writes": ["Store"], "id": "1"}`
	of, err := typed[use](object(t, all))
	if err != nil {
		t.Fatal(err)
	}
	if !is(of.ResultUsed, false) || is(of.ResultUsed, true) || of.MayPanic.value == nil || len(*of.MayPanic.value) != 0 ||
		of.Effect.value != nil || of.Writes.value == nil || len(*of.Writes.value) != 1 {
		t.Errorf("got %+v", of)
	}
	if of, err = typed[use](object(t, strings.Replace(all, "false", "null", 1))); err != nil || is(of.ResultUsed, false) || is(of.ResultUsed, true) {
		t.Errorf("a null is taken for a value: got %+v, %v", of, err)
	}
	for _, name := range []string{"resultUsed", "mayPanic", "effect", "writes"} {
		p := object(t, all)
		delete(p, name)
		if _, err := typed[use](p); err == nil || !strings.Contains(err.Error(), "does not ask "+name) {
			t.Errorf("without %s: got error %v", name, err)
		}
		if _, err := partly[use](p); err != nil {
			t.Errorf("without %s, which may be: got error %v", name, err)
		}
		p[name] = "text"
		if _, err := partly[use](p); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s of another type: got error %v", name, err)
		}
	}
}
