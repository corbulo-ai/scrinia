package gql_test

import (
	"context"
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
)

// variableFixtures are one program in each language that has variables or constants outside functions: it writes one, reads
// it, and reads one of a library or of another file.
var variableFixtures = map[string]map[string]string{
	"go": {"go.mod": "module example.com/m\n\ngo 1.22\n", "a.go": `package m

import "os"

const limit = 3

var total int

func use(n int) (int, []string) {
	total = n + limit
	to := &total
	return total + *to, os.Args
}
`, "b/b.go": `package b

var total = 2

func Use() int { return total }
`},
	"python": {"pkg/a.py": `import sys

total = 0

def use(n):
    global total
    total = n
    return total, sys.argv
`},
	"typescript": {"package.json": `{"name": "a", "version": "1.0.0"}`,
		"tsconfig.json": `{"compilerOptions": {"strict": true}, "include": ["src"]}`,
		"src/b.ts": `export let total = 0;
export function set(n: number): void { total = n; }
`,
		"src/a.ts": `import { total } from "./b";
let own = 0;
export function use(n: number): number {
  own = n;
  return own + total;
}
`},
	"c": {"a.c": `#include <stdio.h>
int total;
static int own = 2;
int use(int n) {
  total = n;
  int *to = &own;
  fprintf(stderr, "x");
  return total + *to;
}
`},
	"c++": {"a.cpp": `#include <iostream>
namespace n { int total; }
int use(int k) {
  n::total = k;
  std::cout << k;
  return n::total;
}
`},
	"rust": {"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", "src/main.rs": `static mut TOTAL: i32 = 0;
const LIMIT: i32 = 3;
fn put(n: i32) -> i32 {
    unsafe {
        TOTAL = n;
        TOTAL + LIMIT
    }
}
fn main() {
    put(1);
}
`},
	"solidity": {"src/A.sol": `pragma solidity ^0.8.20;

uint256 constant LIMIT = 3;

contract Use {
    function use(uint256 n) external pure returns (uint256) {
        return n + LIMIT;
    }
}
`},
	"ruby": {"a.rb": `$total = 0
LIMIT = 3
def use(n)
  $total = n
  $total + LIMIT
end
use(1)
`},
	"java": {"src/main/java/p/A.java": `package p;
class A {
  static int total = 0;
  static int use(int n) {
    total = n;
    return total;
  }
}
`},
}

