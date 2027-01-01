package gql_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestGQL_StateAtACalleesEntry: what a caller wrote into an object is there when a function it calls reads the object as a
// whole or by a part, however the two name it. Each function ending in a line marked "here" reads the token made on the line
// marked with its name; a line marked "not here" reads an object the token was replaced in.
func TestGQL_StateAtACalleesEntry(t *testing.T) {
	t.Parallel()
	for _, p := range []struct {
		lang, file string
		beside     map[string]string
		text       string
	}{
		{"go", "m.go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n"}, `package m

type token struct{ n int }

func makeA() *token { return &token{} }
func makeB() *token { return &token{} }
func makeC() *token { return &token{} }
func makeD() *token { return &token{} }
func makeE() *token { return &token{} }
func makeF() *token { return &token{} }

type part struct{ tok *token }

type server struct {
	host *token
	info part
}

func whole(s *server) server { return *s }

func a(s *server) {
	s.host = makeA()
	takeA(whole(s).host)
}

func takeA(t *token) { println(t.n) } // makeA

func b(s *server) {
	s.info.tok = makeB()
	takeB(whole(s).info.tok)
}

func takeB(t *token) { println(t.n) } // makeB

func infoOf(s *server) part { return s.info }

func c(s *server) {
	s.info.tok = makeC()
	takeC(infoOf(s).tok)
}

func takeC(t *token) { println(t.n) } // makeC

func hostOf(s *server) *token { return s.host }

func d(s *server) {
	*s = server{host: makeD()}
	takeD(hostOf(s))
}

func takeD(t *token) { println(t.n) } // makeD

func tokOf(s *server) *token { return s.info.tok }

func e(s *server) {
	s.info = part{tok: makeE()}
	takeE(tokOf(s))
}

func takeE(t *token) { println(t.n) } // makeE

func emptied(s *server) server {
	s.host = nil
	return *s
}

func f(s *server) {
	s.host = makeF()
	takeF(emptied(s).host)
}

func takeF(t *token) { println(t.n) } // not makeF
`},
		{"c++", "m.cpp", nil, `struct Token { int n; };

Token *makeA() { return new Token{1}; }
Token *makeB() { return new Token{1}; }
Token *makeF() { return new Token{1}; }

struct Plain { Token *host; };

void takeA(Token *t) { t->n = 1; } // makeA

void takeB(Token *t) { t->n = 1; } // makeB

void takeF(Token *t) { t->n = 1; } // not makeF

Plain returned(Token *b) {
  Plain c;
  c.host = b;
  return c;
}

void a() {
  Plain p = returned(makeA());
  takeA(p.host);
}

void b() {
  Plain p;
  p.host = makeB();
  Plain q = p;
  takeB(q.host);
}

void f() {
  Plain p;
  p.host = makeF();
  p.host = nullptr;
  Plain q = p;
  takeF(q.host);
}
`},
		{"go, a field of a field", "m.go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n"}, `package m

import "time"

type state struct {
	msgs, firstSeq uint64
	firstTime      time.Time
	lastTime       time.Time
}

type store struct{ state state }

func makeG() int64 { return 7 }

func (s *store) put(seq uint64, ts int64) {
	now := time.Unix(0, ts).UTC()
	if s.state.msgs == 0 {
		s.state.firstSeq = seq
		s.state.firstTime = now
	}
	s.state.msgs++
	s.state.lastTime = now
	s.limit()
}

func (s *store) limit() {
	n := s.state.msgs
	printed(n)
	s.first()
}

func (s *store) first() { s.remove(s.state.firstSeq) }

func (s *store) remove(seq uint64) { println(seq) } // not makeG

func printed(n uint64) { println(n) } // not makeG

func (s *store) oldest() time.Time { return s.state.firstTime } // makeG

func use(s *store) {
	s.put(1, makeG())
	println(s.oldest().Unix())
}
`},
		{"go, read out of the field beside", "m.go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n"}, `package m

import (
	"sync"
	"sync/atomic"
	"time"
)

type id struct {
	seq uint64
	ts  int64
}

type block struct {
	first, last id
	mu          sync.RWMutex
	msgs, bytes uint64
	fs          *store
}

type state struct {
	Msgs, Bytes, FirstSeq, LastSeq uint64
	FirstTime, LastTime            time.Time
}

type store struct {
	state  state
	blocks []*block
}

func makeH() int64 { return 7 }

func (s *store) put(ts int64) {
	now := time.Unix(0, ts).UTC()
	if s.state.Msgs == 0 {
		s.state.FirstTime = now
	}
	s.state.LastTime = now
	s.recount()
}

func (s *store) recount() {
	s.state.FirstSeq, s.state.LastSeq = 0, 0
	for _, b := range s.blocks {
		b.mu.RLock()
		first := s.state.Msgs == 0 && b.msgs > 0
		s.state.Msgs += b.msgs
		s.state.Bytes += b.bytes
		seq := atomic.LoadUint64(&b.first.seq)
		if first || s.state.FirstSeq == 0 {
			s.state.FirstSeq = seq
			s.state.FirstTime = time.Unix(0, b.first.ts).UTC()
		}
		loaded(seq)
		b.mu.RUnlock()
	}
}

func loaded(n uint64) { println(n) } // not makeH

func (s *store) latest() time.Time { return s.state.LastTime } // makeH

func use(s *store) {
	s.put(makeH())
	println(s.latest().Unix())
}
`},
		{"rust, the field beside, one struct further in", "src/lib.rs", map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"}, `use std::cell::RefCell;

pub struct Term { b: u8 }

fn makeI() -> Term { Term { b: 1 } }

pub struct Config { term: Term, buffer: RefCell<Vec<u8>> }

pub struct Searcher { config: Config }

impl Searcher {
    fn run(&self) {
        let b = self.config.buffer.borrow_mut();
        filled(b.len());
        ended(&self.config.term);
    }
}

fn filled(n: usize) { println!("{}", n); } // not makeI

fn ended(t: &Term) { println!("{}", t.b); } // makeI

fn built(t: Term) -> Searcher {
    let config = Config { term: t, buffer: RefCell::new(vec![]) };
    Searcher { config: config }
}

pub fn go() {
    let s = built(makeI());
    s.run();
}
`},
		{"rust, a place not known inside a field", "src/lib.rs", map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"}, `use std::cell::RefCell;

pub struct Term { b: u8 }

fn makeJ() -> Term { Term { b: 1 } }

pub struct Lines { term: Term }

pub struct Searcher { lines: RefCell<Lines>, buffer: RefCell<Vec<u8>> }

impl Searcher {
    fn run(&self) {
        let b = self.buffer.borrow_mut();
        filled(b.len());
        let l = self.lines.borrow();
        ended(&l.term);
    }
}

fn filled(n: usize) { println!("{}", n); } // not makeJ

fn ended(t: &Term) { println!("{}", t.b); } // makeJ

fn built(t: Term) -> Searcher {
    let lines = Lines { term: t };
    Searcher { lines: RefCell::new(lines), buffer: RefCell::new(vec![]) }
}

pub fn go() {
    let s = built(makeJ());
    s.run();
}
`},
		{"go, a struct read out of the one around it", "m.go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n"}, `package m

type state struct {
	msgs int64
	last int64
}

type block struct{ n int64 }

type store struct {
	state state
	block *block
}

func makeK() int64 { return 7 }

func (s *store) put(at int64) {
	s.state.last = at
	s.limit(s.block)
}

func (s *store) limit(b *block) {
	*b = block{}
	for n := s.state.msgs; n > 0; n = s.state.msgs {
		*b = block{n: 1}
		messages(n)
	}
	latest(s.state.last)
}

func messages(n int64) { println(n) } // not makeK

func latest(n int64) { println(n) } // makeK

func use(s *store) { s.put(makeK()) }
`},
		{"rust, the rest of a struct taken from another", "src/lib.rs", map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"}, `pub struct Counter { count: u64 }

fn makeM() -> Counter { Counter { count: 0 } }

pub struct Sink { counter: Counter, lines: u64 }

pub struct Impl<'a> { sink: &'a Sink, last: u64 }

