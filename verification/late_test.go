package verification

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// lateService answers all but the list used, which goes on until it is stopped.
func lateService(t *testing.T) (*kindSet, service) {
	kinds, s := manyKinds(t)
	s.before = func(ctx context.Context, operation string) error {
		if operation == "used" {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
	return kinds, s
}

// A list that takes too long is named, with what to type for its kind; the other list of the kind and the other kinds are there.
func TestReadKinds_aListThatTakesTooLong(t *testing.T) {
	for _, width := range []int{1, 4} {
		kinds, s := lateService(t)
		var pieces []string
		m, err := readKinds(t.Context(), limits(t, width), Reading{ListTime: 20 * time.Millisecond, Write: func(text string) error { pieces = append(pieces, text); return nil }}, kinds, s.asker)
		if err != nil {
			t.Fatal(err)
		}
		k, other := m.Groups[0].Kinds[0], m.Groups[1].Kinds[0]
		if !slices.Equal(k.NotFinished, []string{"used"}) || len(k.Candidates) != 3 || len(k.NotFound) != 0 || k.Lists[1].Complete {
			t.Errorf("width %d: the kind has %d candidates, not finished %q, not found %q", width, len(k.Candidates), k.NotFinished, k.NotFound)
		}
		if len(other.Candidates) != 3 || len(other.NotFinished) != 0 {
			t.Errorf("width %d: the other kind has %d candidates, not finished %q", width, len(other.Candidates), other.NotFinished)
		}
		text := m.Text()
		if len(pieces) != 4 {
			t.Fatalf("width %d: written in %d pieces, want what stands before, two kinds and the end\n%s", width, len(pieces), strings.Join(pieces, "|"))
		}
		if !strings.HasSuffix(pieces[0], atEnd) || !strings.Contains(text, pieces[1]+pieces[2]) || !strings.Contains(pieces[3], "Each alone, with more time") {
			t.Errorf("width %d: written\n%s\nand the text is\n%s", width, strings.Join(pieces, "|"), text)
		}
		for _, want := range []string{"Not finished within 20ms, and nothing of it is here: used. Alone, with more time: regulus -kind-time 20m map k\n",
			"\nNot finished within 20ms. Each alone, with more time:\n  regulus -kind-time 20m map k\n"} {
			if !strings.Contains(text, want) {
				t.Errorf("width %d: no %q in\n%s", width, want, text)
			}
		}
	}
}

// A stop loses the kind that is being read, and none that was ready before.
func TestReadKinds_aStopKeepsWhatIsReady(t *testing.T) {
	kinds, s := manyKinds(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.before = func(ctx context.Context, operation string) error {
		if operation == "closed" {
			cancel()
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
	written := ""
	_, err := readKinds(ctx, limits(t, 1), Reading{ListTime: time.Minute, Write: func(text string) error { written += text; return nil }}, kinds, s.asker)
	if !errors.Is(err, context.Canceled) || !strings.Contains(written, ", k: ") || strings.Contains(written, ", other: ") {
		t.Errorf("stopped with %v after\n%s", err, written)
	}
}

// Without who reaches what, each kind stands in its own order, and the map says so.
func TestReadKinds_theOrderTakesTooLong(t *testing.T) {
	files := oneKind(`"lists": ["opened"], "named": "name", "place": "place", "isFunction": true`)
	files[reachFile] = oneFile(orderRules)
	kinds, err := loadKinds(files)
	if err != nil {
		t.Fatal(err)
	}
	s := kindService(map[string][]string{"opened": {fn("f", "src/a.x:1", "")}, "functions": nil, "entries": nil, "connections": nil, "tests": nil,
		"stops": nil, "catches": nil, "effects": nil, "changes": nil})
	s.before = func(ctx context.Context, operation string) error {
		if operation == "calls" {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
	m, err := readKinds(t.Context(), limits(t, 2), Reading{ListTime: 20 * time.Millisecond}, kinds, s.asker)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.First) != 0 || m.Groups[0].Kinds[0].Candidates[0].First != nil || !strings.Contains(m.Text(), "Who reaches what was not finished in time (calls)") {
		t.Errorf("it begins with %v and says\n%s", m.First, m.Text())
	}
}

// The same of a list that the graph itself stopped, with the rows it had: neither the kind nor the map is made of it.
func TestReadKinds_aStoppedListIsNoAnswer(t *testing.T) {
	kinds, s := manyKinds(t)
	s.answers["used"] = `{"data": {"ops": {"total": 6, "complete": false, "gaps": [], "rows": [` + thing("a", "src/a.x:1", `, "owner": null`) + `]}},
		"errors": [{"message": "ops.rows stopped after 1 of 6 rows", "path": ["ops", "rows"], "extensions": {"code": "stopped"}}]}`
	if m, err := readKinds(t.Context(), limits(t, 1), Reading{}, kinds, s.asker); err == nil || !strings.Contains(err.Error(), "stopped after 1 of 6 rows") {
		t.Errorf("read as a map: %v, %v", m, err)
	}
}
