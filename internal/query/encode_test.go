package query

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"runtime"
	"runtime/metrics"
	"testing"

	"github.com/stretchr/testify/require"
)

// wholeEncoding is sections as a json.Encoder writes them, the value encoded whole: the bytes Encode keeps.
func wholeEncoding(t *testing.T, sections []*Section) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, json.NewEncoder(&b).Encode(sections))
	return b.Bytes()
}

// TestEncode_isTheWholeEncoding: Encode, written field by field and element by element, is byte for byte encoding/json's
// encoding of every shape a section takes: lists nil, empty and full, an omitted and a set verdict and filter, an edge
// with a slot and a part, text JSON escapes, a nil section, and no sections.
func TestEncode_isTheWholeEncoding(t *testing.T) {
	full := &Section{
		Query: Query{Ask: AskFollow, Name: "follow <a&b>", Hash: "h", Starts: []string{"n1"}, Generation: "g",
			Filters: Filters{NodeKinds: []NodeKind{"value"}, EdgeKinds: []string{}, Where: "x"}, Of: []string{"x"},
			In: map[string]string{"b": "2", "a": "1"}, Group: &GroupSpec{}},
		Nodes: []Node{{ID: "n1", Handle: "h1", Kind: "value", Name: "a \"quoted\" <name>\n ", File: "f.txt", Line: 3,
			Attrs: []Attr{{Name: "k", Value: "v"}}, Basis: BasisName}, {ID: "n2", Kind: "file", Attrs: []Attr{}}},
		Edges: []Edge{{From: "n1", To: "n2", Kind: "declared in", Family: "in-file", Evidence: Exact, Slot: 2, HasSlot: true,
			Part: 3, HasPart: true, Template: true, Form: "Template"},
			{From: "n2", To: "n1", Kind: "x", Evidence: Candidate}},
		Result:   []string{"n1", "n2"},
		Breaks:   []Break{{At: "n1", Kind: "open", Reason: "r", Candidates: []Edge{{From: "n1", To: "n2", Kind: "c", Evidence: Candidate}}}},
		Frontier: []Frontier{{At: "n2", Handle: "fh", Exact: true}},
		Complete: true, TestCodeLeftOut: 4,
		Verdict: &Verdict{Outcome: "holds", Witness: []string{"n1"}},
	}
	empty := &Section{Nodes: []Node{}, Edges: []Edge{}, Result: []string{}, Breaks: []Break{}, Frontier: []Frontier{}}
	for name, sections := range map[string][]*Section{
		"full": {full}, "empty lists": {empty}, "nil lists": {{}}, "several": {full, empty, nil, {}},
		"no sections": {}, "nil": nil,
	} {
		t.Run(name, func(t *testing.T) {
			var got bytes.Buffer
			require.NoError(t, Encode(&got, sections))
			require.Equal(t, string(wholeEncoding(t, sections)), got.String())
		})
	}
}

// bigAnswer is an answer of n nodes, each with an edge, a result and two attributes: about 300 bytes of encoding a
// node.
func bigAnswer(n int) *Section {
	s := &Section{Query: Query{Ask: AskFollow, Name: "follow", Hash: "h", Starts: []string{}, Generation: "g"},
		Nodes: make([]Node, 0, n), Edges: make([]Edge, 0, n), Result: make([]string, 0, n), Breaks: []Break{}, Frontier: []Frontier{}}
	for i := range n {
		id := fmt.Sprintf("node-%08d", i)
		s.Nodes = append(s.Nodes, Node{ID: id, Handle: "handle-" + id, Kind: "value", Name: "pkg.Function" + id, File: "dir/file.txt",
			Line: uint32(i), Attrs: []Attr{{Name: "op", Value: "Call"}, {Name: "callee", Value: "pkg.Callee" + id}}})
		s.Edges = append(s.Edges, Edge{From: id, To: fmt.Sprintf("node-%08d", (i+1)%n), Kind: "owns", Family: "owns", Evidence: Exact})
		s.Result = append(s.Result, id)
	}
	return s
}

// wholeHash is AnswerHash of ordered answer s, taken over its whole encoding (tens of MB: the encoding is dropped
// when it returns).
func wholeHash(t *testing.T, s *Section) string {
	t.Helper()
	enc := wholeEncoding(t, []*Section{s})
	require.Greater(t, len(enc), 20<<20)
	sum := sha256.Sum256(enc)
	return hex.EncodeToString(sum[:16])
}

// largeObjects is how many large objects the process has allocated: the runtime's allocation histogram counts every
// allocation above its largest size class (32 KiB) in its last bucket.
func largeObjects() uint64 {
	sample := []metrics.Sample{{Name: "/gc/heap/allocs-by-size:bytes"}}
	metrics.Read(sample)
	h := sample[0].Value.Float64Histogram()
	var n uint64
	for i, c := range h.Counts {
		if h.Buckets[i] > 32<<10 {
			n += c
		}
	}
	return n
}

