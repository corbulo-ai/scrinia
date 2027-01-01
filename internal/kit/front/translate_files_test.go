package front

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// rowedLang is fakeLang with the one row a tree of these tests names.
type rowedLang struct{ fakeLang }

func (rowedLang) Rows() []translate.Row { return []translate.Row{{No: 1, Name: "class"}} }
func (rowedLang) FunctionRow() uint16   { return 1 }

// readingSource calls read for each file read.
type readingSource struct{ read func(path string) }

func (s readingSource) Read(path string) ([]byte, error) {
	s.read(path)
	return []byte(path), nil
}

// settlingUnit is a memUnit whose work settles plain sub-units.
type settlingUnit struct{ *memUnit }

func (u settlingUnit) Sub(id run.UnitID, k run.Key, work func() ([]byte, error)) (run.Result, error) {
	return u.SubReuse(id, k, nil, work)
}

// TestTranslateFiles: the unit takes what its files are in path order at every width, and no tree is held once its file is
// written; a cancelled run and a panic end the translation with their own error.
func TestTranslateFiles(t *testing.T) {
	const n = 60
	l, err := New(rowedLang{})
	require.NoError(t, err)
	at := func(ctx context.Context, width int, read func(path string)) ([]*lang.UnitFile, *methodSets, *lang.Counters, error) {
		lim, err := capacity.Effective(1<<30, width)
		require.NoError(t, err)
		s := &steps{l: l, lim: lim}
		trees := make([]*ctree.File, n)
		for i := range n {
			p := fmt.Sprintf("f%03d.src", i)
			s.files = append(s.files, lang.File{Path: p, Size: int64(len(p)), Class: model.CodeClassSource})
			if i%5 != 0 { // a file with no tree declares nothing
				trees[i] = &ctree.File{Path: p, Types: []*ctree.Type{{Name: fmt.Sprintf("T%d", i), Kind: model.TypeDeclClass, Site: ctree.Site{End: 1}}},
					Opaque: []ctree.FileOpaque{{Row: 1, Reason: model.ReasonDynamicCode}}}
			}
		}
		total, sets := lang.NewCounters(), &methodSets{declared: map[string]bool{}}
		files, err := s.translateFiles(ctx, settlingUnit{&memUnit{cache: map[run.Key][]byte{}}}, readingSource{read}, trees, nil, sets, &total)
		if err == nil {
			for _, tree := range trees {
				require.Nil(t, tree)
			}
		}
		return files, sets, &total, err
	}
	files, sets, total, err := at(t.Context(), 1, func(string) {})
	require.NoError(t, err)
	require.Len(t, files, n)
	require.Len(t, sets.types, n-n/5)
	require.Equal(t, "T1", sets.types[0].name)
	require.Equal(t, map[string]int64{"class": n - n/5}, total.NotModeled)
	for _, width := range []int{4, 16} {
		f, s, c, err := at(t.Context(), width, func(string) {})
		require.NoError(t, err)
		require.Equal(t, files, f, "at width %d", width)
		require.Equal(t, sets, s)
		require.Equal(t, total, c)
	}
	for _, width := range []int{1, 8} {
		ctx, cancel := context.WithCancel(t.Context())
		var reads atomic.Int64
		_, _, _, err := at(ctx, width, func(string) {
			if reads.Add(1) == 5 {
				cancel()
			}
		})
		require.ErrorIs(t, err, context.Canceled)
		require.Less(t, reads.Load(), int64(n), "a cancelled unit does not read every file")
		_, _, _, err = at(t.Context(), width, func(p string) {
			if p == "f005.src" {
				panic("source broke")
			}
		})
		require.ErrorContains(t, err, "source broke")
	}
}
