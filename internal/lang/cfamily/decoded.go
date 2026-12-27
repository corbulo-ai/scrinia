package cfamily

import (
	"crypto/sha256"
	"sync"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// decodes counts the emitter outputs decoded by this process, and declDecodes the declarations decoded: what
// reading the units costs, whatever the machine.
var decodes, declDecodes atomic.Int64

// sharedDecls are the declarations a unit's outputs have decoded, by the SHA-256 of their bytes. Every translation
// unit that includes a header writes the header's declarations again (on googletest 83% of the declarations emitted
// were such repeats, 69% of the bytes, two thirds of the decode): a declaration whose bytes are another's is that
// one's decoded form, decoded once. The bytes are the whole declaration as the emitter wrote it (its file, offsets,
// identity, types and body), so two equal byte strings decode to equal declarations; a header read differently by
// two units (another macro, another arm) writes other bytes and is decoded on its own. What the unit keeps is
// unchanged: program.add keeps the first declaration of a key in path order and merges the later ones' implicit
// members into it, which for a declaration equal to the kept one adds nothing.
//
// The outputs are decoded concurrently (one per emit), so sharedDecls is safe for concurrent use; two outputs
// decoding the same bytes at once each decode them, and the first one stored is the one shared from then on.
//
// A declaration the program drops (another of the same key, other bytes, was added first) is dropped from the
// share too (drop): kept, every variant of a header's declaration would live until the unit's trees are made,
// where program.add lets it go (on nlohmann_json, whose units instantiate one header's templates each their own
// way, the kept variants doubled the run's heap). An output decoded later with those bytes decodes them again.
//
// heap is what each declaration decoded holds on the heap, by its shape (heapOf): what the program is charged for
// keeping it (program.Held).
type sharedDecls struct {
	mu   sync.Mutex
	by   map[[sha256.Size]byte]*Decl
	of   map[*Decl][sha256.Size]byte
	heap map[*Decl]int64
}

func newSharedDecls() *sharedDecls {
	return &sharedDecls{by: map[[sha256.Size]byte]*Decl{}, of: map[*Decl][sha256.Size]byte{}, heap: map[*Decl]int64{}}
}

// heapOf is what declaration d holds on the heap, by its shape as the runtime lays it out (capacity.HeapBytes): its
// record and every node, type, string and slice it holds. The bytes the emitter wrote it in are no measure of it:
// the heap per byte written was 0.5 on yaml-cpp's C++, whose long type spellings are written once per node and
// decoded as strings of the same length, and 4 on short C bodies, whose nodes write a few bytes each and decode to
// records of about 400.
func heapOf(d *Decl) int64 {
	return capacity.AllocBytes(capacity.SizeOf[Decl]()) + capacity.HeapBytes(d, nil)
}

// heapOf is what declaration d holds on the heap (heapOf), as stated when it was decoded; d is one the share holds.
// A nil sh, which shares nothing, states it now.
func (sh *sharedDecls) heapOf(d *Decl) int64 {
	if sh == nil {
		return heapOf(d)
	}
	sh.mu.Lock()
	defer sh.mu.Unlock()
	return sh.heap[d]
}

// drop lets declaration d go from the share: the program did not keep it.
func (sh *sharedDecls) drop(d *Decl) {
	if sh == nil {
		return
	}
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if h, ok := sh.of[d]; ok {
		delete(sh.by, h)
		delete(sh.of, d)
		delete(sh.heap, d)
	}
}

// decl is the declaration of bytes e: the one decoded already from the same bytes, else e decoded. A nil sh shares
// nothing.
func (sh *sharedDecls) decl(e []byte) (*Decl, error) {
	if sh == nil {
		return decodeDecl(e)
	}
	h := sha256.Sum256(e)
	sh.mu.Lock()
	d, ok := sh.by[h]
	sh.mu.Unlock()
	if ok {
		return d, nil
	}
	d, err := decodeDecl(e)
	if err != nil {
		return nil, err
	}
	size := heapOf(d) // here, where the outputs are decoded side by side, not where they are added one at a time
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if first, ok := sh.by[h]; ok {
		return first, nil
	}
	sh.by[h], sh.of[d], sh.heap[d] = d, h, size
	return d, nil
}
