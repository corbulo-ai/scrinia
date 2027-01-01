package gql_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestGQL_AValueInAMapOfAnObject: a value put into a map, and the map into a field of an object the function returns, is
// read where the caller reads that map. Each program puts one token into the map and one into the field beside it. The
// token in the map reaches the line marked "map" and the one in the field beside reaches the line marked "beside"; neither
// reaches the other's. No answer that stops before its reader says that it is complete.
func TestGQL_AValueInAMapOfAnObject(t *testing.T) {
	t.Parallel()
	for _, p := range []struct {
		lang, file string
		hold       func(testing.TB, map[string]string) *heldfixture.Held
		beside     map[string]string
		// open: the token in the map is not followed to its reader in this language's program, and the token in the field
		// beside neither; the answers must say that they are not complete
		mapOpen, fieldOpen bool
		text               string
	}{
		{"go", "m.go", heldfixture.Hold, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n"}, false, false, `package m

type token struct{ n int }

func inTheMap() *token { return &token{1} }

func inTheField() *token { return &token{2} }

type config struct {
	host   *token
	tokens map[string]*token
}

func both(a, b *token) config {
	return config{host: a, tokens: map[string]*token{"rm": b}}
}

func use() (*token, *token) {
	cfg := both(inTheField(), inTheMap())
	x := cfg.tokens["rm"]
	y := cfg.host
	takeMapped(x)
	takeBeside(y)
	return nil, nil
}

func takeMapped(t *token) { println(t.n) } // map

func takeBeside(t *token) { println(t.n) } // beside
`},
		{"go, a map of structs", "m.go", heldfixture.Hold, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n"}, false, false, `package m

type token struct{ n int }

func inTheMap() *token { return &token{1} }

func inTheField() *token { return &token{2} }

type service struct{ endpoint *token }

type config struct {
	host     *token
	services map[string]service
}

func both(a, b *token) *config {
	return &config{host: a, services: map[string]service{"rm": {endpoint: b}}}
}

func use() {
	cfg := both(inTheField(), inTheMap())
	x := cfg.services["rm"].endpoint
	y := cfg.host
	takeMapped(x)
	takeBeside(y)
}

func takeMapped(t *token) { println(t.n) } // map

func takeBeside(t *token) { println(t.n) } // beside
`},
		{"typescript", "m.ts", heldfixture.Hold, map[string]string{"package.json": `{"name": "m", "version": "1.0.0"}`, "tsconfig.json": `{"compilerOptions": {"strict": true}}`}, false, false, `class Token { constructor(public n: number) {} }

function inTheMap(): Token { return new Token(1); }

function inTheField(): Token { return new Token(2); }

interface Config { host: Token; tokens: Record<string, Token> }

function both(a: Token, b: Token): Config {
  const tokens: Record<string, Token> = {};
  tokens["rm"] = b;
  return { host: a, tokens: tokens };
}

export function use() {
  const cfg = both(inTheField(), inTheMap());
  const x = cfg.tokens["rm"];
  const y = cfg.host;
  takeMapped(x);
  takeBeside(y);
}

function takeMapped(t: Token) { console.log(t.n); } // map

function takeBeside(t: Token) { console.log(t.n); } // beside
`},
		{"python", "m.py", heldfixture.Hold, nil, true, false, `class Token:
    def __init__(self, n):
        self.n = n


def in_the_map() -> Token:
    return Token(1)


def in_the_field() -> Token:
    return Token(2)


class Config:
    def __init__(self, host: Token, tokens: dict[str, Token]):
        self.host = host
        self.tokens = tokens


def both(a: Token, b: Token) -> Config:
    return Config(a, {"rm": b})


def use():
    cfg = both(in_the_field(), in_the_map())
    x = cfg.tokens["rm"]
    y = cfg.host
    take_mapped(x)
    take_beside(y)


def take_mapped(t: Token):
    print(t.n)  # map


def take_beside(t: Token):
    print(t.n)  # beside
`},
		{"java", "M.java", heldfixture.HoldJava, nil, false, false, `import java.util.HashMap;
import java.util.Map;

class Token {
    final int n;
    Token(int n) { this.n = n; }
}

class Config {
    final Token host;
    final Map<String, Token> tokens;
    Config(Token host, Map<String, Token> tokens) { this.host = host; this.tokens = tokens; }
}

class M {
    static Token inTheMap() { return new Token(1); }

    static Token inTheField() { return new Token(2); }

    static Config both(Token a, Token b) {
        Map<String, Token> tokens = new HashMap<>();
        tokens.put("rm", b);
        return new Config(a, tokens);
    }

    static void use() {
        Config cfg = both(inTheField(), inTheMap());
        Token x = cfg.tokens.get("rm");
        Token y = cfg.host;
        takeMapped(x);
        takeBeside(y);
    }

    static void takeMapped(Token t) { System.out.println(t.n); } // map

    static void takeBeside(Token t) { System.out.println(t.n); } // beside
}
`},
		{"ruby", "m.rb", heldfixture.HoldRuby, nil, true, true, `class Token
  attr_reader :n
  def initialize(n)
    @n = n
  end
end

class Config
  attr_reader :host, :tokens
  def initialize(host, tokens)
    @host = host
    @tokens = tokens
  end
end

def in_the_map
  Token.new(1)
end

def in_the_field
  Token.new(2)
end

def both(a, b)
  Config.new(a, { "rm" => b })
end

def use
  cfg = both(in_the_field, in_the_map)
  x = cfg.tokens["rm"]
  y = cfg.host
  take_mapped(x)
  take_beside(y)
end

def take_mapped(t)
  puts t.n # map
end

def take_beside(t)
  puts t.n # beside
end
`},
		{"rust", "src/lib.rs", heldfixture.Hold, map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"}, false, false, `use std::collections::HashMap;

pub struct Token { n: i32 }

fn in_the_map() -> Box<Token> { Box::new(Token { n: 1 }) }

fn in_the_field() -> Box<Token> { Box::new(Token { n: 2 }) }

pub struct Config { host: Box<Token>, tokens: HashMap<String, Box<Token>> }

fn both(a: Box<Token>, b: Box<Token>) -> Config {
    let mut tokens = HashMap::new();
    tokens.insert("rm".to_string(), b);
    Config { host: a, tokens: tokens }
}

pub fn run() {
    let cfg = both(in_the_field(), in_the_map());
    let x = &cfg.tokens["rm"];
    let y = &cfg.host;
    take_mapped(x);
    take_beside(y);
}

fn take_mapped(t: &Box<Token>) { println!("{}", t.n); } // map

fn take_beside(t: &Box<Token>) { println!("{}", t.n); } // beside
`},
		{"c++", "m.cpp", heldfixture.Hold, nil, true, false, `#include <cstdio>
#include <map>
#include <string>

struct Token { int n; };

Token *inTheMap() { return new Token{1}; }

Token *inTheField() { return new Token{2}; }

struct Config {
  Token *host;
  std::map<std::string, Token *> tokens;
};

void takeMapped(Token *t) { printf("%d", t->n); } // map

void takeBeside(Token *t) { printf("%d", t->n); } // beside

Config both(Token *a, Token *b) {
  Config c;
  c.host = a;
  c.tokens["rm"] = b;
  return c;
}

void use() {
  Config cfg = both(inTheField(), inTheMap());
  Token *x = cfg.tokens["rm"];
  Token *y = cfg.host;
  takeMapped(x);
  takeBeside(y);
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
			line := func(mark string) int {
				for i, l := range strings.Split(p.text, "\n") {
					if strings.HasSuffix(l, " "+mark) {
						return i + 1
					}
				}
				t.Fatalf("no line is marked %q", mark)
				return 0
			}
			inMap, beside := line("map"), line("beside")
			for _, c := range []struct {
				made         []string
				reads, spare int
				open         bool
			}{
				{[]string{"inTheMap", "in_the_map"}, inMap, beside, p.mapOpen},
				{[]string{"inTheField", "in_the_field"}, beside, inMap, p.fieldOpen},
			} {
				var v struct {
					Ops struct {
						Rows []struct {
							Reach struct {
								Complete bool
								Rows     []struct{ Place, Op string }
								Gaps     []struct{ Kind, Place, Read string }
							}
						}
					}
				}
				askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(callee: ["`+strings.Join(c.made, `", "`)+`"], match: Contains, op: [Call]) { rows { reach { complete rows(first: 1000) { place op } gaps { kind place read } } } } }`, &v)
				require.Len(t, v.Ops.Rows, 1, c.made[0])
				var at []int
				for _, r := range v.Ops.Rows[0].Reach.Rows {
					n, err := strconv.Atoi(r.Place[strings.LastIndex(r.Place, ":")+1:])
					require.NoError(t, err, r.Place)
					at = append(at, n)
				}
				t.Logf("%s: reaches %v, complete %v, %v", c.made[0], at, v.Ops.Rows[0].Reach.Complete, v.Ops.Rows[0].Reach.Gaps)
				require.NotContains(t, at, c.spare, "%s is read where the other token is", c.made[0])
				if c.open {
					require.NotContains(t, at, c.reads, "%s reaches its reader now: it is open no more", c.made[0])
					require.False(t, v.Ops.Rows[0].Reach.Complete, "%s stops before its reader, and says that it is complete", c.made[0])
					continue
				}
				require.Contains(t, at, c.reads, "%s is not read where it is", c.made[0])
			}
		})
	}
}
