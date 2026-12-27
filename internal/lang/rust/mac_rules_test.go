package rust

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// macroOf reads `macro_rules! name { … }` text into its definition.
func macroOf(t *testing.T, src string) *macroDef {
	t.Helper()
	ts, err := lexTrees([]byte(src), 0, uint32(len(src)))
	require.NoError(t, err)
	require.Len(t, ts, 4, "macro_rules ! name { … }")
	rules, err := parseRules(ts[3].kids)
	require.NoError(t, err)
	return &macroDef{name: ts[2].text, rules: rules}
}

// The matcher and transcriber follow the Reference's "Macros By Example": each case is a macro, an invocation's
// tokens and its expansion as rustc reads it (checked with -Zunpretty=expanded on the nightly toolchain); an expr
// fragment of several tokens stands in parentheses, the form rustc's invisible delimiters give it (one operand).
func TestMacroRules(t *testing.T) {
	l := sharedLanguage(t)
	tests := []struct {
		name, def, args, want string
	}{
		{"literal tokens and an ident", `macro_rules! m { (fn $n:ident) => { fn $n() {} }; }`, `fn go`, `fn go ( ) { }`},
		{"first matching rule wins", `macro_rules! m { (a) => { 1 }; ($x:expr) => { 2 }; }`, `a`, `1`},
		{"expr ends at the matcher's comma", `macro_rules! m { ($a:expr, $b:expr) => { $b - $a }; }`, `f(1), x + 2`,
			`( x + 2 ) - ( f ( 1 ) )`},
		{"a closure's commas stay in the expr", `macro_rules! m { ($a:expr, $b:expr) => { $a }; }`, `|p, q| p + q, 0`,
			`( | p , q | p + q )`},
		{"repetition with a separator", `macro_rules! m { ($($x:expr),*) => { [$($x * 2),*] }; }`, `1, 2, a`,
			`[ 1 * 2 , 2 * 2 , a * 2 ]`},
		{"empty repetition", `macro_rules! m { ($($x:expr),*) => { [$($x),*] }; }`, ``, `[ ]`},
		{"one or more", `macro_rules! m { ($($x:ident)+) => { $(let $x = 0;)+ }; }`, `a b`, `let a = 0 ; let b = 0 ;`},
		{"nested repetition", `macro_rules! m { ($($k:ident => [$($v:expr),*]);*) => { $(fn $k() { $(f($v);)* })* }; }`,
			`a => [1, 2]; b => []`, `fn a ( ) { f ( 1 ) ; f ( 2 ) ; } fn b ( ) { }`},
		{"optional", `macro_rules! m { ($v:vis struct $n:ident $(; $t:ty)?) => { $v struct $n($($t)?); }; }`,
			`pub struct S; u8`, `pub struct S ( u8 ) ;`},
		{"ty, path, pat, literal, lifetime, block, tt", `macro_rules! m {
			($t:ty, $p:path, $q:pat, $l:literal, $lt:lifetime, $b:block, $x:tt) => { fn f<$lt>(v: $t) { let $q = $l; $p; $b $x } };
		}`, `Vec<u8>, a::b, Some(_), -1, 'a, { 0 }, !`,
			`fn f < 'a > ( v : Vec < u8 > ) { let Some ( _ ) = - 1 ; a :: b ; { 0 } ! }`},
		// rustc refuses `$(#[$a:meta])* $i:item` as locally ambiguous (an item may start with attributes): the cases
		// split it
		{"meta", `macro_rules! m { ($(#[$a:meta])* fn $n:ident) => { $(#[$a])* fn $n() {} }; }`, `#[inline] fn g`,
			`# [ inline ] fn g ( ) { }`},
		{"item", `macro_rules! m { ($i:item) => { $i }; }`, `fn g2() {}`, `fn g2 ( ) { }`},
		// an item ends with `;` or a delimited group (itemLast): every ending, a brace macro call with no `;`, and an
		// attribute group before an item
		{"items of every ending", `macro_rules! m { ($($i:item)*) => { $($i)* }; }`,
			`const A: u8 = 1; struct S {} struct T(u8); m!{} n!(); #[a] fn f() {}`,
			`const A : u8 = 1 ; struct S { } struct T ( u8 ) ; m ! { } n ! ( ) ; # [ a ] fn f ( ) { }`},
		// a fragment is what rustc's parser takes at its position, with no backtracking (the Reference, "Macros By
		// Example": "Metavariables", "Follow-set Ambiguity Restrictions"; "Items": MacroInvocationSemi); the longest
		// prefix that parses whole differs in each of these
		{"an item stops where its grammar does: a brace call takes no `;`", `macro_rules! m { ($i:item ;) => { $i }; }`,
			`n!{} ;`, `n ! { }`},
		{"an attribute after an item is not the item's", `macro_rules! m { ($i:item $($r:tt)*) => { $i mod after { $($r)* } }; }`,
			`fn f() {} #[a] fn g() {}`, `fn f ( ) { } mod after { # [ a ] fn g ( ) { } }`},
		{"a statement is taken without its `;`", `macro_rules! m { ($s:stmt ;) => { fn f() { $s; } }; }`, `let x = 1;`,
			`fn f ( ) { let x = 1 ; }`},
		// a fragment may be followed by another fragment where rustc's matcher allows it, whatever the Reference's
		// follow sets list for tokens (core's `($($t:ty)*)`: sub_impl!, impl_from_bool!, spec_int_ranges!): each type
		// is as far as the type grammar goes
		{"types one after another", `macro_rules! m { ($($t:ty)*) => { $(impl X for $t {})* }; }`, `u8 u16 Vec<u8>`,
			`impl X for u8 { } impl X for u16 { } impl X for Vec < u8 > { }`},
		{"a lone `;` is the empty statement", `macro_rules! m { ($($s:stmt)*) => { fn f() { $($s)*; } }; }`,
			`a.b(); c = 1;`, `fn f ( ) { a . b ( ) ; c = 1 ; ; }`},
		{"an item statement keeps the `;` it requires", `macro_rules! m { ($s:stmt) => { $s }; }`, `struct S;`, `struct S ;`},
		// each fragment ends where rustc's parser stops reading it forward (fragExtent): commas inside generic
		// arguments, a turbofish and a closure's parameters are the fragment's; a construct's blocks and an operator
		// after them continue an expression; an or-pattern is one pat, not one pat_param
		{"a turbofish's commas stay in the expr", `macro_rules! m { ($a:expr, $b:expr) => { $b }; }`, `f::<A, B>(x), y`,
			`y`},
		{"an if expression continues with an operator", `macro_rules! m { ($a:expr, $b:expr) => { $a }; }`,
			`if a { 1 } else { 2 } + 3, z`, `( if a { 1 } else { 2 } + 3 )`},
		{"a struct literal, a cast and a method call", `macro_rules! m { ($a:expr; $b:expr) => { $a }; }`,
			`S { x: 1 }.f::<u8>()? as i64; 0`, `( S { x : 1 } . f :: < u8 > ( ) ? as i64 )`},
		{"a type's generic commas stay in the type", `macro_rules! m { ($t:ty, $u:ty) => { fn f(a: $u) {} }; }`,
			`HashMap<K, Vec<V>>, u8`, `fn f ( a : u8 ) { }`},
		{"a function pointer and a trait object", `macro_rules! m { ($t:ty, $u:ty) => { type A = $t; type B = $u; }; }`,
			`unsafe extern "C" fn(u8) -> u8, Box<dyn Fn(&str) -> bool + Send>`,
			`type A = unsafe extern "C" fn ( u8 ) -> u8 ; type B = Box < dyn Fn ( & str ) -> bool + Send > ;`},
		{"an or-pattern is one pat", `macro_rules! m { ($p:pat => $e:expr) => { match x { $p => $e } }; }`,
			`Some(1) | None => 0`, `match x { Some ( 1 ) | None => 0 }`},
		{"a pat_param stops at `|`", `macro_rules! m { ($p:pat_param | $q:pat_param) => { ($p, $q) }; }`,
			`S { a, .. } | 1..=9`, `( S { a , .. } , 1 ..= 9 )`},
		{"$crate", `macro_rules! m { () => { $crate::f() }; }`, ``, `CRATE :: f ( )`},
		// unstable metavariable expressions (std's tuple_impls!), checked with nightly #![feature(macro_metavar_expr)]
		{"metavariable expressions", `macro_rules! m { ($($T:ident)+) => { fn sum(t: ($($T,)+)) -> u32 { 0 $( ${ignore($T)} + t.${index()} )+ } }; }`,
			`A A A`, `fn sum ( t : ( A , A , A , ) ) -> u32 { 0 + t . 0 + t . 1 + t . 2 }`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			def := macroOf(t, tt.def)
			args, err := lexTrees([]byte(tt.args), 0, uint32(len(tt.args)))
			require.NoError(t, err)
			c := newFragCache(context.Background(), l.grammar)
			out, err := c.apply(def, withOrigin(args), span{}, 1, "CRATE")
			require.NoError(t, err)
			require.Equal(t, tt.want, render(out))
		})
	}
}

