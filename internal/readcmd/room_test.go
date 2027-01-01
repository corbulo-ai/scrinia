package readcmd

import (
	"context"
	"testing"

	"github.com/corbulo-ai/scrinia/gql"
)

// Two rows asked at once hold their lists in one claim: what one holds is no room for the other, and is room again
// once it gives it up.
func TestRoom_isSharedByTheRows(t *testing.T) {
	pin := pinned(t)
	left := int64(1 << 20)
	r := NewRoom(func() int64 { return left })
	ask := func(a *RowAnswers, doc string) {
		t.Helper()
		sess, err := gql.OpenSession("")
		ok(t, err)
		_, err = gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess, Held: a}, doc, gql.JSON)
		ok(t, err)
		a.Ended()
	}
	const page = `{ functions { total rows(first: 2, after: "0") { name } } }`
	one, other := r.Row(), r.Row()
	ask(one, page)
	if len(one.held) != 1 || r.held[one] <= 0 {
		t.Fatalf("the first row holds %d lists of %d bytes, want one", len(one.held), r.held[one])
	}
	left = r.held[one] + 1
	ask(other, page)
	if len(other.held) != 0 {
		t.Error("the second row holds its list where the first one's fills the claim")
	}
	ask(one, `{ files { total } }`)
	if r.held[one] != 0 {
		t.Errorf("the first row gave its list up and is charged %d bytes", r.held[one])
	}
	ask(other, page)
	if len(other.held) != 1 {
		t.Error("the second row does not hold its list though the first one's room is free")
	}
}
