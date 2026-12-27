package capacity

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"runtime/pprof"
	"sync"
	"time"
)

// CPU time per goroutine is not something Go reads: the runtime keeps none, and a unit's work runs on goroutines it
// fans out to. What the runtime does give is its CPU profile, whose every sample is a stretch of one thread's CPU
// time (a SIGPROF per thread for each 10 ms of that thread's CPU, Linux timer_create) charged to the goroutine that
// ran then, with that goroutine's pprof labels; a goroutine inherits the labels of the one that started it. So a
// unit run under a label (pprof.Do) is charged the CPU its goroutines took, sampled: each sample is 10 ms, so a
// unit's CPU is exact to the samples' resolution and unbiased, and the units of a run together are charged what the
// run's goroutines took. What runs on no unit's goroutine (the collector's background workers, the runtime) is no
// unit's.
//
// The process has one CPU profile (pprof.StartCPUProfile refuses a second), so the profile is the sampler's: it
// runs while any account is open (OpenCPU), and is read and started again when one opens or closes, so every account
// is charged from its open up to its close, and the process's CPU over that time is the same samples' sum. An operator's profile of the process (net/http/pprof's, a command's -cpuprofile) is lent
// the profile (LendCPUProfile): the sampler stops its own, the borrower writes the profile it asked for, and the
// sampler reads the same bytes for its accounts. A stretch with no profile running (one that could not start) is
// named in every account open then (CPUMeasure.Gaps): their CPU is then partial, and says so.

// CPUAccount is the CPU the process's profile sampled under one value of a label (OpenCPU), by the value of another.
type CPUAccount struct {
	key, value, by string
	cpu            map[string]time.Duration
	process        time.Duration // every sample's while it was open
	gaps           []string
}

// CPUMeasure is what an account sampled from its open to its close: the CPU of each value of its by label, the
// process's CPU over the same time (every sample's: the account's goroutines', any other's, the collector's and the
// runtime's), and the stretches with no profile running, why (empty: the account was sampled throughout).
type CPUMeasure struct {
	By      map[string]time.Duration
	Process time.Duration
	Gaps    []string
}

// cpuSampler is the process's CPU profile and the accounts open on it.
type cpuSampler struct {
	lend     sync.Mutex // one borrower at a time
	mu       sync.Mutex
	accounts map[*CPUAccount]struct{}
	buf      *bytes.Buffer // the profile the sampler runs; nil when none
	lent     bool          // a borrower runs the profile
}

var sampler = &cpuSampler{accounts: map[*CPUAccount]struct{}{}}

// OpenCPU opens an account of the CPU sampled under label key=value, by the value of label by, starting the
// process's profile if none runs. Close it to read what it sampled.
func OpenCPU(key, value, by string) *CPUAccount {
	a := &CPUAccount{key: key, value: value, by: by, cpu: map[string]time.Duration{}}
	s := sampler
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.buf != nil {
		s.stopLocked() // the profile running is read for the accounts open before: this one's starts now
	}
	s.accounts[a] = struct{}{}
	if !s.lent {
		s.startLocked()
	}
	return a
}

// Close reads the profile up to now into every open account, closes a and returns what it sampled; the profile
// goes on for the other accounts (stopped when none is left). An account closed while the profile is lent
// (LendCPUProfile) is short of the samples since the lend, and names that gap.
func (a *CPUAccount) Close() CPUMeasure {
	s := sampler
	s.mu.Lock()
	if _, open := s.accounts[a]; open {
		if s.buf != nil {
			s.stopLocked()
		}
		if s.lent {
			// the borrower's profile is read when it returns, after this close (a borrower may run the very run
			// closing: waiting for it could never end)
			a.gaps = append(a.gaps, "the CPU profile was lent to an operator's profile when the account closed: the samples since the lend are in that profile only")
		}
		delete(s.accounts, a)
		if len(s.accounts) > 0 && !s.lent {
			s.startLocked()
		}
	}
	s.mu.Unlock()
	return CPUMeasure{By: a.cpu, Process: a.process, Gaps: a.gaps}
}

