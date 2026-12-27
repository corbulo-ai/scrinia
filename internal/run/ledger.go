package run

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"iter"
	"os"
	"path/filepath"
	"time"
)

// LedgerRecord is one ledger line (I1). Enums are written by name. Operator programs read a run's ledger through
// ReadLedger.
type LedgerRecord struct {
	Seq       int64            `json:"seq"`
	Run       string           `json:"run,omitempty"` // the run identity, on opened and closed only (a ledger is one run's)
	Event     string           `json:"event"`         // opened, step-started, step-finished, unit-started, unit-finished, limit-hit, repaired, closed
	Step      string           `json:"step,omitempty"`
	Phase     string           `json:"phase,omitempty"` // the step within its stage (Step.Phase)
	Unit      string           `json:"unit,omitempty"`
	Kind      string           `json:"kind,omitempty"`
	Key       string           `json:"key,omitempty"`
	State     string           `json:"state,omitempty"`
	Attempt   int              `json:"attempt,omitempty"`
	Start     *time.Time       `json:"start,omitempty"`
	End       *time.Time       `json:"end,omitempty"`
	DurNS     int64            `json:"dur_ns,omitempty"`
	CheckNS   int64            `json:"check_ns,omitempty"` // a unit's reuse decision (UnitFinished.Check)
	Refused   bool             `json:"refused,omitempty"`  // it ran though the cache held its output (UnitFinished.Refused)
	Work      map[string]int64 `json:"work,omitempty"`
	Charged   int64            `json:"charged,omitempty"` // a unit's admitted cost; unit-charged: its charge beyond it at the time
	Peak      int64            `json:"peak,omitempty"`    // unit-finished: live heap; unit-charged: the most charge since the last
	Class     string           `json:"class,omitempty"`
	Reason    string           `json:"reason,omitempty"`
	Message   string           `json:"message,omitempty"`
	Stack     string           `json:"stack,omitempty"`
	Limit     string           `json:"limit,omitempty"`
	Outcome   string           `json:"outcome,omitempty"`
	MemLimit  *int64           `json:"gomemlimit,omitempty"` // opened: the process's GOMEMLIMIT in bytes (math.MaxInt64: none set)
	GCPercent *int64           `json:"gogc,omitempty"`       // opened: the process's GOGC percent (-1: off)
	Units     int              `json:"units,omitempty"`
	UnitPhase string           `json:"unit_phase,omitempty"`  // a progress record's phase of the unit's own work (Progress.Phase)
	At        *time.Time       `json:"at,omitempty"`          // when a progress record was stated (Progress.At)
	PStep     string           `json:"parent_step,omitempty"` // a sub-unit's unit: its step
	Parent    string           `json:"parent,omitempty"`      // a sub-unit's unit: its name
}

// line is the framing of one record: the record's exact bytes and their CRC-32C, so a torn or corrupt line is
// detected on read.
type line struct {
	CRC string          `json:"crc"`
	R   json.RawMessage `json:"r"`
}

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

func encodeLine(r LedgerRecord) ([]byte, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("encoding ledger record: %w", err)
	}
	out, err := json.Marshal(line{CRC: fmt.Sprintf("%08x", crc32.Checksum(body, castagnoli)), R: body})
	if err != nil {
		return nil, fmt.Errorf("framing ledger record: %w", err)
	}
	return append(out, '\n'), nil
}

// readLedger returns the valid records of a ledger file and the byte length of its valid prefix. Reading stops at
// the first line that is incomplete, malformed or fails its CRC: that line and every later one are a torn tail.
func readLedger(path string) (recs []LedgerRecord, valid int64, dropped int, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, 0, nil
	}
	if err != nil {
		return nil, 0, 0, fmt.Errorf("opening ledger: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	br := bufio.NewReader(f)
	torn := false
	for {
		b, rerr := br.ReadBytes('\n')
		if len(b) == 0 && errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return nil, 0, 0, fmt.Errorf("reading ledger: %w", rerr)
		}
		if torn {
			dropped++
			continue
		}
		r, ok := decodeLine(b)
		if !ok {
			torn = true
			dropped++
			continue
		}
		recs = append(recs, r)
		valid += int64(len(b))
	}
	return recs, valid, dropped, nil
}

func decodeLine(b []byte) (LedgerRecord, bool) {
	if !bytes.HasSuffix(b, []byte("\n")) {
		return LedgerRecord{}, false
	}
	var l line
	if err := json.Unmarshal(b, &l); err != nil {
		return LedgerRecord{}, false
	}
	if fmt.Sprintf("%08x", crc32.Checksum(l.R, castagnoli)) != l.CRC {
		return LedgerRecord{}, false
	}
	var r LedgerRecord
	if err := json.Unmarshal(l.R, &r); err != nil {
		return LedgerRecord{}, false
	}
	return r, true
}

// ReadLedger reads the whole, valid records of the ledger in run directory out, in order, as the run's status reads
// them (Status): it stops at the first line that is not whole or fails its CRC (a writer mid-line, or a torn tail). A
// ledger that does not exist yields nothing; the error is a failure to read it. A kept run record's directory holds
// its ledger compressed (KeptLedgerName, KeepLedger): read the same way when the directory holds no uncompressed one.
func ReadLedger(out string) iter.Seq2[LedgerRecord, error] {
	plain := filepath.Join(out, LedgerName)
	if _, err := os.Stat(plain); errors.Is(err, os.ErrNotExist) {
		kept := filepath.Join(out, KeptLedgerName)
		if _, err := os.Stat(kept); err == nil {
			return readKeptLedger(kept)
		}
	}
	return readLedgerFrom(plain, 0, nil)
}

