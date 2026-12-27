package front

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// TestDepRecordRoundTrip: a dependent emit record reads back as written, and a truncated one is corrupt, never a
// shorter record.
func TestDepRecordRoundTrip(t *testing.T) {
	r := &depRecord{form: emitOutput, payload: []byte(`{"path":"a"}`),
		iface: EmitInterface{Digest: [32]byte{1}, Reads: []string{"b.src", "c.src"}, Supers: []string{"b.src"}, Whole: true},
		on:    []depOn{{"b.src", [32]byte{2}}, {"c.src", [32]byte{3}}}}
	b := r.encode()
	got, err := readDepRecord(b)
	require.NoError(t, err)
	require.Equal(t, r, got)
	for n := range len(b) {
		_, err := readDepRecord(b[:n])
		require.Error(t, err, "a record cut at %d bytes", n)
	}
}

// TestDependsOnClosesOverSupertypes: a file depends on the files it read and on the supertypes' files of every file
// in that set, transitively (a.src reads b.src, whose class extends c's, which extends d's), never on what a file it
// read itself read, and never on itself; a file read with no interface (its emit failed) is a dependency under the
// zero digest.
func TestDependsOnClosesOverSupertypes(t *testing.T) {
	ifaces := map[string]EmitInterface{
		"a.src": {Digest: [32]byte{'a'}, Supers: []string{"b.src"}},
		"b.src": {Digest: [32]byte{'b'}, Supers: []string{"c.src"}, Reads: []string{"e.src"}},
		"c.src": {Digest: [32]byte{'c'}, Supers: []string{"d.src"}},
		"d.src": {Digest: [32]byte{'d'}, Supers: []string{"a.src"}},
		"e.src": {Digest: [32]byte{'e'}},
	}
	require.Equal(t, []depOn{{"b.src", [32]byte{'b'}}, {"c.src", [32]byte{'c'}}, {"d.src", [32]byte{'d'}}, {"f.src", [32]byte{}}},
		dependsOn("a.src", []string{"b.src", "f.src"}, ifaces))
}

// chainLang is a Dependent language over a chain of files: file i reads file i-1. A file's output states its own
// interface text and, when folds, the interfaces of what it read too (a constant folded from another file's), so a
// change of the first file's interface reaches every file down the chain. It counts its processes and the memory
// each was given.
type chainLang struct {
	fakeLang
	text      map[string][2]string // a file's interface and body
	folds     bool
	launches  *atomic.Int64
	mem       *[]int64
	perFile   int64
	leastFull int
}

func chainIndex(p string) int {
	var i int
	if _, err := fmt.Sscanf(p, "f%03d.src", &i); err != nil {
		panic(err)
	}
	return i
}

func (c chainLang) iface(p string) string {
	t := c.text[p][0]
	if i := chainIndex(p); c.folds && i > 0 && i < 6 {
		t += "+" + c.iface(fmt.Sprintf("f%03d.src", i-1))
	}
	return t
}

func (c chainLang) BatchMemory(n, _ int) int64            { return int64(n) * c.perFile }
func (c chainLang) Context(string, []string) (int, error) { return 0, nil }
func (c chainLang) MinBatch() int                         { return c.leastFull }
func (c chainLang) EmitBatch(_ context.Context, _ string, _, paths []string, mem int64,
	out func(string, []byte, error) error) error {
	c.launches.Add(1)
	*c.mem = append(*c.mem, mem)
	for _, p := range paths {
		if err := out(p, []byte(c.iface(p)+"\n"+c.text[p][1]), nil); err != nil {
			return err
		}
	}
	return nil
}
func (c chainLang) EmitInputs() []byte                          { return nil }
func (c chainLang) EmitDeps(string, []string) (EmitDeps, error) { return chainDeps{}, nil }

type chainDeps struct{}

func (chainDeps) Env(string) []byte { return nil }

// Read: the first six files form the chain (file i reads file i-1); the rest read nothing.
func (chainDeps) Read(p string, b []byte) (EmitInterface, error) {
	iface, _, _ := strings.Cut(string(b), "\n")
	in := EmitInterface{Digest: sha256.Sum256([]byte(iface))}
	if i := chainIndex(p); i > 0 && i < 6 {
		in.Reads = []string{fmt.Sprintf("f%03d.src", i-1)}
	}
	return in, nil
}

// memUnit is a unit whose sub-units are kept in memory, across the runs it is given to.
type memUnit struct {
	run.Unit
	mu    sync.Mutex
	cache map[run.Key][]byte
	wrote map[run.Counter]int64 // what the runs given it reported (Wrote)
}

