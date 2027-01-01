package component

import (
	"context"
	"strings"
	"testing"
)

// A list that the graph stopped has rows and is not all of them. Read as the whole, what it lacks would be missing from the
// model without a word: it is no answer.
func TestRead_aStoppedListIsNoAnswer(t *testing.T) {
	const stopped = `{"data": {"l": {"total": 6, "complete": false, "gaps": [], "rows": [{"id": "1", "name": "f", "place": "src/a.x:1"}]}},
	"errors": [{"message": "l.rows stopped after 1 of 6 rows", "path": ["l", "rows"], "extensions": {"code": "stopped"}}]}`
	ask := func(context.Context, string, string, []byte) ([]byte, error) { return []byte(stopped), nil }
	var data any
	if err := read(t.Context(), ask, "l", given{}, &data); err == nil || !strings.Contains(err.Error(), "stopped after 1 of 6 rows") || data != nil {
		t.Errorf("read as an answer: %v, %v", data, err)
	}
}
