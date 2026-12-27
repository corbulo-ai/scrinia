package treesitter

import (
	"bytes"
	"context"
	"strings"
	"testing"

	sitter "github.com/corbulo-ai/scrinia/internal/third_party/go-tree-sitter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parsed(t *testing.T, g *Grammar, src []byte) *Tree {
	t.Helper()
	tr, err := Parse(context.Background(), g, src)
	require.NoError(t, err)
	t.Cleanup(func() {
		if tr.tree != nil {
			require.NoError(t, tr.Close())
		}
	})
	return tr
}

func TestParse_samples(t *testing.T) {
	for _, s := range samples {
		t.Run(s.label, func(t *testing.T) {
			g := grammar(t, s.label)
			tr := parsed(t, g, []byte(s.src))
			root := tr.Root()
			assert.Equal(t, s.root, g.KindName(root.Kind()))
			assert.Empty(t, tr.Gaps())
			assert.False(t, root.HasError())
			assert.Equal(t, uint32(0), root.Start())
			require.Equal(t, 1, root.NamedChildCount())
			decl, ok := root.NamedChild(0)
			require.True(t, ok)
			wantDecl, err := g.Named(s.decl)
			require.NoError(t, err)
			assert.Equal(t, wantDecl, decl.Kind())
			nameField, err := g.Field("name")
			require.NoError(t, err)
			name, ok := decl.Field(nameField)
			require.True(t, ok)
			assert.Equal(t, s.name, string(tr.Text(name)))
			assert.True(t, name.IsNamed())
			first, ok := decl.Child(0)
			require.True(t, ok)
			assert.False(t, first.IsNamed(), "a declaration starts with its keyword token")
			_, ok = decl.Child(decl.ChildCount())
			assert.False(t, ok)
			_, ok = root.NamedChild(1)
			assert.False(t, ok)
			_, ok = name.Field(nameField)
			assert.False(t, ok, "a leaf has no fields")
			for _, n := range stream(t, tr) {
				assert.NotEmpty(t, g.KindName(n.kind), "every node's kind is a canonical kind")
			}
		})
	}
}

func TestParse_bom(t *testing.T) {
	for _, s := range samples {
		t.Run(s.label, func(t *testing.T) {
			g := grammar(t, s.label)
			plain := parsed(t, g, []byte(s.src))
			in := append([]byte{0xef, 0xbb, 0xbf}, s.src...)
			orig := bytes.Clone(in)
			withBOM := parsed(t, g, in)
			assert.Equal(t, orig, in, "the input is not modified")
			assert.Equal(t, append([]byte("   "), s.src...), withBOM.Source())
			assert.Empty(t, withBOM.Gaps())
			want := stream(t, plain)
			got := stream(t, withBOM)
			require.Len(t, got, len(want))
			for i := 1; i < len(want); i++ { // the root starts at the first token; every node moves by the mark's width
				assert.Equal(t, want[i].kind, got[i].kind)
				assert.Equal(t, want[i].start+3, got[i].start)
				assert.Equal(t, want[i].end+3, got[i].end)
			}
			decl, ok := withBOM.Root().NamedChild(0)
			require.True(t, ok)
			assert.Equal(t, uint32(3), decl.Start(), "offsets are the file's own")
		})
	}
}