// TestGQL_OpVariable: an operation on a variable or a constant outside functions says which one it is of, by the name and
// the place under which fields lists it. One of a library has its name and no place.
func TestGQL_OpVariable(t *testing.T) {
	t.Parallel()
	for language, want := range map[string][]string{
		"go": {
			"AddrGlobal a.go:11: example.com/m.total a.go:7",
			"GlobalRead a.go:12: example.com/m.total a.go:7",
			"GlobalRead a.go:12: os.Args ",
			"GlobalRead b/b.go:5: example.com/m/b.total b/b.go:3",
			"GlobalWrite a.go:10: example.com/m.total a.go:7",
			"GlobalWrite a.go:7: example.com/m.total a.go:7",
			"GlobalWrite b/b.go:3: example.com/m/b.total b/b.go:3",
		},
		"python": {
			"GlobalRead pkg/a.py:8: py:sys.argv ",
			"GlobalRead pkg/a.py:8: python/program.pkg.a.total pkg/a.py:3",
			"GlobalWrite pkg/a.py:3: python/program.pkg.a.total pkg/a.py:3",
			"GlobalWrite pkg/a.py:7: python/program.pkg.a.total pkg/a.py:3",
		},
		"typescript": {
			"GlobalRead src/a.ts:5: src/a.ts.own src/a.ts:2",
			"GlobalRead src/a.ts:5: src/b.ts.total src/b.ts:1",
			"GlobalWrite src/a.ts:2: src/a.ts.own src/a.ts:2",
			"GlobalWrite src/a.ts:4: src/a.ts.own src/a.ts:2",
			"GlobalWrite src/b.ts:1: src/b.ts.total src/b.ts:1",
			"GlobalWrite src/b.ts:2: src/b.ts.total src/b.ts:1",
		},
		"c": {
			"AddrGlobal a.c:6: c-family/program.own a.c:3",
			"GlobalRead a.c:7: c.stderr ",
			"GlobalRead a.c:8: c-family/program.total a.c:2",
			"GlobalWrite a.c:3: c-family/program.own a.c:3",
			"GlobalWrite a.c:5: c-family/program.total a.c:2",
		},
		"c++": {
			"AddrGlobal a.cpp:5: c++.std::cout ",
			"GlobalRead a.cpp:6: c-family/program.n::total a.cpp:2",
			"GlobalWrite a.cpp:4: c-family/program.n::total a.cpp:2",
		},
		"rust": {
			"GlobalRead src/main.rs:6: m/bin/m.LIMIT src/main.rs:2",
			"GlobalRead src/main.rs:6: m/bin/m.TOTAL src/main.rs:1",
			"GlobalWrite src/main.rs:1: m/bin/m.TOTAL src/main.rs:1",
			"GlobalWrite src/main.rs:2: m/bin/m.LIMIT src/main.rs:2",
			"GlobalWrite src/main.rs:5: m/bin/m.TOTAL src/main.rs:1",
		},
		"solidity": {
			"GlobalRead src/A.sol:7: src/A.sol.LIMIT src/A.sol:3",
			"GlobalWrite src/A.sol:3: src/A.sol.LIMIT src/A.sol:3",
		},
		"ruby": {
			"GlobalRead a.rb:5: ruby/program.$total a.rb:1",
			"GlobalRead a.rb:5: ruby/program.::LIMIT a.rb:2",
			"GlobalWrite a.rb:1: ruby/program.$total a.rb:1",
			"GlobalWrite a.rb:2: ruby/program.::LIMIT a.rb:2",
			"GlobalWrite a.rb:4: ruby/program.$total a.rb:1",
		},
		"java": {
			"GlobalRead src/main/java/p/A.java:6: java/program.p.A.total src/main/java/p/A.java:3",
			"GlobalWrite src/main/java/p/A.java:3: java/program.p.A.total src/main/java/p/A.java:3",
			"GlobalWrite src/main/java/p/A.java:5: java/program.p.A.total src/main/java/p/A.java:3",
		},
	} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, language, variableFixtures[language])
			type op struct {
				ID, Op, Place string
				Field         *struct{ Name, Place string }
			}
			type accesses struct{ Rows []op }
			var d struct {
				Ops    accesses
				Fields struct {
					Rows []struct {
						Name, Place      string
						Readers, Writers accesses
					}
				}
			}
			askGQL(context.Background(), t, rd, newSession(t), `{
				ops(op: [GlobalRead, GlobalWrite, AddrGlobal], tests: true) { rows(first: 100) { id op place field { name place } } }
				fields(kind: [Variable, Constant]) { rows(first: 100) { name place readers { rows(first: 100) { id op } } writers { rows(first: 100) { id op } } } } }`, &d)
			listed := map[string]string{}
			for _, f := range d.Fields.Rows {
				for _, o := range append(f.Readers.Rows, f.Writers.Rows...) {
					listed[o.ID] = f.Name + " " + f.Place
				}
			}
			got := []string{}
			for _, o := range d.Ops.Rows {
				is := "null"
				if o.Field != nil {
					is = o.Field.Name + " " + o.Field.Place
				}
				got = append(got, fmt.Sprintf("%s %s: %s", o.Op, o.Place, is))
				if of, ok := listed[o.ID]; ok {
					require.Equal(t, of, is, "%s at %s", o.Op, o.Place)
					delete(listed, o.ID)
				}
			}
			sort.Strings(got)
			require.Equal(t, want, got)
		})
	}
}
