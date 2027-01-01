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

// TestGQL_AFieldHoldsWhatWasPutIntoIt: what is put into one field is read from no other one. Each program makes a token,
// puts it into a field and reads fields of the same object, the whole of a struct held in place among them. A line marked
// "not here" reads another field than the one written: the token's reach has no row there. A line marked "here" reads the
// field written, or the struct that holds it in place, and has one. A line marked "only in the local" reads another field
// of a local struct that holds the token: the read of the local itself is a row, and the read of the field is none.
func TestGQL_AFieldHoldsWhatWasPutIntoIt(t *testing.T) {
	t.Parallel()
	for _, p := range []struct {
		lang, file string
		hold       func(testing.TB, map[string]string) *heldfixture.Held
		beside     map[string]string
		text       string
	}{
		{"go", "m.go", heldfixture.Hold, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n"}, `package m

type token struct{ n int }

func newToken() *token { return &token{} }

type part struct {
	tok  *token
	host string
}

type base struct{ inner *token }

type server struct {
	base
	secret *token
	info   part
	other  part
	calls  int
}

type account struct {
	srv     *server
	exports part
}

func set(s *server) {
	s.secret = newToken()
	s.calls = 1
}

func inOneFunction(s *server) part {
	s.secret = newToken()
	return s.info // not here
}

func info(s *server) part {
	s.calls = 2
	return s.info // not here
}

func inACallee(s *server) part {
	set(s)
	return info(s) // not here
}

func ofAnotherObject(a *account) part {
	set(a.srv)
	a.srv.calls = 3
	return a.exports // not here
}

func ofAStructBeside(s *server) part {
	s.info.tok = newToken()
	return s.other // not here
}

func ofAStructAround(s *server) part {
	s.info.tok = newToken()
	return s.info // here
}

func wholeStruct(s *server) part {
	s.info = part{tok: newToken()}
	return s.info // here
}

func embedded(s *server) base {
	s.inner = newToken()
	return s.base // here
}

func throughAPointer(s *server) part {
	p := &s.info
	p.tok = newToken()
	return s.info // here
}

func besideAPointer(s *server) part {
	p := &s.info
	p.tok = newToken()
	return s.other // not here
}

func wholeObject(s *server) server {
	s.secret = newToken()
	return *s // here
}

func theField(s *server) *token {
	set(s)
	return s.secret // here
}

func throughAnotherName(s *server) part {
	same := s
	same.info.tok = newToken()
	return s.info // here
}

func besideAnotherName(s *server) part {
	same := s
	same.secret = newToken()
	return s.info // not here
}

func inEitherObject(s, o *server, first bool) part {
	either := s
	if first {
		either = o
	}
	either.info.tok = newToken()
	return s.info // here
}

type outer struct {
	in    server
	aside server
}

func aFieldOfAField(o *outer) server {
	o.in.info.tok = newToken()
	return o.in // here
}

func aFieldOfAFieldDeep(o *outer) part {
	o.in.info.tok = newToken()
	return o.in.info // here
}

func besideAFieldOfAField(o *outer) server {
	o.in.info.tok = newToken()
	return o.aside // not here
}

func anElement(ps []part, i, j int) part {
	ps[i].tok = newToken()
	return ps[j] // here
}

type list struct {
	parts [4]part
	last  part
}

func anElementInPlace(l *list, i int) [4]part {
	l.parts[i].tok = newToken()
	return l.parts // here
}

func besideTheElements(l *list, i int) part {
	l.parts[i].tok = newToken()
	return l.last // not here
}

func copiedWhole(s *server) part {
	s.info.tok = newToken()
	c := *s
	return c.info // here
}

func copiedWholeBeside(s *server) part {
	s.secret = newToken()
	c := *s
	return c.info // only in the local
}

func byValue(s server) part {
	s.secret = newToken()
	return s.info // only in the local
}

func ofOneType(s *server) part {
	s.info = part{tok: newToken()}
	return s.other // not here
}

func handedOver(s *server) *token {
	s.secret = newToken()
	return pickSecret(*s) // here
}

func handedOverBeside(s *server) part {
	s.secret = newToken()
	return pickInfo(*s) // not here
}

func pickInfo(s server) part { return s.info }

func pickSecret(s server) *token { return s.secret }

func byValueAround(s server) part {
	s.info.tok = newToken()
	return s.info // here
}
`},
		{"typescript", "m.ts", heldfixture.Hold, map[string]string{"package.json": `{"name": "m", "version": "1.0.0"}`, "tsconfig.json": `{"compilerOptions": {"strict": true}}`}, `class Token { n = 0; }

function newToken(): Token { return new Token(); }

interface Part { tok: Token }

class Server {
  secret!: Token;
  info!: Part;
  calls = 0;
}

class Account {
  srv!: Server;
  exports!: Part;
}

function set(s: Server) {
  s.secret = newToken();
  s.calls = 1;
}

export function inOneFunction(s: Server): Part {
  s.secret = newToken();
  return s.info; // not here
}

export function ofAnotherObject(a: Account): Part {
  set(a.srv);
  return a.exports; // not here
}

export function below(s: Server): Token {
  set(s);
  return s.info.tok; // not here
}

export function theField(s: Server): Token {
  set(s);
  return s.secret; // here
}
`},
		{"python", "m.py", heldfixture.Hold, nil, `class Token:
    pass


def new_token():
    return Token()


class Server:
    def __init__(self, info):
        self.secret = None
        self.info = info
        self.calls = 0


def set_secret(s: Server):
    s.secret = new_token()
    s.calls = 1


def in_one_function(s: Server):
    s.secret = new_token()
    return s.info  # not here


def of_another_object(a):
    set_secret(a.srv)
    return a.exports  # not here


def below(s: Server):
    set_secret(s)
    return s.info.tok  # not here


def the_field(s: Server):
    set_secret(s)
    return s.secret  # here
`},
		{"java", "M.java", heldfixture.HoldJava, nil, `class Token { int n; }

class Part { Token tok; }

class Server {
    Token secret;
    Part info;
    int calls;
}

class Account {
    Server srv;
    Part exports;
}

class M {
    static Token newToken() { return new Token(); }

    static void set(Server s) {
        s.secret = newToken();
        s.calls = 1;
    }

    static Part inOneFunction(Server s) {
        s.secret = newToken();
        return s.info; // not here
    }

    static Part ofAnotherObject(Account a) {
        set(a.srv);
        return a.exports; // not here
    }

    static Token below(Server s) {
        set(s);
        return s.info.tok; // not here
    }

    static Token theField(Server s) {
        set(s);
        return s.secret; // here
    }
}
`},
		{"c", "m.c", heldfixture.Hold, nil, `struct token { int n; };
static struct token *newToken(void) { static struct token t; return &t; }

struct part { struct token *tok; int host; };

union either {
  struct token *one;
  struct part two;
};

struct server {
  struct token *secret;
  struct part info;
  union either u;
};

struct part inOneFunction(struct server *s) {
  s->secret = newToken();
  return s->info; // not here
}

struct part around(struct server *s) {
  s->info.tok = newToken();
  return s->info; // here
}

struct part ofAUnion(struct server *s) {
  s->u.one = newToken();
  return s->u.two; // here
}

struct part ofAUnionAlone(union either *u) {
  u->one = newToken();
  return u->two; // here
}
`},
		{"rust", "src/lib.rs", heldfixture.Hold, map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"}, `pub struct Token { n: i32 }

fn new_token() -> Box<Token> { Box::new(Token { n: 1 }) }

pub struct Part { tok: Box<Token>, host: i32 }

pub struct Server { secret: Box<Token>, info: Part, other: Part }

pub fn in_one_function(s: &mut Server) -> &Part {
    s.secret = new_token();
    &s.info // not here
}

pub fn moved(mut s: Server) -> Part {
    s.secret = new_token();
    s.info // only in the local
}

pub fn the_field(mut s: Server) -> Box<Token> {
    s.secret = new_token();
    s.secret // here
}

#[derive(Clone, Copy)]
pub struct Shared { tok: &'static Token, host: i32 }

pub union Either { one: &'static Token, two: Shared }

pub fn of_a_union(u: &mut Either, t: &'static Token) -> Shared {
    u.one = lent(t);
    unsafe { u.two } // here
}

fn lent(t: &'static Token) -> &'static Token { t }

pub struct Inner { a: Shared, b: Shared }

pub union Parts { one: Shared, two: Shared }

pub fn of_a_union_deep(u: &mut Parts, t: &'static Token) -> Shared {
    unsafe { u.one.tok = lent(t); }
    unsafe { u.two } // here
}

pub fn beside_deep(i: &mut Inner, t: &'static Token) -> Shared {
    i.a.tok = lent(t);
    i.b // not here
}

pub fn around_moved(mut s: Server) -> Part {
    s.info.tok = new_token();
    s.info // here
}
`},
	} {
		t.Run(p.lang, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{p.file: p.text}
			for f, text := range p.beside {
				files[f] = text
			}
			h := p.hold(t, files)
			require.Empty(t, h.Failed)
			var v struct {
				Ops struct {
					Rows []struct {
						Reach struct{ Rows []struct{ Place, Op string } }
					}
				}
			}
			askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(callee: ["newToken", "new_token", "lent"], match: EndsWith, op: [Call]) { rows(first: 100) { reach { rows(first: 1000) { place op } } } } }`, &v)
			var reached, beyondLocals []int // the lines of all rows, and of those that are no read of a local
			for _, w := range v.Ops.Rows {
				for _, r := range w.Reach.Rows {
					n, err := strconv.Atoi(r.Place[strings.LastIndex(r.Place, ":")+1:])
					require.NoError(t, err, r.Place)
					reached = append(reached, n)
					if r.Op != "Use" {
						beyondLocals = append(beyondLocals, n)
					}
				}
			}
			require.NotEmpty(t, v.Ops.Rows)
			for i, line := range strings.Split(p.text, "\n") {
				switch {
				case strings.HasSuffix(line, " only in the local"):
					if !slices.Contains(reached, i+1) {
						t.Errorf("%s:%d reads a local that holds the token, and is not among the rows: %s", p.file, i+1, strings.TrimSpace(line))
					}
					if slices.Contains(beyondLocals, i+1) {
						t.Errorf("%s:%d reads another field of the local, and is said to read the token: %s", p.file, i+1, strings.TrimSpace(line))
					}
				case strings.HasSuffix(line, " not here"):
					if slices.Contains(reached, i+1) {
						t.Errorf("%s:%d reads another field, and is said to read the token: %s", p.file, i+1, strings.TrimSpace(line))
					}
				case strings.HasSuffix(line, " here"):
					if !slices.Contains(reached, i+1) {
						t.Errorf("%s:%d reads the token, and is not among the rows: %s", p.file, i+1, strings.TrimSpace(line))
					}
				}
			}
		})
	}
}
