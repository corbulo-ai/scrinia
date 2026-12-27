package front

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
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

// fakeLang is a language on the kit whose compiler is emit: every .src file is compiled.
type fakeLang struct {
	emit func(ctx context.Context, path string) ([]byte, error)
}

func (fakeLang) ID() model.LanguageID                         { return 250 }
func (fakeLang) Name() string                                 { return "fake" }
func (fakeLang) Package() string                              { return "fake/program" }
func (fakeLang) Code() ([32]byte, error)                      { return [32]byte{250}, nil }
func (fakeLang) Emitter() []byte                              { return nil }
func (fakeLang) Claims(string) bool                           { return true }
func (fakeLang) Compiled(string) bool                         { return true }
func (fakeLang) Trees([]Output) ([]*ctree.File, error)        { return nil, nil }
func (fakeLang) Rows() []translate.Row                        { return nil }
func (fakeLang) Runtime(string) bool                          { return false }
func (fakeLang) EntryRuns(model.CallableRole) model.EntryRuns { return model.RunsUnstated }
func (fakeLang) Profile() model.Profile                       { return model.Profile{} }
func (fakeLang) FunctionRow() uint16                          { return 0 }
func (fakeLang) Access() model.DeclaredAccess                 { return model.DeclaredAccessNone }
func (fakeLang) Classify(string, []byte) (lang.Classification, error) {
	return lang.Classification{}, nil
}
func (f fakeLang) Emit(ctx context.Context, _, path string) ([]byte, error) { return f.emit(ctx, path) }

type fakeSource struct{}

func (fakeSource) Read(path string) ([]byte, error) { return []byte(path), nil }

// emitAt runs the unit's emits of n files at width, read by rd when it is set.
func emitAt(ctx context.Context, t *testing.T, width, n int, rd Reader, emit func(ctx context.Context, path string) ([]byte, error)) ([]Output, error) {
	t.Helper()
	return emitShare(ctx, t, width, n, 0, rd, emit)
}

// fakeReader is a unit's reader: decode is called for each output (beside the others'), and what it returns is
// added to read, which the kit must do in path order and one at a time.
type fakeReader struct {
	decode func(o Output) string
	adding atomic.Int32
	read   []string
}

func (r *fakeReader) Decode(o Output) func() {
	d := r.decode(o)
	return func() {
		if r.adding.Add(1) != 1 {
			panic("two outputs added at once")
		}
		r.read = append(r.read, d)
		r.adding.Add(-1)
	}
}

func (*fakeReader) Trees() ([]*ctree.File, error) { return nil, nil }

func (*fakeReader) Held() int64 { return 0 }

// TestEmitSameAtEveryWidth: the outputs are the files' in path order at width 1 and at width 8, though at width 8
// the later files finish first; a file its compiler rejects (the first, the last and some between) is its own
// output's error at both, and every file is emitted exactly once at either width.
func TestEmitSameAtEveryWidth(t *testing.T) {
	const n = 40
	var calls atomic.Int64
	emit := func(_ context.Context, path string) ([]byte, error) {
		calls.Add(1)
		var i int
		if _, err := fmt.Sscanf(path, "f%03d.src", &i); err != nil {
			return nil, err
		}
		for k := 0; k < (n-i)*50; k++ { // the earlier a file, the longer its emit
			runtime.Gosched()
		}
		if i%7 == 3 || i == 0 || i == n-1 {
			return nil, fmt.Errorf("%s does not compile", path)
		}
		return []byte("out of " + path), nil
	}
	text := func(outs []Output) []string {
		var s []string
		for _, o := range outs {
			s = append(s, fmt.Sprintf("%s %q %v", o.Path, o.Bytes, o.Err))
		}
		return s
	}
	one, err := emitAt(context.Background(), t, 1, n, nil, emit)
	require.NoError(t, err)
	require.Equal(t, int64(n), calls.Load())
	eight, err := emitAt(context.Background(), t, 8, n, nil, emit)
	require.NoError(t, err)
	require.Equal(t, int64(2*n), calls.Load())
	require.Len(t, one, n)
	require.Equal(t, "f000.src", one[0].Path)
	require.EqualError(t, one[0].Err, "f000.src does not compile")
	require.EqualError(t, one[n-1].Err, "f039.src does not compile")
	require.Equal(t, "out of f001.src", string(one[1].Bytes))
	require.EqualError(t, one[3].Err, "f003.src does not compile")
	require.Equal(t, text(one), text(eight))
}

// TestEmitRunsAtTheWidth: at width 4 four emits run at once (the first four wait for each other), never more.
func TestEmitRunsAtTheWidth(t *testing.T) {
	var running, peak atomic.Int32
	four := make(chan struct{})
	var once sync.Once
	_, err := emitAt(context.Background(), t, 4, 32, nil, func(context.Context, string) ([]byte, error) {
		now := running.Add(1)
		for {
			p := peak.Load()
			if now <= p || peak.CompareAndSwap(p, now) {
				break
			}
		}
		if now == 4 {
			once.Do(func() { close(four) })
		}
		<-four
		running.Add(-1)
		return nil, nil
	})
	require.NoError(t, err)
	require.Equal(t, int32(4), peak.Load())
}

// TestEmitCancelled: cancelling the run ends the emits; the cancellation is emit's error, and no file is reported
// as failing to compile.
func TestEmitCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var started atomic.Int32
	outs, err := emitAt(ctx, t, 4, 64, nil, func(ctx context.Context, _ string) ([]byte, error) {
		if started.Add(1) == 4 {
			cancel()
		}
		<-ctx.Done()
		return nil, errors.New("the compiler was killed")
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, outs)
	require.Less(t, started.Load(), int32(64), "the emits not yet started never start")
}

