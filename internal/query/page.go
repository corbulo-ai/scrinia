package query

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"weak"
)

// Page asks for one page of an answer: Size items from Cursor
// (empty: the first page). Size is a delivery choice only.
type Page struct {
	Size   int
	Cursor string
}

// ItemKind is which list of a Section an item comes from.
type ItemKind string

// The item kinds, in the order a Section's items are paged.
const (
	ItemNode     ItemKind = "node"
	ItemEdge     ItemKind = "edge"
	ItemResult   ItemKind = "result"
	ItemBreak    ItemKind = "break"
	ItemFrontier ItemKind = "frontier"
)

// Item is one element of a Section: its kind and the one field of that kind.
type Item struct {
	Kind     ItemKind  `json:"kind"`
	Node     *Node     `json:"node,omitempty"`
	Edge     *Edge     `json:"edge,omitempty"`
	Result   string    `json:"result,omitempty"`
	Break    *Break    `json:"break,omitempty"`
	Frontier *Frontier `json:"frontier,omitempty"`
}

// SectionPage is one page of a Section: the answer's query and completeness (properties of the whole answer) and
// its items from the cursor. Next continues the answer; empty on the last page.
type SectionPage struct {
	Query           Query `json:"query"`
	Complete        bool  `json:"complete"`
	TestCodeLeftOut int   `json:"test_code_left_out"`
	// UndecidedLeftOut is the section's (Section.UndecidedLeftOut)
	UndecidedLeftOut int      `json:"undecided_left_out,omitempty"`
	Verdict          *Verdict `json:"verdict,omitempty"`
	Page             PageBody `json:"page"`
}

// PageBody is a page's items and its cursors.
type PageBody struct {
	Size   int    `json:"size"`
	Cursor string `json:"cursor"`
	Next   string `json:"next"`
	Items  []Item `json:"items"`
}

// Items are s's elements in their one stable order: nodes, edges, results, breaks, frontier, each list sorted (Order),
// its trails' members listed (Materialized).
func Items(s *Section) ([]Item, error) {
	s, err := Materialized(s)
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(s.Nodes)+len(s.Edges)+len(s.Result)+len(s.Breaks)+len(s.Frontier))
	for i := range s.Nodes {
		out = append(out, Item{Kind: ItemNode, Node: &s.Nodes[i]})
	}
	for i := range s.Edges {
		out = append(out, Item{Kind: ItemEdge, Edge: &s.Edges[i]})
	}
	for _, r := range s.Result {
		out = append(out, Item{Kind: ItemResult, Result: r})
	}
	for i := range s.Breaks {
		out = append(out, Item{Kind: ItemBreak, Break: &s.Breaks[i]})
	}
	for i := range s.Frontier {
		out = append(out, Item{Kind: ItemFrontier, Frontier: &s.Frontier[i]})
	}
	return out, nil
}

// PageOf slices the whole Section s: no state is kept between pages, a page is the deterministic answer sliced at
// its cursor. A page that is not the last is full; an empty page is the last. A cursor names its offset and the
// answer it belongs to: a cursor of another answer is refused.
func PageOf(s *Section, p Page) (*SectionPage, error) {
	if p.Size <= 0 {
		return nil, Refuse(InvalidArguments, fmt.Errorf("page size %d is not positive", p.Size))
	}
	s, err := Materialized(s) // a page lists the answer's trails' members
	if err != nil {
		return nil, err
	}
	answer, err := AnswerHash(s)
	if err != nil {
		return nil, err
	}
	items, err := Items(s)
	if err != nil {
		return nil, err
	}
	off := 0
	if p.Cursor != "" {
		if off, err = cursorOffset(p.Cursor, answer); err != nil {
			return nil, Refuse(InvalidArguments, err)
		}
		if off > len(items) {
			return nil, Refuse(InvalidArguments, fmt.Errorf("cursor at item %d of an answer of %d", off, len(items)))
		}
	}
	end := min(off+p.Size, len(items))
	pg := &SectionPage{Query: s.Query, Complete: s.Complete, TestCodeLeftOut: s.TestCodeLeftOut, UndecidedLeftOut: s.UndecidedLeftOut, Verdict: s.Verdict,
		Page: PageBody{Size: p.Size, Cursor: p.Cursor, Items: items[off:end]}}
	if end < len(items) {
		pg.Page.Next = cursorAt(end, answer)
	}
	return pg, nil
}

