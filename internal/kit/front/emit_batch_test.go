package front

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
)

// batchLang is a Batched language: emit is one batch's process, its cost per file and least batch as given.
type batchLang struct {
	fakeLang
	least   int
	perFile int64
	emit    func(ctx context.Context, paths []string, out func(string, []byte, error) error) error
}

func (b batchLang) BatchMemory(n, _ int) int64            { return int64(n) * b.perFile }
func (b batchLang) Context(string, []string) (int, error) { return 0, nil }
func (b batchLang) MinBatch() int                         { return b.least }
func (b batchLang) EmitBatch(ctx context.Context, _ string, _, paths []string, _ int64,
	out func(string, []byte, error) error) error {
	return b.emit(ctx, paths, out)
}

// emitBatched runs a unit of n files of the batched language at width, read by rd when it is set.
func emitBatched(ctx context.Context, t *testing.T, width, n int, b batchLang, rd Reader) ([]Output, error) {
	t.Helper()
	lim, err := capacity.Effective(1<<30, width)
	require.NoError(t, err)
	s := &steps{l: &Language{h: b}, lim: lim}
	for i := 0; i < n; i++ {
		s.files = append(s.files, lang.File{Path: fmt.Sprintf("f%03d.src", i)})
	}
	return s.emit(ctx, nil, fakeSource{}, rd)
}

// TestBatchesPlan: one batch when the files fit and are too few to share the width; as many as the width where each
// still holds the least batch; more than the width where the budget holds fewer files; never an empty batch, and
// every file in exactly one batch in path order.
func TestBatchesPlan(t *testing.T) {
	fitsUnder := func(most int) func(int) bool { return func(k int) bool { return k <= most } }
	require.Equal(t, [][2]int{{0, 30}}, batches(30, 8, 40, fitsUnder(1000)))
	require.Equal(t, [][2]int{{0, 50}, {50, 100}}, batches(100, 8, 40, fitsUnder(1000)))
	require.Len(t, batches(1000, 8, 40, fitsUnder(1000)), 8)
	require.Len(t, batches(1000, 2, 40, fitsUnder(100)), 10, "the budget holds 100 files a batch")
	require.Nil(t, batches(0, 8, 40, fitsUnder(10)))
	require.Equal(t, [][2]int{{0, 1}, {1, 2}, {2, 3}}, batches(3, 1, 1, fitsUnder(0)), "a file over the budget is a batch alone")
	for _, n := range []int{1, 7, 41, 333} {
		at := 0
		for _, r := range batches(n, 4, 10, fitsUnder(50)) {
			require.Equal(t, at, r[0])
			require.Greater(t, r[1], r[0])
			at = r[1]
		}
		require.Equal(t, n, at)
	}
}

// slowBatch is a batch's process whose earlier files take longer (so at width 8 later batches finish first): a file
// whose number is 3 mod 7 is rejected by the parser, and the process dies on reaching file 22.
func slowBatch(calls *atomic.Int64) func(context.Context, []string, func(string, []byte, error) error) error {
	return func(_ context.Context, paths []string, out func(string, []byte, error) error) error {
		for _, p := range paths {
			calls.Add(1)
			var i int
			if _, err := fmt.Sscanf(p, "f%03d.src", &i); err != nil {
				return err
			}
			for y := 0; y < (100-i)*20; y++ {
				runtime.Gosched()
			}
			if p == "f022.src" {
				return errors.New("the compiler died")
			}
			var err error
			if i%7 == 3 {
				err = &Rejected{Err: fmt.Errorf("%s: syntax", p)}
			}
			if oerr := out(p, []byte("out of "+p), err); oerr != nil {
				return oerr
			}
		}
		return nil
	}
}

func outText(outs []Output) []string {
	var s []string
	for _, o := range outs {
		s = append(s, fmt.Sprintf("%s %q %v", o.Path, o.Bytes, o.Err))
	}
	return s
}

// TestEmitBatchesSameAtEveryWidth: the outputs are every file's in path order at width 1 (one batch) and at width 8
// (eight batches, later ones finishing first); a rejected file is its own output's error; a process that died is run
// again over the files it wrote nothing for, in halves, so only the file it dies on fails, with the process's error,
// at either width. The outputs are the same at both widths.
func TestEmitBatchesSameAtEveryWidth(t *testing.T) {
	const n = 96
	var calls atomic.Int64
	b := batchLang{least: 12, perFile: 1, emit: slowBatch(&calls)}
	one, err := emitBatched(context.Background(), t, 1, n, b, nil)
	require.NoError(t, err)
	eight, err := emitBatched(context.Background(), t, 8, n, b, nil)
	require.NoError(t, err)
	require.Len(t, one, n)
	require.Len(t, eight, n)
	require.LessOrEqual(t, calls.Load(), int64(3*n), "a death is found in halves, not by running each file alone")
	for i, o := range eight {
		require.Equal(t, fmt.Sprintf("f%03d.src", i), o.Path)
	}
	require.EqualError(t, eight[3].Err, "f003.src: syntax")
	require.EqualError(t, eight[22].Err, "the compiler died")
	require.EqualError(t, one[22].Err, "the compiler died")
	for i := range one {
		if i%7 != 3 && i != 22 {
			require.NoError(t, one[i].Err, "f%03d", i)
		}
	}
	require.Equal(t, outText(one), outText(eight))
}

