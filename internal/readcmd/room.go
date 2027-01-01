package readcmd

import (
	"sync"

	"github.com/corbulo-ai/scrinia/gql"
)

// Room is the claim's room for the lists that rows asked at once hold between their pages: what one row holds is no
// room for another. held is what each holds.
type Room struct {
	left func() int64
	mu   sync.Mutex
	held map[*RowAnswers]int64
}

// NewRoom is the room of a claim of which left is what is left.
func NewRoom(left func() int64) *Room { return &Room{left: left, held: map[*RowAnswers]int64{}} }

// RowAnswers are the answers of one row's documents, asked one after another, in the room every row shares.
type RowAnswers struct {
	*Answers
	room *Room
}

// Row is the answers of one more row.
func (r *Room) Row() *RowAnswers {
	a := &RowAnswers{room: r}
	a.Answers = NewAnswers(func() int64 {
		left := r.left()
		for o, n := range r.held {
			if o != a {
				left -= n
			}
		}
		return left
	})
	return a
}

// Leave holds h for the row's next document where there is room beside what every row holds.
func (a *RowAnswers) Leave(h *gql.HeldAnswer) {
	a.room.mu.Lock()
	defer a.room.mu.Unlock()
	a.Answers.Leave(h)
	a.charge()
}

// Ended ends the document, as that of Answers does.
func (a *RowAnswers) Ended() {
	a.room.mu.Lock()
	defer a.room.mu.Unlock()
	a.Answers.Ended()
	a.charge()
}

// charge records what the row holds now; the caller holds the room.
func (a *RowAnswers) charge() {
	n := int64(0)
	for _, held := range []map[string]*gql.HeldAnswer{a.held, a.next} {
		for _, h := range held {
			n += h.Bytes()
		}
	}
	a.room.held[a] = n
}
