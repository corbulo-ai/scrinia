package front

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// EmitsAlone is what a language implements when its emitter (a Compiler) reads the file it emits and nothing else
// of the checkout (Python's: one interpreter per file, isolated): a file's output is then a function of its own text
// and the emitter's inputs, and it is kept as the file's emit record, so an unchanged file is not emitted again. A
// language whose emitter reads other files (a C file's headers) does not implement it and emits every file.
type EmitsAlone interface {
	// EmitInputs are what the language hands its emitter besides the file (Python's node-class list): part of each
	// record's key, as the file is.
	EmitInputs() []byte
}

// An emit record is a compiled file's emit, kept as a sub-unit of the resolve unit (emit <path>) so a file whose
// emit inputs did not change is not emitted again: the emitter's output, or the text of the parser's rejection.
// Only those two are recorded: any other failure of the emitter (it crashed, was killed) is the run's, and the file
// is emitted again next run.
const (
	emitOutput   byte = 1
	emitRejected byte = 2
)

// emitRecord encodes an emit record: its form, then the output's bytes or the rejection's text.
func emitRecord(form byte, payload []byte) []byte {
	out := make([]byte, 0, 1+binary.MaxVarintLen64+len(payload))
	out = append(out, form)
	out = binary.AppendUvarint(out, uint64(len(payload)))
	return append(out, payload...)
}

// readEmitRecord decodes an emit record.
func readEmitRecord(b []byte) (form byte, payload []byte, err error) {
	if len(b) < 2 || (b[0] != emitOutput && b[0] != emitRejected) {
		return 0, nil, fmt.Errorf("%w: an emit record of form %v", store.ErrCorrupt, b[:min(len(b), 1)])
	}
	n, k := binary.Uvarint(b[1:])
	if k <= 0 || uint64(len(b)-1-k) != n {
		return 0, nil, fmt.Errorf("%w: an emit record's payload", store.ErrCorrupt)
	}
	return b[0], b[1+k:], nil
}

// emitKey is the emit record key of the file at path with content (its bytes' SHA-256): the language's version
// (Hooks.Code; the emitter's identity is in it), the language's emitter inputs (EmitsAlone), and the file. Nothing
// else enters: the emitter reads the file alone, a repository file and a library file alike.
func (s *steps) emitKey(path string, content model.Hash, alone EmitsAlone) run.Key {
	v := s.l.Version()
	return run.KeyOf([]byte("emit"), v[:], alone.EmitInputs(), []byte(path), content[:])
}

// emitFile is comp's Emit of file p, reused from its emit record when the language emits a file alone (EmitsAlone)
// and ru's cache holds one (ru nil: a test of the emits alone, nothing kept). A record is read whatever the run's mode (run.Unit.Cached): it holds every input of
// the emit. It is called from several files' units of work at once (run.Unit.Sub).
func (s *steps) emitFile(ctx context.Context, ru run.Unit, comp Compiler, dir, p string) ([]byte, error) {
	alone, ok := s.l.h.(EmitsAlone)
	if ru == nil || !ok {
		return comp.Emit(ctx, dir, p)
	}
	f, ok := s.byPath[p]
	if !ok {
		return nil, fmt.Errorf("%s: emitted, and no file of the unit", p)
	}
	return emitRecorded(ctx, ru, "emit "+p, s.emitKey(f.Path, f.Content, alone), func() ([]byte, error) { return comp.Emit(ctx, dir, p) })
}

// emitRecorded is emit's output, reused from the emit record under key when ru's cache (or its base) holds one, else
// emitted and kept as the sub-unit name: the emitter's output, or its parser's rejection. Any other failure of the
// emitter is the run's, and nothing is kept: the file is emitted again next run.
func emitRecorded(ctx context.Context, ru run.Unit, name string, key run.Key, emit func() ([]byte, error)) ([]byte, error) {
	id := run.UnitID{Step: model.StageResolve, Kind: run.UnitFile, Name: name}
	rec, ok, err := ru.Cached(model.StageResolve, key)
	if err != nil {
		return nil, err
	}
	if !ok {
		b, err := emit()
		// what this run's emit did (run.CountEmitFiles): one process per file emitted
		if werr := errors.Join(ru.Wrote(run.CountEmitFiles, 1), ru.Wrote(run.CountEmitProcesses, 1)); werr != nil {
			return nil, werr
		}
		var rej *Rejected
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err() // cancelled: no failure of the file, and nothing to keep
		case err == nil:
			rec = emitRecord(emitOutput, b)
		case errors.As(err, &rej):
			rec = emitRecord(emitRejected, []byte(err.Error()))
		default:
			// the emitter's own failure: the file's translation records it (emitFailure), and nothing is kept, so the
			// next run emits the file again; the resolve unit's own sub-units never fail
			return nil, err
		}
		res, err := ru.Sub(id, key, func() ([]byte, error) { return rec, nil })
		if err != nil {
			return nil, err
		}
		if res.State == run.StateFailed {
			return nil, fmt.Errorf("%s: its emit record failed: %w", name, res.Err)
		}
		rec = res.Output
	}
	form, payload, err := readEmitRecord(rec)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if form == emitRejected {
		// the text the rejection had when it was recorded: the file's translation failure is the same failure
		return nil, &Rejected{Err: rejection(payload)}
	}
	return payload, nil
}

// rejection is a recorded rejection's error: its text as it was recorded.
func rejection(text []byte) error { return errors.New(string(text)) }

// asRejected reports whether err is a parser's rejection (Rejected), setting rej.
func asRejected(err error, rej **Rejected) bool { return errors.As(err, rej) }