// TestEmitBatchesDecodeInOrder: with a reader, every written output is decoded and added in path order at width 1 and
// width 8, and no returned output keeps its bytes.
func TestEmitBatchesDecodeInOrder(t *testing.T) {
	const n = 64
	b := batchLang{least: 8, perFile: 1, emit: func(_ context.Context, paths []string, out func(string, []byte, error) error) error {
		for i := len(paths) - 1; i >= 0; i-- { // yield in reverse, so batches end out of order
			runtime.Gosched()
		}
		for _, p := range paths {
			if err := out(p, []byte(p), nil); err != nil {
				return err
			}
		}
		return nil
	}}
	at := func(width int) []string {
		rd := &fakeReader{decode: func(o Output) string { return string(o.Bytes) }}
		outs, err := emitBatched(context.Background(), t, width, n, b, rd)
		require.NoError(t, err)
		for _, o := range outs {
			require.Nil(t, o.Bytes)
		}
		return rd.read
	}
	one := at(1)
	require.Len(t, one, n)
	require.Equal(t, "f000.src", one[0])
	require.Equal(t, one, at(8))
}

// TestEmitBatchesCancelled: cancelling the run ends the batches; the cancellation is emit's error, no file is
// reported as failing, and batches not yet started never start.
func TestEmitBatchesCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var started atomic.Int32
	b := batchLang{least: 1, perFile: 1, emit: func(ctx context.Context, _ []string, _ func(string, []byte, error) error) error {
		if started.Add(1) == 4 {
			cancel()
		}
		<-ctx.Done()
		return errors.New("the compiler was killed")
	}}
	outs, err := emitBatched(ctx, t, 4, 64, b, nil)
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, outs)
	require.Less(t, started.Load(), int32(64))
}

// TestEmitBatchesPanic: a panic in a batch's process, or in decoding one of its outputs, is emit's error naming it.
func TestEmitBatchesPanic(t *testing.T) {
	b := batchLang{least: 1, perFile: 1, emit: func(_ context.Context, paths []string, out func(string, []byte, error) error) error {
		for _, p := range paths {
			if p == "f005.src" {
				panic("emitter broke")
			}
			if err := out(p, nil, nil); err != nil {
				return err
			}
		}
		return nil
	}}
	_, err := emitBatched(context.Background(), t, 4, 16, b, nil)
	var pe *capacity.PanicError
	require.ErrorAs(t, err, &pe)
	require.Equal(t, "emitter broke", pe.Value)

	b.emit = func(_ context.Context, paths []string, out func(string, []byte, error) error) error {
		for _, p := range paths {
			if err := out(p, nil, nil); err != nil {
				return err
			}
		}
		return nil
	}
	rd := &fakeReader{decode: func(o Output) string {
		if o.Path == "f005.src" {
			panic("decoder broke")
		}
		return ""
	}}
	_, err = emitBatched(context.Background(), t, 4, 16, b, rd)
	require.ErrorAs(t, err, &pe)
	require.Equal(t, "decoder broke", pe.Value)
}

// TestEmitBatchesOutOfOrder: a batch handing out a file out of its order is a defect of the language: the unit fails,
// no file is reported.
func TestEmitBatchesOutOfOrder(t *testing.T) {
	b := batchLang{least: 1, perFile: 1, emit: func(_ context.Context, paths []string, out func(string, []byte, error) error) error {
		return out(paths[len(paths)-1]+"x", nil, nil)
	}}
	outs, err := emitBatched(context.Background(), t, 1, 4, b, nil)
	require.ErrorContains(t, err, "out of the batch's order")
	require.Nil(t, outs)
}

// decodingLang is a batched language that reads each output into its text (front.Decoder).
type decodingLang struct {
	batchLang
	decode func(b []byte) any
}

func (d decodingLang) Decode(b []byte) any { return d.decode(b) }

// TestEmitBatchesDecoder: a Decoder's outputs come decoded, without their bytes, the same and in path order at every width; a
// rejected file's is not decoded, and a panic of the decoding is emit's error.
func TestEmitBatchesDecoder(t *testing.T) {
	const n = 96
	var calls atomic.Int64
	at := func(width int, decode func(b []byte) any) ([]Output, error) {
		lim, err := capacity.Effective(1<<30, width)
		require.NoError(t, err)
		s := &steps{l: &Language{h: decodingLang{batchLang{least: 12, perFile: 1, emit: slowBatch(&calls)}, decode}}, lim: lim}
		for i := range n {
			s.files = append(s.files, lang.File{Path: fmt.Sprintf("f%03d.src", i)})
		}
		return s.emit(t.Context(), nil, fakeSource{}, nil)
	}
	text := func(b []byte) any { return "read " + string(b) }
	one, err := at(1, text)
	require.NoError(t, err)
	require.Len(t, one, n)
	for i, o := range one {
		require.Equal(t, fmt.Sprintf("f%03d.src", i), o.Path)
		if o.Err != nil {
			require.Nil(t, o.Decoded)
			continue
		}
		require.Equal(t, "read out of "+o.Path, o.Decoded)
		require.Nil(t, o.Bytes)
	}
	for _, width := range []int{4, 16} {
		more, err := at(width, text)
		require.NoError(t, err)
		require.Equal(t, one, more, "at width %d", width)
	}
	for _, width := range []int{1, 8} {
		_, err := at(width, func([]byte) any { panic("decoder broke") })
		require.ErrorContains(t, err, "decoder broke")
	}
}
