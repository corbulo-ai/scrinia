package solidity

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/lang/artifact"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// stubRecordFormat versions the stub record's framing (below): a list of (source unit path, header blob).
const stubRecordFormat = "solidity stub record 1"

// RecordLayout identifies the layout of the records a package stub holds: the framing and the header record (the
// header walk's output, header_store.go). The artifact records it, and its staleness test compares it.
func RecordLayout() string {
	return artifact.Layout(reflect.TypeOf(stubRecordFormat), reflect.TypeOf(headerRecord{})) + " " + stubRecordFormat
}

// RecordNames is the names text of every table set a stub record's header blobs hold (the store's and the language's
// header record): the artifact records it (Header.Names), and its blobs are read by it whatever layout this build has
// (store.ParseNamed).
func RecordNames() ([]byte, error) {
	return store.NamesWith(reflect.TypeOf(headerRecord{}))
}

// StubInput is one source unit of a package: its path below the package's root and its content.
type StubInput struct {
	Path    string
	Content []byte
}

// StubRecord is a package's stub record: each source unit's header, read by the same header walk that reads a
// checkout's files (one implementation of the declarations a body reads of another file), in path order. A unit
// that does not parse fails the record: the generator names it, never skips it.
func (l *Language) StubRecord(ctx context.Context, files []StubInput) ([]byte, error) {
	sorted := append([]StubInput(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	var out []byte
	for i, f := range sorted {
		if i > 0 && sorted[i-1].Path == f.Path {
			return nil, fmt.Errorf("stub record: %s twice", f.Path)
		}
		h, err := l.readHeader(ctx, f.Content)
		if err != nil {
			return nil, fmt.Errorf("reading the header of %s: %w", f.Path, err)
		}
		// A blob holds no code version: the record is the same for every build whose header walk writes the same
		// layout (the artifact records RecordLayout; solstubgen -check compares).
		b, err := headerBlobStamped(h, store.NewStamps(uint16(ID)))
		if err != nil {
			return nil, fmt.Errorf("writing the header of %s: %w", f.Path, err)
		}
		out = binary.AppendUvarint(out, uint64(len(f.Path)))
		out = append(out, f.Path...)
		out = binary.AppendUvarint(out, uint64(len(b)))
		out = append(out, b...)
	}
	return out, nil
}

// errStubRecord is a stub record that does not decode: the artifact's digest held, so the record is of another
// framing than this build reads (its staleness test compares RecordLayout).
var errStubRecord = errors.New("solidity stub record does not decode")

// decodeStubRecord reads a package's stub record: each source unit path's header.
func decodeStubRecord(data, names []byte) (map[string]*header, error) {
	out := map[string]*header{}
	for len(data) > 0 {
		var parts [2][]byte
		for k := range parts {
			n, w := binary.Uvarint(data)
			if w <= 0 || uint64(len(data)-w) < n {
				return nil, errStubRecord
			}
			parts[k], data = data[w:w+int(n)], data[w+int(n):]
		}
		blob := make([]byte, len(parts[1])) // a store view needs its blob 8-aligned: a fresh allocation is
		copy(blob, parts[1])
		h, err := viewHeaderNamed(blob, names)
		if err != nil {
			return nil, fmt.Errorf("stub header of %s: %w", parts[0], err)
		}
		out[string(parts[0])] = h
	}
	return out, nil
}

// stubHeaders caches the decoded records of the embedded artifact's packages, by record hash, for the process: the
// artifact is immutable, and every run of the language reads the same headers.
type stubHeaders struct {
	mu   sync.Mutex
	byID map[string]map[string]*header
}

func (c *stubHeaders) of(sha string, data, names []byte) (map[string]*header, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if hs, ok := c.byID[sha]; ok {
		return hs, nil
	}
	hs, err := decodeStubRecord(data, names)
	if err != nil {
		return nil, err
	}
	if c.byID == nil {
		c.byID = map[string]map[string]*header{}
	}
	c.byID[sha] = hs
	return hs, nil
}