func (u *memUnit) Wrote(c run.Counter, n int64) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.wrote == nil {
		u.wrote = map[run.Counter]int64{}
	}
	u.wrote[c] += n
	return nil
}

func (u *memUnit) Cached(_ model.Stage, k run.Key) ([]byte, bool, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	b, ok := u.cache[k]
	return b, ok, nil
}

func (u *memUnit) SubReuse(id run.UnitID, k run.Key, holds func([]byte) (bool, error), work func() ([]byte, error)) (run.Result, error) {
	u.mu.Lock()
	b, ok := u.cache[k]
	u.mu.Unlock()
	if ok && holds != nil {
		var err error
		if ok, err = holds(b); err != nil {
			return run.Result{}, err
		}
	}
	if ok {
		return run.Result{ID: id, Key: k, State: run.StateReused, Output: b}, nil
	}
	out, err := work()
	if err != nil {
		return run.Result{}, err
	}
	u.mu.Lock()
	u.cache[k] = out
	u.mu.Unlock()
	return run.Result{ID: id, Key: k, State: run.StateDone, Output: out}, nil
}

func (u *memUnit) Profile() *run.Profile { return nil }

// TestDependentEmitLaunches: a dependent language's emit after a change starts one process for the changed file and
// the files reading it, sized as a full emit's batch, and one more per step a change of declarations cascades beyond
// those readers; never one per file, never one per reader. A chain of six files and four leaves; the full emit is one
// batch of all ten.
func TestDependentEmitLaunches(t *testing.T) {
	const n, perFile = 10, 1 << 20
	for _, c := range []struct {
		name        string
		folds       bool
		iface, body string // the first file's new interface and body ("" keeps it)
		launches    int64
		// the rounds and files the run's report states
		rounds, files int64
	}{
		{name: "a body edit", body: "b2", launches: 1, rounds: 1, files: 2},
		{name: "an interface edit its readers do not pass on", iface: "i2", launches: 1, rounds: 1, files: 2},
		// f1 folds f0's interface into its own, so does f2 f1's, and so on: round 1 emits f0 and f1, then one round each
		// for f2..f5
		{name: "an interface edit folded down the chain", folds: true, iface: "i2", launches: 5, rounds: 5, files: 6},
	} {
		t.Run(c.name, func(t *testing.T) {
			text := map[string][2]string{}
			for i := range n {
				text[fmt.Sprintf("f%03d.src", i)] = [2]string{"i", "b"}
			}
			var launches atomic.Int64
			var mem []int64
			l := chainLang{text: text, folds: c.folds, launches: &launches, mem: &mem, perFile: perFile, leastFull: 1}
			u := &memUnit{cache: map[run.Key][]byte{}}
			emit := func() []string {
				lim, err := capacity.Effective(1<<34, 1)
				require.NoError(t, err)
				s := &steps{l: &Language{h: l}, lim: lim}
				for i := range n {
					p := fmt.Sprintf("f%03d.src", i)
					s.files = append(s.files, lang.File{Path: p, Content: sha256.Sum256([]byte(text[p][0] + text[p][1]))})
				}
				outs, err := s.emit(context.Background(), u, fakeSource{}, nil)
				require.NoError(t, err)
				require.Len(t, outs, n)
				var got []string
				for _, o := range outs {
					got = append(got, string(o.Bytes))
				}
				return got
			}
			emit()
			require.Equal(t, int64(1), launches.Load(), "the full emit is one batch")
			full := mem[0]
			launches.Store(0)
			u.wrote = nil
			mem = nil
			p0 := "f000.src"
			nt := text[p0]
			if c.iface != "" {
				nt[0] = c.iface
			}
			if c.body != "" {
				nt[1] = c.body
			}
			text[p0] = nt
			warm := emit()
			require.Equal(t, c.launches, launches.Load(), "processes started")
			// the run's report says so: the rounds, the processes and the files this run's emit took
			require.Equal(t, map[run.Counter]int64{run.CountEmitRounds: c.rounds, run.CountEmitProcesses: c.launches,
				run.CountEmitFiles: c.files}, u.wrote)
			for _, m := range mem {
				require.Equal(t, full, m, "a round's process holds a full batch's memory")
			}
			// the outputs equal a cold emit's
			cold := &memUnit{cache: map[run.Key][]byte{}}
			u = cold
			launches.Store(0)
			require.Equal(t, emit(), warm, "the warm emit's outputs are a cold emit's")
		})
	}
}