// readLedgerFrom reads the ledger file at path from byte off, yielding each whole, valid record and telling advanced
// (when set) each record's line length before it is yielded; it stops at the first line that is not whole or valid.
// The file is read in batches of ledgerBatch bytes, each opened, read and closed before its records are yielded, so a
// reader that stops early leaves no file open and every read or close failure is yielded.
func readLedgerFrom(path string, off int64, advanced func(n int)) iter.Seq2[LedgerRecord, error] {
	return func(yield func(LedgerRecord, error) bool) {
		for {
			recs, lens, more, err := readLedgerBatch(path, off)
			if err != nil {
				yield(LedgerRecord{}, err)
				return
			}
			for i, r := range recs {
				off += int64(lens[i])
				if advanced != nil {
					advanced(lens[i])
				}
				if !yield(r, nil) {
					return
				}
			}
			if !more {
				return
			}
		}
	}
}

// ledgerBatch is how many bytes of ledger lines one read holds before its records are yielded: a few thousand records.
const ledgerBatch = 4 << 20

// readLedgerBatch reads the whole, valid records of the ledger file at path from byte off until ledgerBatch bytes are
// read (more: the file may hold more), a line that is not whole or valid, or the file's end. A missing file has none.
func readLedgerBatch(path string, off int64) (recs []LedgerRecord, lens []int, more bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("opening ledger: %w", err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing ledger: %w", cerr))
		}
	}()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil, nil, false, fmt.Errorf("seeking ledger: %w", err)
	}
	br := bufio.NewReader(f)
	read := 0
	for read < ledgerBatch {
		b, rerr := br.ReadBytes('\n')
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return nil, nil, false, fmt.Errorf("reading ledger: %w", rerr)
		}
		r, ok := decodeLine(b)
		if !ok {
			return recs, lens, false, nil
		}
		recs, lens = append(recs, r), append(lens, len(b))
		read += len(b)
	}
	return recs, lens, true, nil
}

// closedTail is how much of a ledger's end endsClosed reads: far more than a closed record's line.
const closedTail = 64 << 10

// endsClosed reports whether the ledger file ends in a whole, valid closed record: the last process closed its run.
// It reads the file's end only.
func endsClosed(path string) (closed bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("opening ledger: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	st, err := f.Stat()
	if err != nil {
		return false, fmt.Errorf("reading ledger: %w", err)
	}
	n := min(st.Size(), closedTail)
	tail := make([]byte, n)
	if _, err := f.ReadAt(tail, st.Size()-n); err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("reading ledger: %w", err)
	}
	if !bytes.HasSuffix(tail, []byte("\n")) {
		return false, nil
	}
	start := bytes.LastIndexByte(tail[:len(tail)-1], '\n') + 1
	if start == 0 && n < st.Size() {
		return false, nil // the last line is longer than the tail read: no closed record
	}
	r, ok := decodeLine(tail[start:])
	return ok && r.Event == "closed", nil
}

// ledgerWriter appends records to the ledger file.
type ledgerWriter struct {
	f   *os.File
	seq int64
	run string
}

// openLedger opens the ledger for appending and returns the records a resumed run still needs. The ledger is one
// run's: when the process before closed its run (the file ends in a whole closed record), nothing of it is needed
// (its outputs are in the cache, its report in the run directory), so the ledger starts empty and the file is never
// read: a run directory used again and again holds one run's records, not every run's. A run that did not close
// (a killed process) is resumed: its torn tail is repaired and its records returned (the attempts already made).
func openLedger(path, run string) (*ledgerWriter, []LedgerRecord, int, error) {
	closed, err := endsClosed(path)
	if err != nil {
		return nil, nil, 0, err
	}
	var recs []LedgerRecord
	var valid int64
	dropped := 0
	if !closed {
		if recs, valid, dropped, err = readLedger(path); err != nil {
			return nil, nil, 0, err
		}
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("opening ledger for append: %w", err)
	}
	if err := f.Truncate(valid); err != nil {
		return nil, nil, 0, errors.Join(fmt.Errorf("truncating torn ledger tail: %w", err), f.Close())
	}
	if _, err := f.Seek(valid, io.SeekStart); err != nil {
		return nil, nil, 0, errors.Join(fmt.Errorf("seeking ledger end: %w", err), f.Close())
	}
	var seq int64
	if n := len(recs); n > 0 {
		seq = recs[n-1].Seq
	}
	return &ledgerWriter{f: f, seq: seq, run: run}, recs, dropped, nil
}

func (w *ledgerWriter) append(r LedgerRecord) error {
	w.seq++
	r.Seq = w.seq
	if r.Event == "opened" || r.Event == "closed" {
		r.Run = w.run // every other record is of the run its ledger holds (it repeated 140 bytes on millions of records)
	}
	b, err := encodeLine(r)
	if err != nil {
		return err
	}
	if _, err := w.f.Write(b); err != nil {
		return fmt.Errorf("appending to ledger: %w", err)
	}
	return nil
}

func (w *ledgerWriter) sync() error {
	if err := w.f.Sync(); err != nil {
		return fmt.Errorf("syncing ledger: %w", err)
	}
	return nil
}

func (w *ledgerWriter) close() error {
	return errors.Join(w.sync(), w.f.Close())
}