// PageNumber is page n (from 1) of s at size items a page: PageOf at the cursor that page starts at, so it is the
// page following the cursors from the first would reach. A page past the empty last one is refused.
func PageNumber(s *Section, size, n int) (*SectionPage, error) {
	if size <= 0 || n <= 0 {
		return nil, Refuse(InvalidArguments, fmt.Errorf("page %d of size %d: both must be positive", n, size))
	}
	if n == 1 {
		return PageOf(s, Page{Size: size})
	}
	answer, err := AnswerHash(s)
	if err != nil {
		return nil, err
	}
	return PageOf(s, Page{Size: size, Cursor: cursorAt((n-1)*size, answer)})
}

// AnswerHash names the whole answer s, ordered: a hash of its JSON encoding, which every cursor into it carries, and
// every frontier handle of an answer run on s (a continuation runs on the same answer). The encoding is streamed into
// the hash, compact: an answer of millions of nodes is never held as text, nor indented, to be named.
//
// A name is kept for as long as its answer lives (answerNames), so an answer named again is not encoded again: a
// detector gives the program-wide answer it selected its candidates from as evidence of each candidate, and naming
// grafana's 311,000 member writes once per candidate (about 3 s each) held a detector run for minutes.
func AnswerHash(s *Section) (string, error) {
	key := weak.Make(s)
	shape := shapeOf(s)
	if v, ok := answerNames.Load(key); ok && v.(namedAnswer).shape == shape {
		return v.(namedAnswer).hash, nil
	}
	h, err := answerHash(s)
	if err != nil {
		return "", err
	}
	if _, loaded := answerNames.Swap(key, namedAnswer{shape: shapeOf(s), hash: h}); !loaded {
		runtime.AddCleanup(s, func(k weak.Pointer[Section]) { answerNames.Delete(k) }, key)
	}
	return h, nil
}

// answerNames holds the name AnswerHash gave each answer that still lives (weak.Pointer[Section] to namedAnswer):
// an entry goes with its answer. An answer is not changed once read; the shape it was named at is kept beside its
// name all the same, and an answer whose lists grew or shrank since is named afresh.
var answerNames sync.Map

type namedAnswer struct {
	shape answerShape
	hash  string
}

// answerShape is the size of each of an answer's lists and its completeness.
type answerShape struct {
	nodes, edges, result, breaks, frontier, trails int
	complete                                       bool
	verdict                                        *Verdict
}

func shapeOf(s *Section) answerShape {
	return answerShape{nodes: len(s.Nodes), edges: len(s.Edges), result: len(s.Result), breaks: len(s.Breaks),
		frontier: len(s.Frontier), trails: len(s.Trails), complete: s.Complete, verdict: s.Verdict}
}

// answerHash is AnswerHash computed: the sum of the ordered answer's encoding.
func answerHash(s *Section) (string, error) {
	Order(s)
	h := sha256.New() // an answer is named as it reads with its trails listed: Encode lists them as it writes

	if err := Encode(h, []*Section{s}); err != nil {
		return "", fmt.Errorf("query: naming an answer: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)[:16]), nil
}

// RunName names the whole answer of a written query run on the held graph (Reader.Run) by its query q: the query's
// hash (its text and its In answers), its starts, its filters (the code it reads), its grouping and the generation
// determine that answer, so q names it as AnswerHash would without encoding it. A walk from every test of a large
// repository answers millions of nodes, and encoding them to name the answer cost more than the walk. Only an answer
// Run made whole is named so: a continuation, or an answer made from earlier answers, is named by AnswerHash.
func RunName(q Query) (string, error) {
	b, err := json.Marshal(q)
	if err != nil {
		return "", fmt.Errorf("query: naming a run's answer: %w", err)
	}
	sum := sha256.Sum256(append([]byte("run\x00"), b...))
	return hex.EncodeToString(sum[:16]), nil
}

func cursorAt(off int, answer string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(off) + "." + answer))
}

func cursorOffset(c, answer string) (int, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return 0, fmt.Errorf("cursor is no base64url: %w", err)
	}
	n, of, ok := strings.Cut(string(b), ".")
	if !ok {
		return 0, errors.New("cursor is no cursor")
	}
	if of != answer {
		return 0, errors.New("cursor of another answer")
	}
	off, err := strconv.Atoi(n)
	if err != nil || off < 0 {
		return 0, fmt.Errorf("cursor offset %q", n)
	}
	return off, nil
}