// TestAnswerHash_holdsNoEncoding: AnswerHash sums an answer's encoding without holding it. A relations answer of
// every repository file encodes to about 1.2 GB, and AnswerHash held it whole (a json.Encoder encodes the whole value
// before it writes) to take its sum: with the group answer's hash beside it, the graph service ran out of memory.
// Hashing an answer of 100,000 nodes, tens of MB of encoding, now allocates nothing above 32 KiB, and the sum is
// still that of the whole encoding.
func TestAnswerHash_holdsNoEncoding(t *testing.T) {
	s := bigAnswer(100_000)
	Order(s)
	want := wholeHash(t, s)
	// encoding/json pools its encoders' buffers: two collections empty the pool (and its victim cache), so a buffer
	// grown by the whole encoding above is not there for AnswerHash to reuse
	runtime.GC()
	runtime.GC()

	before := largeObjects()
	got, err := AnswerHash(s)
	after := largeObjects()
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Zero(t, after-before, "naming the answer allocated %d objects above 32 KiB", after-before)
}

// TestAnswerHash_namesAnAnswerOnce: an answer named again is not encoded again (a detector names the program-wide
// answer it selected from once per candidate), and an answer whose lists changed since is named afresh.
func TestAnswerHash_namesAnAnswerOnce(t *testing.T) {
	s := bigAnswer(20_000)
	first, err := AnswerHash(s)
	require.NoError(t, err)
	allocs := testing.AllocsPerRun(5, func() {
		again, err := AnswerHash(s)
		require.NoError(t, err)
		require.Equal(t, first, again)
	})
	require.Less(t, allocs, float64(10), "naming the same answer again encoded it again")

	s.Result = s.Result[:len(s.Result)-1]
	changed, err := AnswerHash(s)
	require.NoError(t, err)
	require.NotEqual(t, first, changed)
	fresh := bigAnswer(20_000)
	fresh.Result = fresh.Result[:len(fresh.Result)-1]
	want, err := answerHash(fresh)
	require.NoError(t, err)
	require.Equal(t, want, changed)
}

// pointerMarshaler encodes itself through a pointer receiver: encoding/json calls it for an addressable value (a
// field of a struct reached by pointer, an element of a slice), never for a copy.
type pointerMarshaler struct{ V int }

func (p *pointerMarshaler) MarshalJSON() ([]byte, error) {
	return fmt.Appendf(nil, `"p%d"`, p.V), nil
}

// TestEncode_pointerReceiverMarshaler: a field and a list element whose type encodes itself through a pointer
// receiver are written as encoding/json writes them, so a MarshalJSON added to a section's types later cannot make
// Encode (and every answer's AnswerHash) differ from the whole encoding silently.
func TestEncode_pointerReceiverMarshaler(t *testing.T) {
	v := struct {
		One  pointerMarshaler   `json:"one"`
		Many []pointerMarshaler `json:"many"`
	}{One: pointerMarshaler{1}, Many: []pointerMarshaler{{2}, {3}}}
	var got bytes.Buffer
	w := bufio.NewWriter(&got)
	require.NoError(t, encodeFields(w, reflect.ValueOf(&v).Elem(), nil))
	require.NoError(t, w.Flush())
	want, err := json.Marshal(&v)
	require.NoError(t, err)
	require.Equal(t, string(want), got.String())
}

// TestEncode_sectionTypesEncodeAlike: each type a section holds encodes the same as a value and through a pointer,
// so its encoding does not rest on whether encoding/json reaches it addressable.
func TestEncode_sectionTypesEncodeAlike(t *testing.T) {
	for _, v := range []any{Query{Ask: AskFollow, Of: []string{"x"}}, Node{ID: "n", Attrs: []Attr{{Name: "a", Value: "b"}}},
		Edge{From: "a", To: "b", Slot: 1, HasSlot: true, Part: 2, HasPart: true}, Break{At: "a", Candidates: []Edge{{From: "a"}}},
		Frontier{At: "a", Exact: true}, Verdict{Outcome: "holds"}, Attr{Name: "a"}} {
		byValue, err := json.Marshal(v)
		require.NoError(t, err)
		p := reflect.New(reflect.TypeOf(v))
		p.Elem().Set(reflect.ValueOf(v))
		byPointer, err := json.Marshal(p.Interface())
		require.NoError(t, err)
		require.Equal(t, string(byValue), string(byPointer), "%T", v)
	}
}

// TestEncode_edgeWrittenOnce: an edge is written from its own encoding (Edge.MarshalJSON) with no second pass over
// it, the same bytes encoding/json writes (an escaped kind, a slot and a part among them). Before, json.Marshal of each
// edge checked and compacted a copy of the edge's own text: one allocation an edge more than the edge's own, and
// about half of naming a path answer, which lists every edge of every trajectory.
func TestEncode_edgeWrittenOnce(t *testing.T) {
	const n = 1000
	s := &Section{Edges: make([]Edge, n)}
	for i := range s.Edges {
		s.Edges[i] = Edge{From: fmt.Sprintf("v:%d", i), To: fmt.Sprintf("v:%d", i+1), Kind: "after <a&b>", Family: "cflow",
			EdgeKind: "Next", Evidence: Exact, Slot: uint32(i), HasSlot: i%2 == 0, Part: 1, HasPart: i%3 == 0}
	}
	var got bytes.Buffer
	require.NoError(t, Encode(&got, []*Section{s}))
	require.Equal(t, string(wholeEncoding(t, []*Section{s})), got.String())
	own := testing.AllocsPerRun(5, func() {
		for i := range s.Edges {
			_, err := s.Edges[i].MarshalJSON()
			require.NoError(t, err)
		}
	}) / n
	perEdge := testing.AllocsPerRun(5, func() { require.NoError(t, Encode(io.Discard, []*Section{s})) }) / n
	require.Less(t, perEdge, own+0.5, "allocations an edge, beside the %.2f of its own encoding", own)
}