// TestEmitPanic: a panic in one emit is emit's error, naming the panic; the other emits end.
func TestEmitPanic(t *testing.T) {
	outs, err := emitAt(context.Background(), t, 4, 16, nil, func(_ context.Context, path string) ([]byte, error) {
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

// TestDecodeSameAtEveryWidth: with a reader, each compiled file's output is decoded where it was emitted and added
// in path order, so the reader reads the same sequence at width 1 and at width 8, though at width 8 the later
// files are decoded first; a file that does not compile is never decoded; and no output returned keeps its bytes.
func TestDecodeSameAtEveryWidth(t *testing.T) {
	const n = 40
	emit := func(_ context.Context, path string) ([]byte, error) {
		var i int
		if _, err := fmt.Sscanf(path, "f%03d.src", &i); err != nil {
			return nil, err
		}
		for k := 0; k < (n-i)*50; k++ { // the earlier a file, the longer its emit
			runtime.Gosched()
		}
		if i%7 == 3 {
			return nil, fmt.Errorf("%s does not compile", path)
		}
		return []byte("out of " + path), nil
	}
	at := func(width int) ([]string, []Output) {
		var decoded atomic.Int64
		rd := &fakeReader{decode: func(o Output) string {
			decoded.Add(1)
			return string(o.Bytes)
		}}
		outs, err := emitAt(context.Background(), t, width, n, rd, emit)
		require.NoError(t, err)
		require.Equal(t, int64(len(rd.read)), decoded.Load(), "every decoded output is added")
		return rd.read, outs
	}
	one, outs := at(1)
	eight, _ := at(8)
	require.Len(t, one, n-6, "f003, f010, f017, f024, f031 and f038 do not compile")
	require.Equal(t, "out of f000.src", one[0])
	require.Equal(t, "out of f004.src", one[3], "after f003, which is not decoded")
	require.Equal(t, one, eight)
	require.Len(t, outs, n)
	for _, o := range outs {
		require.Nil(t, o.Bytes, "%s: a decoded output's bytes are released", o.Path)
	}
	require.EqualError(t, outs[3].Err, "f003.src does not compile")
}

// TestDecodeRunsAtTheWidth: the decoding is part of each file's unit of work, so at width 4 four outputs are decoded
// at once (the first four wait for each other), never more.
func TestDecodeRunsAtTheWidth(t *testing.T) {
	var running, peak atomic.Int32
	four := make(chan struct{})
	var once sync.Once
	rd := &fakeReader{decode: func(Output) string {
		now := running.Add(1)
		for {
			p := peak.Load()
			if now <= p || peak.CompareAndSwap(p, now) {
				break
			}
		}
		if now == 4 {
			once.Do(func() { close(four) })
		}
		<-four
		running.Add(-1)
		return ""
	}}
	_, err := emitAt(context.Background(), t, 4, 32, rd, func(context.Context, string) ([]byte, error) { return nil, nil })
	require.NoError(t, err)
	require.Equal(t, int32(4), peak.Load())
	require.Len(t, rd.read, 32)
}

// TestDecodeCancelled: cancelling the run while outputs are decoded is emit's error; the files not yet emitted are
// neither emitted nor decoded.
func TestDecodeCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var decoded atomic.Int32
	rd := &fakeReader{decode: func(Output) string {
		if decoded.Add(1) == 4 {
			cancel()
		}
		<-ctx.Done()
		return ""
	}}
	outs, err := emitAt(ctx, t, 4, 64, rd, func(context.Context, string) ([]byte, error) { return nil, nil })
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, outs)
	require.Less(t, decoded.Load(), int32(64))
}

// TestDecodePanic: a panic while one output is decoded, or while one is added, is emit's error, naming the panic.
func TestDecodePanic(t *testing.T) {
	rd := &fakeReader{decode: func(o Output) string {
		if o.Path == "f005.src" {
			panic("decoder broke")
		}
		return ""
	}}
	none := func(context.Context, string) ([]byte, error) { return nil, nil }
	outs, err := emitAt(context.Background(), t, 4, 16, rd, none)
	var pe *capacity.PanicError
	require.ErrorAs(t, err, &pe)
	require.Equal(t, "decoder broke", pe.Value)
	require.Nil(t, outs)

	adds := &panicReader{at: "f005.src"}
	outs, err = emitAt(context.Background(), t, 4, 16, adds, none)
	require.ErrorAs(t, err, &pe)
	require.Equal(t, "reader broke", pe.Value)
	require.Nil(t, outs)
}

// panicReader is a reader whose adding of file at panics.
type panicReader struct{ at string }

func (r *panicReader) Decode(o Output) func() {
	return func() {
		if o.Path == r.at {
			panic("reader broke")
		}
	}
}

func (*panicReader) Trees() ([]*ctree.File, error) { return nil, nil }

func (*panicReader) Held() int64 { return 0 }

// TestEmitFailureKinds: a file its language's parser rejected is a failure of the input (deterministic, parse
// recovery); any other error of its Emit, wrapped or not, is the emitter's own (internal, internal failure).
func TestEmitFailureKinds(t *testing.T) {
	rejected := emitFailure("a.src", fmt.Errorf("emit: %w", &Rejected{Err: errors.New("line 1: invalid syntax")}))
	require.Equal(t, run.ClassDeterministic, rejected.Class)
	require.Equal(t, model.ReasonParseRecovery, rejected.Reason)
	require.Contains(t, rejected.Message, "a.src: emit: line 1: invalid syntax")
	fault := emitFailure("b.src", errors.New("signal: killed"))
	require.Equal(t, run.ClassInternal, fault.Class)
	require.Equal(t, model.ReasonInternalFailure, fault.Reason)
	require.Contains(t, fault.Message, "b.src: the emitter failed: signal: killed")
}