// LendCPUProfile runs borrow with the process's CPU profile lent to it: the sampler's own profile is stopped first,
// borrow starts the one it wants (pprof.StartCPUProfile, through net/http/pprof or itself) writing it through tee,
// and the sampler reads what was written for its accounts once borrow returns, then runs its own again. A borrower
// whose profile did not run leaves a gap in the accounts open meanwhile. Borrowers take turns.
func LendCPUProfile(borrow func(tee func(io.Writer) io.Writer)) {
	s := sampler
	s.lend.Lock()
	defer s.lend.Unlock()
	s.mu.Lock()
	if s.buf != nil {
		s.stopLocked()
	}
	s.lent = true
	s.mu.Unlock()
	var copied bytes.Buffer
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.lent = false
		if copied.Len() == 0 {
			s.gapLocked("an operator's CPU profile was lent the profile and did not run it")
		} else {
			s.readLocked(copied.Bytes())
		}
		if len(s.accounts) > 0 {
			s.startLocked()
		}
	}()
	borrow(func(w io.Writer) io.Writer { return io.MultiWriter(w, &copied) })
}

// startLocked starts the sampler's profile; one that cannot start (another holds the process's profile, not lent
// it) is a gap in every open account. The caller holds mu.
func (s *cpuSampler) startLocked() {
	buf := new(bytes.Buffer)
	if err := pprof.StartCPUProfile(buf); err != nil {
		s.gapLocked("the CPU profile did not start: " + err.Error())
		return
	}
	s.buf = buf
}

// stopLocked stops the sampler's profile and charges its samples to the open accounts; the caller holds mu.
func (s *cpuSampler) stopLocked() {
	pprof.StopCPUProfile() // returns once the profile is written
	b := s.buf
	s.buf = nil
	s.readLocked(b.Bytes())
}

// readLocked charges a written profile's samples to the open accounts; a profile that cannot be read is a gap in
// each. The caller holds mu.
func (s *cpuSampler) readLocked(profile []byte) {
	samples, err := readCPUProfile(profile)
	if err != nil {
		s.gapLocked("reading the CPU profile: " + err.Error())
		return
	}
	for a := range s.accounts {
		for _, sm := range samples {
			a.process += sm.cpu
			if sm.labels[a.key] == a.value {
				a.cpu[sm.labels[a.by]] += sm.cpu
			}
		}
	}
}

// gapLocked names why a stretch was not sampled in every open account, once each; the caller holds mu.
func (s *cpuSampler) gapLocked(why string) {
	for a := range s.accounts {
		if len(a.gaps) == 0 || a.gaps[len(a.gaps)-1] != why {
			a.gaps = append(a.gaps, why)
		}
	}
}

// cpuSample is one sample of a CPU profile: the CPU it stands for and its string labels.
type cpuSample struct {
	cpu    time.Duration
	labels map[string]string
}

