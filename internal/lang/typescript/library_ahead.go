package typescript

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// Library files are read when a resolution reaches them, one after another: which one is next is known only from the
// one before. But a checkout is planned again after each round of fetching and once more by its run, and each plan reaches
// what the one before did and little more. The paths of those files are remembered, and a plan parses them side by side
// before it needs the first. They are a guess: a file read ahead joins the plan only when a resolution reaches it, so
// the plan is the same with them and without.

// seenLibraries are the library files the last plan over a held directory loaded. It is shared by the languages made
// from one (WithLibraries).
type seenLibraries struct {
	mu    sync.Mutex
	held  string
	files []seenFile
}

// seenFile is a file of the held directory: its path in the run and where it is.
type seenFile struct {
	path, disk string
	size       int64
}

// readPieces is one library file read: its bytes and its syntax cut into pieces, or why it does not parse.
type readPieces struct {
	data   []byte
	pieces []*libPiece
	failed string
}

// readPieces reads the library file at path.
func (p *plan) readPieces(ctx context.Context, path string) (*readPieces, error) {
	data, err := p.m.lib.read(path)
	if err != nil {
		return nil, fmt.Errorf("library file %s: %w", path, err)
	}
	return p.piecesOf(ctx, path, data)
}

// piecesOf parses the library file at path, which holds data.
func (p *plan) piecesOf(ctx context.Context, path string, data []byte) (*readPieces, error) {
	if int64(len(data)) > int64(^uint32(0)) {
		return nil, fmt.Errorf("library file %s is larger than a file the index holds", path)
	}
	d, _, _ := dialectOf(path)
	s, err := p.lang.parseSyntax(ctx, d, data)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return &readPieces{data: data, failed: fmt.Sprintf("parsing %s: %v", path, err)}, nil
	}
	return &readPieces{data: data, pieces: libraryPieces(s, 0)}, nil // its number is known when it joins the plan (ofFile)
}

// ofFile makes pieces those of the plan's file f.
func ofFile(pieces []*libPiece, f int) {
	for _, pc := range pieces {
		pc.file = f
		ofFile(pc.parts, f)
		ofFile(pc.members, f)
	}
}

// parseUnit is the unit of a fan-out that parses the file at path, of size bytes: it holds what its parse takes.
func (p *plan) parseUnit(path string, size int64) capacity.Unit {
	return capacity.Unit{Name: path, Cost: size * (1 + p.lim.Value(capacity.SyntaxTreeBytesPerSourceByte))}
}

// readAhead parses, side by side, the files the last plan over this held directory loaded. One that is gone is left out.
func (p *plan) readAhead(ctx context.Context) error {
	seen, held := p.lang.seen, p.m.lib.held
	if held == "" {
		return nil
	}
	seen.mu.Lock()
	files := seen.files
	if seen.held != held {
		files = nil
	}
	seen.mu.Unlock()
	units := make([]capacity.Unit, len(files))
	for i, f := range files {
		units[i] = p.parseUnit(f.path, f.size)
	}
	p.ahead = make(map[string]*readPieces, len(files))
	return capacity.Ordered(ctx, p.lim, capacity.ResolveMemory, "library files read ahead", units, nil,
		func(ctx context.Context, i int) (*readPieces, error) {
			data, err := os.ReadFile(files[i].disk)
			if errors.Is(err, fs.ErrNotExist) {
				return nil, nil
			}
			if err != nil {
				return nil, fmt.Errorf("library file %s: %w", files[i].path, err)
			}
			return p.piecesOf(ctx, files[i].path, data)
		},
		func(i int, rp *readPieces) error {
			if rp != nil {
				p.ahead[files[i].path] = rp
			}
			return nil
		})
}

// rememberLibraries keeps the paths of the held files this plan loaded for the next one, and drops what was read ahead and
// not needed.
func (p *plan) rememberLibraries() {
	p.ahead = nil
	held := p.m.lib.held
	if held == "" {
		return
	}
	var files []seenFile
	for _, f := range p.files[p.census:] {
		if at := p.m.lib.files[f.Path]; at != nil && at.disk != "" {
			files = append(files, seenFile{path: f.Path, disk: at.disk, size: f.Size})
		}
	}
	seen := p.lang.seen
	seen.mu.Lock()
	defer seen.mu.Unlock()
	seen.held, seen.files = held, files
}
