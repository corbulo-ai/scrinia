package treesitter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	sitter "github.com/corbulo-ai/scrinia/internal/third_party/go-tree-sitter"
)

// Memory is the C heap a parse used, in the C allocator's usable bytes. Trees live outside the Go heap; this is
// what capacity charges for them.
type Memory struct {
	Retained int64 // bytes the tree holds until Close
	Peak     int64 // high-water mark of the parse (parser working set and tree)
}

// Tree is one parsed file. Its nodes and cursors are valid until Close, which the unit that parsed it calls.
type Tree struct {
	g      *Grammar
	tree   *sitter.Tree
	root   Node
	source []byte
	gaps   []Gap
	mem    Memory
}

// bom is the UTF-8 byte-order mark.
var bom = []byte{0xef, 0xbb, 0xbf}

// parseSource is the bytes a file is parsed as: the file itself, with a leading byte-order mark blanked to spaces of
// the same width (some grammars turn a valid file into one ERROR node when the mark is kept; equal width keeps every
// offset the file's own). The input is never modified.
func parseSource(content []byte) []byte {
	if !bytes.HasPrefix(content, bom) {
		return content
	}
	out := bytes.Clone(content)
	copy(out, "   ")
	return out
}

// Parse parses content with grammar g. Cancelling ctx stops the parse (the parser polls its cancellation flag),
// and a parse whose ctx is done when it returns is discarded: Parse then returns ctx's error and holds nothing.
func Parse(ctx context.Context, g *Grammar, content []byte) (*Tree, error) {
	return parse(ctx, g, content, 0, new(uintptr))
}

// ParseScratch parses content, a scratch buffer the caller reuses or drops once it returns, and keeps source as the
// tree's text instead: a part of a text parsed alone at its own offsets (a copy of the text blank but for the part,
// with any wrapper the caller writes around it). The tree's Source is source and Text reads it, which is the part's
// own text wherever the part was copied from source; a wrapper's nodes read source's bytes, not the wrapper's. Many
// parts of one text parsed this way hold one buffer between them instead of a copy each. content is blank before
// byte from, and is read from there on: a part at the end of a long text costs its own length, not the text's.
func ParseScratch(ctx context.Context, g *Grammar, content []byte, from int, source []byte) (*Tree, error) {
	t, err := parse(ctx, g, content, from, new(uintptr))
	if err != nil {
		return nil, err
	}
	t.source = source
	return t, nil
}

// parse is Parse with the cancellation flag supplied (a test presets it), reading content from byte from on.
func parse(ctx context.Context, g *Grammar, content []byte, from int, cancel *uintptr) (*Tree, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("parsing with %s: %w", g.name, err)
	}
	stop := context.AfterFunc(ctx, func() { atomic.StoreUintptr(cancel, 1) })
	defer stop()
	src := parseSource(content)
	st, mem, err := sitter.ParseMeasuredFrom(g.lang, src, from, cancel)
	switch {
	case errors.Is(err, sitter.ErrParseCancelled) && ctx.Err() != nil:
		return nil, fmt.Errorf("parsing with %s: %w", g.name, ctx.Err())
	case err != nil:
		return nil, fmt.Errorf("parsing with %s %s: %w", g.name, g.version, err)
	}
	t := &Tree{g: g, tree: st, root: Node{n: *st.RootNode()}, source: src,
		mem: Memory{Retained: mem.Retained, Peak: mem.Peak}}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(fmt.Errorf("parsing with %s: %w", g.name, err), t.Close())
	}
	t.gaps = t.collectGaps()
	return t, nil
}

// Root is the tree's root node.
func (t *Tree) Root() Node { return t.root }

// Source is the bytes parsed: the file with a leading byte-order mark blanked. Offsets are the file's.
func (t *Tree) Source() []byte { return t.source }

// Text is the source text of n.
func (t *Tree) Text(n Node) []byte { return t.source[n.Start():n.End()] }

// Memory is the C heap the parse used.
func (t *Tree) Memory() Memory { return t.mem }

// Close frees the tree's C memory. It fails if the tree was closed already, or if the deletion did not free exactly
// the bytes the parse retained (the accounting capacity relies on would be wrong).
func (t *Tree) Close() error {
	if t.tree == nil {
		return fmt.Errorf("tree of grammar %s closed twice", t.g.name)
	}
	freed, err := t.tree.CloseMeasured()
	t.tree = nil
	if err != nil {
		return fmt.Errorf("closing a %s tree: %w", t.g.name, err)
	}
	if freed != t.mem.Retained {
		return fmt.Errorf("closing a %s tree freed %d C heap bytes; its parse retained %d", t.g.name, freed, t.mem.Retained)
	}
	return nil
}