impl<'a> Impl<'a> {
    fn new(sink: &'a Sink) -> Impl<'a> { Impl { sink: sink, last: 0 } }

    fn from(sink: &'a Sink, n: u64) -> Impl<'a> { Impl { last: n, ..Impl::new(sink) } }

    fn end(&self) {
        ended(&self.sink.counter);
        lined(self.sink.lines);
    }
}

fn ended(c: &Counter) { println!("{}", c.count); } // makeM

fn lined(n: u64) { println!("{}", n); } // not makeM

pub fn go() {
    let sink = Sink { counter: makeM(), lines: 0 };
    Impl::from(&sink, 3).end();
}
`},
		{"rust, a field written beside the rest", "src/lib.rs", map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"}, `pub struct Token { n: u64 }

fn makeN() -> Token { Token { n: 1 } }

fn makeO() -> Token { Token { n: 2 } }

fn makeP() -> Pair { Pair { first: Token { n: 3 }, second: Token { n: 4 } } }

pub struct Pair { first: Token, second: Token }

fn first(t: Token) { println!("{}", t.n); } // not makeN

fn second(t: Token) { println!("{}", t.n); } // makeO

fn whole(p: Pair) { println!("{}", p.first.n); } // not makeP

pub fn go() {
    let old = Pair { first: makeN(), second: makeO() };
    let new = Pair { first: Token { n: 5 }, ..old };
    first(new.first);
    second(new.second);
}

pub fn other() {
    let p = Pair { first: Token { n: 6 }, ..makeP() };
    whole(p);
}
`},
		{"go, read through a pointer in the field beside", "m.go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n"}, `package m

import "os"

type config struct{ age, size int64 }

type mark struct{ seq, ts int64 }

type store struct {
	cfg    config
	blocks []*block
}

type block struct {
	lwts  int64
	first mark
	fs    *store
	mfd   *os.File
}

func makeQ() int64 { return 7 }

func (b *block) write(at int64, m *mark) {
	b.lwts = at
	b.check(m)
}

func (b *block) check(m *mark) {
	*m = mark{}
	for i := b.fs.cfg.size; i > 0; i = b.fs.cfg.size {
		*m = mark{seq: i}
		age(b.fs.cfg.age)
	}
	for _, o := range b.fs.blocks {
		begun(o.first.seq)
	}
	if err := b.mfd.Close(); err != nil {
		failed(err)
	}
	written(b.lwts)
}

func age(n int64) { println(n) } // not makeQ

func begun(n int64) { println(n) } // not makeQ

func failed(err error) { println(err.Error()) } // not makeQ

func written(n int64) { println(n) } // makeQ

func use(b *block, m *mark) { b.write(makeQ(), m) }
`},
	} {
		t.Run(p.lang, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{p.file: p.text}
			for f, text := range p.beside {
				files[f] = text
			}
			h := heldfixture.Hold(t, files)
			require.Empty(t, h.Failed)
			for i, line := range strings.Split(p.text, "\n") {
				_, mark, ok := strings.Cut(line, "// ")
				if !ok {
					continue
				}
				made, not := strings.CutPrefix(mark, "not ")
				var v struct {
					Ops struct {
						Rows []struct {
							Reach struct {
								Complete bool
								Rows     []struct{ Place string }
							}
						}
					}
				}
				askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(callee: ["`+made+`"], op: [Call]) { rows { reach { complete rows(first: 1000) { place } } } } }`, &v)
				require.Len(t, v.Ops.Rows, 1, made)
				var at []int
				for _, r := range v.Ops.Rows[0].Reach.Rows {
					n, err := strconv.Atoi(r.Place[strings.LastIndex(r.Place, ":")+1:])
					require.NoError(t, err, r.Place)
					at = append(at, n)
				}
				if slices.Contains(at, i+1) == not {
					t.Errorf("%s: %s is read at line %d: %v, want %v (reaches %v, complete %v)", p.file, made, i+1, not, !not, at, v.Ops.Rows[0].Reach.Complete)
				}
			}
		})
	}
}
