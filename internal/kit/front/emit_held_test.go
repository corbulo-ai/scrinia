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

// costedLang is fakeLang stating what one emit holds (EmitMemory): a share of the resolve budget.
type costedLang struct {
	fakeLang
	cost int64
}

func (c costedLang) EmitMemory() int64 { return c.cost }

// emitShare is emitAt with each emit stating 1/share of the resolve memory budget (0: no estimate).
func emitShare(ctx context.Context, t *testing.T, width, n, share int, rd Reader, emit func(ctx context.Context, path string) ([]byte, error)) ([]Output, error) {
	t.Helper()
	lim, err := capacity.Effective(1<<30, width)
	require.NoError(t, err)
	var h Hooks = fakeLang{emit: emit}
	if share > 0 {
		h = costedLang{fakeLang: fakeLang{emit: emit}, cost: lim.Value(capacity.ResolveMemory) / int64(share)}
	}
	s := &steps{l: &Language{h: h}, lim: lim}
	for i := 0; i < n; i++ {
		s.files = append(s.files, lang.File{Path: fmt.Sprintf("f%03d.src", i)})
	}
	return s.emit(ctx, nil, fakeSource{}, rd)
}

// TestEmitWidthBusyBehindALongFile: with an emit estimate stated, a file whose compiler runs long does not stop the
// files after it from starting. At width 4, each emit a sixteenth of the resolve budget, the first file ends only
// after eight later files have been emitted; the reader still reads every file in path order. Before, only the
// width's count of files could be between start and adding, so the three behind the first were all that ran while
// it did (a C++ test amalgamation of 41 s kept one compiler alive of eight). Of the files waiting behind it, only
// those within the width of the next to add are decoded before their turn: at most 4 decoded and not yet added.
func TestEmitWidthBusyBehindALongFile(t *testing.T) {
	const n = 40
	var done, held, peak atomic.Int32
	emit := func(_ context.Context, path string) ([]byte, error) {
		// the first file yields until eight later files are emitted, up to a bound of yields that no schedule
		// behind it reaches unless the later files run (a test reads no clock)
		for k := 0; path == "f000.src" && done.Load() < 8; k++ {
			if k == 20_000_000 {
				return nil, errors.New("no file after the first was emitted while it ran")
			}
			runtime.Gosched()
		}
		if path != "f000.src" {
			done.Add(1)
		}
		return []byte("out of " + path), nil
	}
	fr := &fakeReader{decode: func(o Output) string {
		now := held.Add(1)
		for {
			p := peak.Load()
			if now <= p || peak.CompareAndSwap(p, now) {
				break
			}
		}
		return string(o.Bytes)
	}}
	rd := &countingReader{fakeReader: fr, between: &held}
	outs, err := emitShare(context.Background(), t, 4, n, 16, rd, emit)
	require.NoError(t, err)
	require.Len(t, outs, n)
	for _, o := range outs {
		require.NoError(t, o.Err, o.Path)
	}
	require.Len(t, fr.read, n)
	for i, r := range fr.read {
		require.Equal(t, fmt.Sprintf("out of f%03d.src", i), r)
	}
	require.LessOrEqual(t, peak.Load(), int32(4), "outputs decoded and not yet added")
}

// TestEmitHeldSameAtEveryWidth: with an emit estimate stated, the reader reads the same sequence at width 1, 4 and
// 8, the earlier files' emits the longest; the files between start and adding stay within the budget (at most 6 at
// a sixth of it each), cancelling ends the emits, and a panic is emit's error.
func TestEmitHeldSameAtEveryWidth(t *testing.T) {
	const n = 40
	var between, peak atomic.Int32
	emit := func(_ context.Context, path string) ([]byte, error) {
		now := between.Add(1)
		for {
			p := peak.Load()
			if now <= p || peak.CompareAndSwap(p, now) {
				break
			}
		}
		var i int
		if _, err := fmt.Sscanf(path, "f%03d.src", &i); err != nil {
			return nil, err
		}
		for k := 0; k < (n-i)*50; k++ {
			runtime.Gosched()
		}
		return []byte("out of " + path), nil
	}
	at := func(width int) []string {
		rd := &fakeReader{decode: func(o Output) string { return string(o.Bytes) }}
		rd2 := &countingReader{fakeReader: rd, between: &between}
		_, err := emitShare(context.Background(), t, width, n, 6, rd2, emit)
		require.NoError(t, err)
		return rd.read
	}
	one := at(1)
	require.Len(t, one, n)
	require.Equal(t, one, at(4))
	require.Equal(t, one, at(8))
	require.LessOrEqual(t, peak.Load(), int32(6), "files between their start and their adding")

	ctx, cancel := context.WithCancel(context.Background())
	var started atomic.Int32
	outs, err := emitShare(ctx, t, 4, 64, 16, nil, func(ctx context.Context, _ string) ([]byte, error) {
		if started.Add(1) == 4 {
			cancel()
		}
		<-ctx.Done()
		return nil, errors.New("the compiler was killed")
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, outs)
	require.Less(t, started.Load(), int32(64))

	outs, err = emitShare(context.Background(), t, 4, 16, 16, nil, func(_ context.Context, path string) ([]byte, error) {
		if path == "f005.src" {
			panic("emitter broke")
		}
		return nil, nil
	})
	var pe *capacity.PanicError
	require.ErrorAs(t, err, &pe)
	require.Equal(t, "emitter broke", pe.Value)
	require.Nil(t, outs)
}

// countingReader is a fakeReader that counts a file out of between when it is added.
type countingReader struct {
	*fakeReader
	between *atomic.Int32
}

func (c *countingReader) Decode(o Output) func() {
	add := c.fakeReader.Decode(o)
	return func() {
		add()
		c.between.Add(-1)
	}
}