// readCPUProfile reads the samples of a CPU profile as runtime/pprof writes it: a gzipped profile.proto
// (github.com/google/pprof/proto/profile.proto) whose sample values are a count and CPU nanoseconds. Only the fields
// a sample's CPU and labels need are read: Profile.sample_type (1), sample (2) and string_table (6); a Sample's
// value (2) and label (3); a Label's key (1) and str (2); a ValueType's type (1) and unit (2).
func readCPUProfile(b []byte) ([]cpuSample, error) {
	if len(b) == 0 {
		return nil, errors.New("the profile is empty")
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("ungzipping: %w", err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("ungzipping: %w", err)
	}
	type rawSample struct {
		values []int64
		labels [][2]int64 // key, str: string table indexes
	}
	var types [][2]int64 // type, unit
	var samples []rawSample
	var strs []string
	err = protoFields(raw, func(field int, wire int, v uint64, msg []byte) error {
		switch {
		case field == 1 && wire == 2:
			var t [2]int64
			if err := protoFields(msg, func(f, w int, v uint64, _ []byte) error {
				if w == 0 && (f == 1 || f == 2) {
					t[f-1] = int64(v)
				}
				return nil
			}); err != nil {
				return fmt.Errorf("a sample type: %w", err)
			}
			types = append(types, t)
		case field == 2 && wire == 2:
			var s rawSample
			if err := protoFields(msg, func(f, w int, v uint64, m []byte) error {
				switch {
				case f == 2 && w == 0:
					s.values = append(s.values, int64(v))
				case f == 2 && w == 2: // packed
					for len(m) > 0 {
						x, n := binary.Uvarint(m)
						if n <= 0 {
							return errors.New("a packed value is cut")
						}
						s.values, m = append(s.values, int64(x)), m[n:]
					}
				case f == 3 && w == 2:
					var l [2]int64
					if err := protoFields(m, func(lf, lw int, lv uint64, _ []byte) error {
						if lw == 0 && (lf == 1 || lf == 2) {
							l[lf-1] = int64(lv)
						}
						return nil
					}); err != nil {
						return fmt.Errorf("a label: %w", err)
					}
					s.labels = append(s.labels, l)
				}
				return nil
			}); err != nil {
				return fmt.Errorf("a sample: %w", err)
			}
			samples = append(samples, s)
		case field == 6 && wire == 2:
			strs = append(strs, string(msg))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	str := func(i int64) (string, error) {
		if i < 0 || i >= int64(len(strs)) {
			return "", fmt.Errorf("string %d of a %d-string table", i, len(strs))
		}
		return strs[i], nil
	}
	col := -1
	for i, t := range types {
		typ, err := str(t[0])
		if err != nil {
			return nil, err
		}
		unit, err := str(t[1])
		if err != nil {
			return nil, err
		}
		if typ == "cpu" && unit == "nanoseconds" {
			col = i
		}
	}
	if col < 0 {
		return nil, errors.New("no cpu/nanoseconds sample type")
	}
	out := make([]cpuSample, 0, len(samples))
	for _, s := range samples {
		if col >= len(s.values) {
			return nil, fmt.Errorf("a sample holds %d values of %d types", len(s.values), len(types))
		}
		sm := cpuSample{cpu: time.Duration(s.values[col]), labels: map[string]string{}}
		for _, l := range s.labels {
			k, err := str(l[0])
			if err != nil {
				return nil, err
			}
			v, err := str(l[1])
			if err != nil {
				return nil, err
			}
			sm.labels[k] = v
		}
		out = append(out, sm)
	}
	return out, nil
}

// protoFields calls fn with each field of protobuf message b: its number, wire type, and its varint value (wire 0)
// or its bytes (wire 2). Fixed-width fields are skipped; groups are refused.
func protoFields(b []byte, fn func(field, wire int, v uint64, msg []byte) error) error {
	for len(b) > 0 {
		tag, n := binary.Uvarint(b)
		if n <= 0 {
			return errors.New("a field tag is cut")
		}
		b = b[n:]
		field, wire := int(tag>>3), int(tag&7)
		switch wire {
		case 0:
			v, n := binary.Uvarint(b)
			if n <= 0 {
				return fmt.Errorf("field %d's varint is cut", field)
			}
			b = b[n:]
			if err := fn(field, wire, v, nil); err != nil {
				return err
			}
		case 1:
			if len(b) < 8 {
				return fmt.Errorf("field %d's 8 bytes are cut", field)
			}
			b = b[8:]
		case 2:
			l, n := binary.Uvarint(b)
			if n <= 0 || uint64(len(b)-n) < l {
				return fmt.Errorf("field %d's bytes are cut", field)
			}
			msg := b[n : n+int(l)]
			b = b[n+int(l):]
			if err := fn(field, wire, 0, msg); err != nil {
				return err
			}
		case 5:
			if len(b) < 4 {
				return fmt.Errorf("field %d's 4 bytes are cut", field)
			}
			b = b[4:]
		default:
			return fmt.Errorf("field %d has wire type %d", field, wire)
		}
	}
	return nil
}