// A repetition of expr fragments parses each fragment once: seed's make_styles! (`$($st_pascal_case:ident =>
// $st:expr),+` over 500 styles) tried every end of the invocation for each `$st` and parsed each, n·L parses of up
// to L tokens.
func TestMacroRulesFragmentsParseOnce(t *testing.T) {
	l := sharedLanguage(t)
	def := macroOf(t, `macro_rules! make_styles { { $($st_pascal_case:ident => $st:expr),+ } => {
		pub enum St { $($st_pascal_case,)+ }
		impl St { pub fn as_str(&self) -> &str { match self { $(St::$st_pascal_case => $st,)+ } } }
	} }`)
	const n = 500
	var args, want strings.Builder
	want.WriteString("pub enum St {")
	for i := range n {
		fmt.Fprintf(&args, "MozStyle%d => \"-moz-style-%d\",\n", i, i)
		fmt.Fprintf(&want, " MozStyle%d ,", i)
	}
	want.WriteString(" } impl St { pub fn as_str ( & self ) -> & str { match self {")
	for i := range n {
		fmt.Fprintf(&want, " St :: MozStyle%d => \"-moz-style-%d\" ,", i, i)
	}
	want.WriteString(" } } }")
	src := strings.TrimSuffix(args.String(), ",\n")
	ts, err := lexTrees([]byte(src), 0, uint32(len(src)))
	require.NoError(t, err)
	c := newFragCache(context.Background(), l.grammar)
	out, err := c.apply(def, withOrigin(ts), span{}, 1, "crate")
	require.NoError(t, err)
	require.Equal(t, want.String(), render(out))
	require.LessOrEqual(t, len(c.memo), n, "one grammar parse per distinct fragment")
}

