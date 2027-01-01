package readcmd

import "github.com/corbulo-ai/scrinia/gql"

// Answers holds what one document of the session left for the next (gql.HeldAnswers): a list read page by page is
// made by its first page and taken by each next one, never made again for each. Only the next document may take it:
// what it leaves lying is given up, so the session holds the answers of one document at most. An answer is held where
// the claim has room for it beside the held generation (left, held.Pin.ClaimLeft); else the next page makes it again.
type Answers struct {
	left func() int64
	held map[string]*gql.HeldAnswer // of the document before
	next map[string]*gql.HeldAnswer // of this one
}

// NewAnswers holds none yet; left is what the claim has left.
func NewAnswers(left func() int64) *Answers { return &Answers{left: left} }

// Take removes the answer held for key: it is the document's until it leaves it again.
func (a *Answers) Take(key string) *gql.HeldAnswer {
	h := a.held[key]
	delete(a.held, key)
	return h
}

// Leave holds h for the next document.
func (a *Answers) Leave(h *gql.HeldAnswer) {
	bytes := h.Bytes()
	for _, o := range a.next {
		bytes += o.Bytes()
	}
	if bytes > a.left() {
		return
	}
	if a.next == nil {
		a.next = map[string]*gql.HeldAnswer{}
	}
	a.next[h.Key()] = h
}

// Ended ends the document: what it left is the next one's.
func (a *Answers) Ended() { a.held, a.next = a.next, nil }
