package run

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"path/filepath"
)

// LedgerName is the ledger file of a run directory, the one a run appends to.
const LedgerName = "ledger.jsonl"

// KeptLedgerName is the ledger of a kept run record (KeepLedger): the run's ledger compressed. A run's ledger is
// written uncompressed, a record a line, so a killed process's torn tail is repaired and a status read resumes at
// a byte offset; a kept record is only read whole, after its run, and its lines compress about 7 to 1 (a 440 MB
// ledger of 2026-12-17 kept as 55 MB), where the records of big runs reached 3 GB each uncompressed.
const KeptLedgerName = LedgerName + ".gz"

// ledgerMark is what a kept ledger states of the ledger it was made from, in its gzip header's comment: its size and
// the SHA-256 of its last ledgerTail bytes, so a kept record and a run directory are compared (LedgerMarkOf) without
// decompressing.
type ledgerMark struct {
	Size    int64  `json:"size"`
	TailSHA string `json:"tail_sha256"`
}

// ledgerTail is how much of a ledger's end its mark hashes: far past any one record.
const ledgerTail = 64 << 10

// KeepLedger writes the ledger of run directory src into directory dst as KeptLedgerName, the compressed copy a run's
// kept record holds, written to a temporary file and renamed into place. A run directory with no ledger keeps
// nothing. It returns the ledger's size and the kept file's.
func KeepLedger(src, dst string) (size, kept int64, err error) {
	in, err := os.Open(filepath.Join(src, LedgerName))
	if errors.Is(err, os.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, fmt.Errorf("keeping the ledger of %s: %w", src, err)
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	mark, err := markOfPlain(in)
	if err != nil {
		return 0, 0, fmt.Errorf("keeping the ledger of %s: %w", src, err)
	}
	comment, err := json.Marshal(mark)
	if err != nil {
		return 0, 0, fmt.Errorf("keeping the ledger of %s: %w", src, err)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, 0, fmt.Errorf("keeping the ledger of %s: %w", src, err)
	}
	out, err := os.CreateTemp(dst, KeptLedgerName+".tmp-*")
	if err != nil {
		return 0, 0, fmt.Errorf("keeping the ledger of %s: %w", src, err)
	}
	tmp := out.Name()
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(tmp))
		}
	}()
	zw := gzip.NewWriter(out)
	zw.Name, zw.Comment = LedgerName, string(comment)
	// The mark covers exactly the bytes compressed: a run still appending (it never is when its record is kept) would
	// otherwise leave a mark that names fewer bytes than the file.
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return 0, 0, errors.Join(fmt.Errorf("keeping the ledger of %s: %w", src, err), out.Close())
	}
	if _, err := io.Copy(zw, io.LimitReader(in, mark.Size)); err != nil {
		return 0, 0, errors.Join(fmt.Errorf("compressing the ledger of %s: %w", src, err), out.Close())
	}
	if err := zw.Close(); err != nil {
		return 0, 0, errors.Join(fmt.Errorf("compressing the ledger of %s: %w", src, err), out.Close())
	}
	if err := out.Sync(); err != nil {
		return 0, 0, errors.Join(fmt.Errorf("keeping the ledger of %s: %w", src, err), out.Close())
	}
	st, err := out.Stat()
	if err != nil {
		return 0, 0, errors.Join(fmt.Errorf("keeping the ledger of %s: %w", src, err), out.Close())
	}
	if err := out.Close(); err != nil {
		return 0, 0, fmt.Errorf("keeping the ledger of %s: %w", src, err)
	}
	if err := os.Rename(tmp, filepath.Join(dst, KeptLedgerName)); err != nil {
		return 0, 0, fmt.Errorf("keeping the ledger of %s: %w", src, err)
	}
	return mark.Size, st.Size(), nil
}

// markOfPlain is the mark of an uncompressed ledger file: its size and the hash of its end.
func markOfPlain(f *os.File) (ledgerMark, error) {
	st, err := f.Stat()
	if err != nil {
		return ledgerMark{}, err
	}
	n := min(st.Size(), ledgerTail)
	tail := make([]byte, n)
	if _, err := f.ReadAt(tail, st.Size()-n); err != nil && !errors.Is(err, io.EOF) {
		return ledgerMark{}, err
	}
	sum := sha256.Sum256(tail)
	return ledgerMark{Size: st.Size(), TailSHA: hex.EncodeToString(sum[:])}, nil
}

// HasLedger reports whether run directory out holds a ledger: a run's (LedgerName) or a kept record's
// (KeptLedgerName).
func HasLedger(out string) (bool, error) {
	for _, name := range []string{LedgerName, KeptLedgerName} {
		_, err := os.Stat(filepath.Join(out, name))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("reading the ledger of %s: %w", out, err)
		}
	}
	return false, nil
}

// LedgerMarkOf identifies the ledger of run directory out, uncompressed or kept: two run directories whose marks are
// equal hold the same ledger (the same size and the same end). A kept ledger's mark is read from its header alone.
func LedgerMarkOf(out string) (_ string, err error) {
	f, err := os.Open(filepath.Join(out, LedgerName))
	if err == nil {
		defer func() { err = errors.Join(err, f.Close()) }()
		m, err := markOfPlain(f)
		if err != nil {
			return "", fmt.Errorf("reading the ledger of %s: %w", out, err)
		}
		return fmt.Sprintf("%d %s", m.Size, m.TailSHA), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("reading the ledger of %s: %w", out, err)
	}
	kf, err := os.Open(filepath.Join(out, KeptLedgerName))
	if err != nil {
		return "", fmt.Errorf("reading the ledger of %s: %w", out, err)
	}
	defer func() { err = errors.Join(err, kf.Close()) }()
	zr, err := gzip.NewReader(kf)
	if err != nil {
		return "", fmt.Errorf("reading the kept ledger of %s: %w", out, err)
	}
	var m ledgerMark
	if err := json.Unmarshal([]byte(zr.Comment), &m); err != nil {
		return "", fmt.Errorf("reading the kept ledger of %s: its mark %q: %w", out, zr.Comment, err)
	}
	return fmt.Sprintf("%d %s", m.Size, m.TailSHA), nil
}

// readKeptLedger reads a kept ledger (KeptLedgerName) as ReadLedger reads a run's: each whole, valid record in order,
// stopping at the first line that is not.
func readKeptLedger(path string) iter.Seq2[LedgerRecord, error] {
	return func(yield func(LedgerRecord, error) bool) {
		f, err := os.Open(path)
		if err != nil {
			yield(LedgerRecord{}, fmt.Errorf("opening kept ledger: %w", err))
			return
		}
		defer func() {
			if cerr := f.Close(); cerr != nil {
				yield(LedgerRecord{}, fmt.Errorf("closing kept ledger %s: %w", path, cerr))
			}
		}()
		zr, err := gzip.NewReader(f)
		if err != nil {
			yield(LedgerRecord{}, fmt.Errorf("reading kept ledger %s: %w", path, err))
			return
		}
		br := bufio.NewReaderSize(zr, 1<<20)
		for {
			b, rerr := br.ReadBytes('\n')
			if rerr != nil && !errors.Is(rerr, io.EOF) {
				yield(LedgerRecord{}, fmt.Errorf("reading kept ledger %s: %w", path, rerr))
				return
			}
			r, ok := decodeLine(b)
			if !ok {
				return
			}
			if !yield(r, nil) {
				return
			}
		}
	}
}