// An invocation no rule matches is refused (errNoRule), never expanded by a looser reading.
func TestMacroRulesNoMatch(t *testing.T) {
	l := sharedLanguage(t)
	tests := []struct{ name, def, args string }{
		{"an ident is one identifier", `macro_rules! m { ($a:ident) => { $a }; }`, "1 + 2"},
		// rustc's item parser: `path!(…)` is an item only with its `;`; an expression or a let is no item; two
		// statements are no one statement
		{"a parenthesised call without `;` is no item", `macro_rules! m { ($i:item) => { $i }; }`, "n!()"},
		{"an expression is no item", `macro_rules! m { ($i:item) => { $i }; }`, "if a {}"},
		{"a let is no item", `macro_rules! m { ($i:item) => { $i }; }`, "let x = 1;"},
		{"two statements are no statement", `macro_rules! m { ($s:stmt) => { $s }; }`, "struct S; x"},
		// no backtracking: the item ends at its grammar's end, and a matcher token that does not follow fails
		{"an item is not cut back to fit", `macro_rules! m { ($i:item ;) => { $i }; }`, "struct S {} x ;"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			def := macroOf(t, tt.def)
			args, err := lexTrees([]byte(tt.args), 0, uint32(len(tt.args)))
			require.NoError(t, err)
			_, err = newFragCache(context.Background(), l.grammar).apply(def, withOrigin(args), span{}, 1, "crate")
			require.ErrorIs(t, err, errNoRule)
		})
	}
}