func TestParse_gaps(t *testing.T) {
	tests := []struct {
		label, src string
		missing    string // the token the one MISSING gap inserts; "" for an ERROR gap
		at         int    // where the MISSING gap is inserted, or a byte offset an ERROR gap covers
	}{
		{label: "ts", src: "function f() { return 1;", missing: "}", at: len("function f() { return 1;")},
		{label: "jv", src: "function f() { return 1;", missing: "}", at: len("function f() { return 1;")},
		{label: "ts", src: "let x = (1 + 2;", missing: ")", at: len("let x = (1 + 2")},
		{label: "rs", src: "fn h() { let x = 1 }", missing: ";", at: len("fn h() { let x = 1")},
		{label: "rs", src: "fn h() { 1", at: 0},
		{label: "ts", src: "let x = 1;\n@@@\nlet y = 2;\n", at: strings.Index("let x = 1;\n@@@", "@@@")},
		{label: "py", src: "def k(a):\n    return a\n$$ $$\n", at: strings.Index("def k(a):\n    return a\n$$", "$$")},
	}
	for _, tt := range tests {
		t.Run(tt.label+" "+tt.src, func(t *testing.T) {
			g := grammar(t, tt.label)
			tr := parsed(t, g, []byte(tt.src))
			gaps := tr.Gaps()
			require.NotEmpty(t, gaps)
			assert.True(t, tr.Root().HasError())
			for _, gap := range gaps {
				assert.LessOrEqual(t, gap.Start, gap.End)
				assert.LessOrEqual(t, int(gap.End), len(tt.src))
			}
			if tt.missing != "" {
				tok, err := g.Token(tt.missing)
				require.NoError(t, err)
				require.Len(t, gaps, 1)
				at := uint32(tt.at)
				assert.Equal(t, Gap{Start: at, End: at, Missing: true, Kind: tok}, gaps[0])
				return
			}
			covered := false
			for _, gap := range gaps {
				if !gap.Missing && gap.Kind == KindError && int(gap.Start) <= tt.at && tt.at < int(gap.End) {
					covered = true
				}
			}
			assert.True(t, covered, "an ERROR gap covers byte %d: %+v", tt.at, gaps)
		})
	}
}

// TestParseScratch: a part parsed alone at its own offsets reads its source's text; parsed from the part's start
// (the blank before it not read), it is the same tree.
func TestParseScratch(t *testing.T) {
	for _, s := range samples {
		t.Run(s.label, func(t *testing.T) {
			g := grammar(t, s.label)
			// the text: other bytes, then the sample at offset 64; the scratch buffer blanks all but the sample
			text := append([]byte(strings.Repeat("x", 63)+"\n"), s.src...)
			buf := append(bytes.Repeat([]byte(" "), 64), s.src...)
			tr, err := ParseScratch(context.Background(), g, buf, 0, text)
			require.NoError(t, err)
			// read from the part on, the blank before it unread: the same nodes at the same offsets
			from, err := ParseScratch(context.Background(), g, buf, 64, text)
			require.NoError(t, err)
			assert.Equal(t, stream(t, tr), stream(t, from))
			require.NoError(t, from.Close())
			for i := range buf {
				buf[i] = '#' // the caller reuses its buffer: the tree does not read it
			}
			assert.Equal(t, text, tr.Source())
			assert.Empty(t, tr.Gaps())
			decl, ok := tr.Root().NamedChild(0)
			require.True(t, ok)
			assert.Equal(t, uint32(64), decl.Start(), "offsets are the text's own")
			nameField, err := g.Field("name")
			require.NoError(t, err)
			name, ok := decl.Field(nameField)
			require.True(t, ok)
			assert.Equal(t, s.name, string(tr.Text(name)), "text is read from the source")
			require.NoError(t, tr.Close())
		})
	}
}

func TestParse_memory(t *testing.T) {
	for _, s := range samples {
		t.Run(s.label, func(t *testing.T) {
			g := grammar(t, s.label)
			src := []byte(strings.Repeat(s.src, 200))
			tr, err := Parse(context.Background(), g, src)
			require.NoError(t, err)
			m := tr.Memory()
			assert.Positive(t, m.Retained)
			assert.GreaterOrEqual(t, m.Peak, m.Retained)
			t.Logf("%d source bytes: tree %d C bytes (%.1f per source byte), peak %d", len(src), m.Retained,
				float64(m.Retained)/float64(len(src)), m.Peak)
			require.NoError(t, tr.Close(), "the tree frees exactly what its parse retained")
			assert.Nil(t, tr.tree)
			assert.Error(t, tr.Close(), "a second close is an error")
		})
	}
}

func TestParse_cancel(t *testing.T) {
	g := grammar(t, "ts")
	src := []byte(strings.Repeat("let x = f(1, 2) + g[3] * 4;\n", 20000))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tr, err := Parse(ctx, g, src)
	assert.Nil(t, tr)
	require.ErrorIs(t, err, context.Canceled, "a done ctx parses nothing")

	flag := uintptr(1)
	tr, err = parse(context.Background(), g, src, 0, &flag)
	assert.Nil(t, tr)
	require.ErrorIs(t, err, sitter.ErrParseCancelled, "the parser stops on its flag and frees what it held")

	tr, err = Parse(context.Background(), g, src)
	require.NoError(t, err, "a cancelled parse leaves nothing behind for the next")
	require.NoError(t, tr.Close())
}
