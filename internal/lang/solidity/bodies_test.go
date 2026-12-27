package solidity

import (
	"fmt"
	"math/big"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"

	fx "github.com/corbulo-ai/scrinia/internal/fixture"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestBodyFixtures checks every body fixture (testdata/bodies) against its hand-written answers: facts anchored at
// source spans (langtest.RowFacts), with subset semantics; every stored body passed model.Validate
// when the harness read it back. "want <callable>" names a callable by its name in the unit (Contract.name, a free
// function's name, init:<path> for a file's constants).
func TestBodyFixtures(t *testing.T) {
	t.Parallel()
	names, err := filepath.Glob("testdata/bodies/*.txtar")
	require.NoError(t, err)
	require.NotEmpty(t, names)
	l := sharedLanguage(t)
	for _, name := range names {
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			ar, err := txtar.ParseFile(name)
			require.NoError(t, err)
			files, want := map[string]string{}, map[string]string{}
			for _, f := range ar.Files {
				if rest, ok := strings.CutPrefix(f.Name, "want "); ok {
					want[rest] = string(f.Data)
					continue
				}
				files[f.Name] = string(f.Data)
			}
			require.NotEmpty(t, want)
			tr := langtest.Translate(t, l, files, viewRecord)
			require.Empty(t, tr.Errs)
			for callable, w := range want {
				b, ok := tr.Bodies[callable]
				if !ok {
					var have []string
					for k := range tr.Bodies {
						have = append(have, k)
					}
					sort.Strings(have)
					t.Fatalf("no body %s (have %s)", callable, strings.Join(have, ", "))
				}
				o := tr.Origin[callable]
				facts, anchors, err := langtest.RowFacts(fx.NewSource([]byte(files[o.Path])), o.Start, b)
				require.NoError(t, err)
				require.Empty(t, fx.Check(strings.Split(strings.TrimSpace(w), "\n"), nil, facts, anchors), "%s", callable)
			}
		})
	}
}

// literalValues are a translated checkout's literal constants by their source text (callable, then text): the
// value each Literal op holds.
func literalValues(t *testing.T, files map[string]string) map[string]string {
	t.Helper()
	tr := langtest.Translate(t, sharedLanguage(t), files, viewRecord)
	require.Empty(t, tr.Errs)
	out := map[string]string{}
	for name, b := range tr.Bodies {
		o := tr.Origin[name]
		src := files[o.Path]
		for i, k := range b.Ops.Kind {
			if k != model.OpLiteral {
				continue
			}
			s := b.Ops.Site[i]
			lit := model.LitIx(b.Ops.A[i])
			text := b.Strings.At(b.Lits.Text[lit])
			out[src[o.Start+s.Start:o.Start+s.End]] = text
		}
	}
	return out
}

// TestLiteralValues: a number literal with a unit is one constant, its value times the unit (Solidity documentation,
// "Units and Globally Available Variables": 1 wei == 1, 1 gwei == 1e9, 1 ether == 1e18; 1 minutes == 60 seconds,
// 1 hours == 60 minutes, 1 days == 24 hours, 1 weeks == 7 days); scientific and underscore forms are the integers
// they write ("Rational and Integer Literals"); a string literal's value has its escapes decoded, a hex literal's is
// its bytes.
func TestLiteralValues(t *testing.T) {
	ar, err := txtar.ParseFile("testdata/bodies/units_constants.txtar")
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range ar.Files {
		if !strings.HasPrefix(f.Name, "want ") {
			files[f.Name] = string(f.Data)
		}
	}
	files["src/Escapes.sol"] = "pragma solidity ^0.8.24;\nfunction s() pure returns (string memory, bytes memory, int256) {\n" +
		"    return (\"a\\x41\\n\\u00e9\", hex\"00ff\" hex'10', -5 minutes);\n}\n"
	got := literalValues(t, files)
	for text, want := range map[string]string{
		"1e18": "1000000000000000000", "0.5 ether": "500000000000000000", "10_000": "10000", "7 days": "604800",
		"2 hours": "7200", "3 gwei": "3000000000", "1 wei": "1", "1 weeks": "604800", "2 days": "172800",
		"3 hours": "10800", "4 minutes": "240", "5 seconds": "5", "25": "25", `"vault"`: "vault",
		`hex"00ff"`: "\x00\xff", "\"a\\x41\\n\\u00e9\"": "aA\n\u00e9", `hex"00ff" hex'10'`: "\x00\xff\x10", "-5 minutes": "-300",
	} {
		require.Equal(t, want, got[text], "%s", text)
	}
}

// TestUncheckedExtent: the values translated inside an unchecked block are recorded for order 3b (Solidity
// documentation, "Checked or Unchecked Arithmetic": arithmetic in an unchecked block wraps); arithmetic outside it,
// even after it in the same body, is not.
func TestUncheckedExtent(t *testing.T) {
	src := "pragma solidity ^0.8.24;\ncontract U {\n    function w(uint256 x) external pure returns (uint256 y) {\n" +
		"        unchecked {\n            y = x + 1;\n            { y = y - 2; }\n        }\n        y = y * 3;\n    }\n}\n"
	var mu sync.Mutex
	inside := map[string][]string{}
	uncheckedProbe = func(name string, b *model.Body, vals []model.ValIx) {
		mu.Lock()
		defer mu.Unlock()
		for _, v := range vals {
			if b.Ops.Kind[v] == model.OpOperator {
				inside[name] = append(inside[name], model.OperatorKind(b.Ops.Sub[v]).String())
			}
		}
	}
	defer func() { uncheckedProbe = nil }()
	tr := langtest.Translate(t, sharedLanguage(t), map[string]string{"src/U.sol": src}, viewRecord)
	require.Empty(t, tr.Errs)
	require.Equal(t, []string{"Add", "Sub"}, inside["U.w"])
}

// TestBodyRows: the bodies count their own syntax (the declarations no longer count it pending): a body's
// statements and expressions on their rows as translated (emit, the modifier placeholder, msg.sender and require
// on their context rows: orders 3b-3e translate them), none pending; no row of a later order is ever counted
// translated.
func TestBodyRows(t *testing.T) {
	src := "pragma solidity ^0.8.24;\ncontract C {\n    event E(uint256 v);\n    uint256 internal n = 1;\n" +
		"    modifier m() { require(msg.sender != address(0)); _; }\n" +
		"    function f(uint256 x) external m returns (uint256 y) { y = x + n; emit E(y); }\n}\n"
	tr := langtest.Translate(t, sharedLanguage(t), map[string]string{"src/C.sol": src}, viewRecord)
	require.Empty(t, tr.Errs)
	// A revert undoes the frame's state writes: every Solidity file states it (Solidity documentation, "Error
	// handling": "state changes ... are reverted"); and every file states its imports, and what its contracts have from
	// bases whose source is not held.
	require.Equal(t, model.UnitRaiseUndoesWrites|model.UnitImportsStated|model.UnitStorageInPlace|model.UnitPlainKeys|model.UnitInheritedStated, tr.Files["src/C.sol"].Header.Semantics)
	require.Len(t, tr.Recs, 1)
	r := tr.Recs[0]
	counts := map[string]int64{}
	for k, key := range r.Counts.Key {
		s, err := r.str(key)
		require.NoError(t, err)
		counts[s] = r.Counts.N[k]
	}
	for _, key := range []string{"body row 45", "body row 125", "body row 121", "body row 98", "body row 341",
		"body row 329", "body row 324", "row 40", "row 41", "row 32", "body row 44"} {
		require.Positive(t, counts[key], key)
	}
	for _, key := range []string{"pending 45", "pending 40", "pending 32", "body pending 98", "body pending 341", "body pending 329", "body pending 324", "pending 44", "body pending 44"} {
		require.Zero(t, counts[key], key)
	}
	for key := range counts {
		if rest, ok := strings.CutPrefix(key, "body row "); ok {
			no, err := strconv.Atoi(rest)
			require.NoError(t, err)
			row, ok := rowByNo(uint16(no))
			require.True(t, ok, key)
			require.LessOrEqual(t, row.pending, stageBodies, "%s (%s) counted translated", key, row.Name)
		}
	}
}

// TestFreshStructsEnd: a memory struct declared without a value is written out with the structs inside it, and that ends.
// A struct containing itself by value is entered once and its inner one is open (solc refuses the program: "Recursive
// struct definition"; the index reads it all the same). Structs with two members of the next struct type double at each
// level (a valid program): what is past the bound is open. Two members of one struct type are two objects, neither
// inside the other.
func TestFreshStructsEnd(t *testing.T) {
	t.Parallel()
	deep := "struct D0 { uint256 n; }\n"
	for i := 1; i <= 40; i++ {
		deep += fmt.Sprintf("struct D%d { D%d a; D%d b; }\n", i, i-1, i-1)
	}
	src := "pragma solidity ^0.8.24;\nstruct S { address a; S x; }\nstruct A { uint256 n; B b; }\nstruct B { A a; }\n" +
		"struct P { uint256 n; }\nstruct Pair { P l; P r; }\n" + deep + "contract C {\n" +
		"    function self() external pure returns (address) { S memory s; return s.a; }\n" +
		"    function each() external pure returns (uint256) { A memory s; return s.n; }\n" +
		"    function result() external pure returns (S memory s) {}\n" +
		"    function pair() external pure returns (uint256) { Pair memory s; return s.l.n; }\n" +
		"    function doubled() external pure returns (uint256) { D40 memory s; D1 memory q; return q.a.n; }\n}\n"
	tr := langtest.Translate(t, sharedLanguage(t), map[string]string{"src/C.sol": src}, viewRecord)
	require.Empty(t, tr.Errs)
	type made struct{ objects, recursive, past int }
	of := func(name string) made {
		b, ok := tr.Bodies[name]
		require.True(t, ok, name)
		var m made
		for _, k := range b.Ops.Kind {
			if k == model.OpConstructObject {
				m.objects++
			}
		}
		open := map[model.Reason]int{}
		for _, why := range b.Opaques.Reason {
			open[why]++
		}
		m.recursive, m.past = open[model.ReasonTypeCheckError], open[model.ReasonBudget]
		require.Len(t, b.Opaques.Reason, m.recursive+m.past, "%s: an open value of another reason: %v", name, open)
		return m
	}
	require.Equal(t, made{objects: 1, recursive: 1}, of("C.self"))
	require.Equal(t, made{objects: 2, recursive: 1}, of("C.each"))
	require.Equal(t, made{objects: 1, recursive: 1}, of("C.result"))
	require.Equal(t, made{objects: 3}, of("C.pair"))
	// D40's 256 objects, each but the innermost with two members; and D1's three: the bound is each variable's own.
	d := of("C.doubled")
	require.Equal(t, maxFreshStructs+3, d.objects)
	require.Zero(t, d.recursive)
	require.Positive(t, d.past)
	require.LessOrEqual(t, d.past, maxFreshStructs)
}

// TestBaseArgumentOrder: D's constructor evaluates C's argument f2() (written on it) before B's f1() (its `is`
// list, through <bases>), then runs the next constructor (solc 0.8.28 --ir: constructor_D evaluates fun_f2 then
// fun_f1, then calls constructor_C).
func TestBaseArgumentOrder(t *testing.T) {
	ar, err := txtar.ParseFile("testdata/bodies/ctor_chain.txtar")
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range ar.Files {
		if !strings.HasPrefix(f.Name, "want ") {
			files[f.Name] = string(f.Data)
		}
	}
	tr := langtest.Translate(t, sharedLanguage(t), files, viewRecord)
	require.Empty(t, tr.Errs)
	b := tr.Bodies["D.constructor"]
	require.NotNil(t, b)
	var calls []string
	for i, k := range b.Ops.Kind {
		if k != model.OpFuncRef {
			continue
		}
		s := model.SymIx(b.Ops.A[i])
		calls = append(calls, b.Strings.At(b.Syms.Name[s])+"/"+model.FuncRefForm(b.Ops.Sub[i]).String())
	}
	require.Equal(t, []string{"f2/Function", "<bases>/Method", "constructor/Super", "<init>/Method", "f4/Function"}, calls)
	var given []string
	for r := range b.CallArgs.Op {
		ctor, param, ok := b.BaseArg(b.CallArgs.Op[r], b.CallArgs.Index[r])
		require.True(t, ok)
		given = append(given, b.Strings.At(b.Syms.Recv[ctor])+" "+strconv.Itoa(int(param)))
	}
	require.Equal(t, []string{"C 0", "B 0"}, given, "f2() is C's, f1() is B's")
}

// TestHashesMatchSolc: the selectors and topics the translation computes are solc's (solc 0.8.28 --hashes on
// testdata/bodies/abi_events.txtar: deposit(address,uint256) 47e7ef24, settle((address,uint256[]),bytes32) 804bda8b,
// Refused(uint256,address) 18ff0ee4, Moved(address,address,uint256) 000e6e1d…dfc1).
func TestHashesMatchSolc(t *testing.T) {
	ar, err := txtar.ParseFile("testdata/bodies/abi_events.txtar")
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range ar.Files {
		if !strings.HasPrefix(f.Name, "want ") {
			files[f.Name] = string(f.Data)
		}
	}
	got := literalValues(t, files)
	dec := func(h string) string {
		v, ok := new(big.Int).SetString(h, 16)
		require.True(t, ok)
		return v.String()
	}
	topic := "000e6e1d52477156459d942cdb0bc0970a404c1ea857ab5b75b5ad32f334dfc1"
	for text, want := range map[string]string{
		"IVault.deposit": dec("47e7ef24"), "IVault.deposit.selector": dec("47e7ef24"), "IVault.settle.selector": dec("804bda8b"),
		"Refused.selector": dec("18ff0ee4"), "Moved.selector": dec(topic), "emit Moved(x, to, y);": dec(topic),
	} {
		require.Equal(t, want, got[text], "%s", text)
	}
	require.Equal(t, "47e7ef24", hexOf("deposit(address,uint256)", 4))
}

// TestMetaTypeValues: type(T) members are the constants the compiler computes (Solidity documentation, "Type
// Information"; solc 0.8.28 --ir on testdata/bodies/getters_meta.txtar: type(IVault).interfaceId is
// 0x3b10947e00…, the XOR of deposit(uint256) b6b55f25 and owner() 8da5cb5b without the inherited base(); type(IBase)
// .interfaceId 0x5001f3b5, base()'s selector).
func TestMetaTypeValues(t *testing.T) {
	ar, err := txtar.ParseFile("testdata/bodies/getters_meta.txtar")
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range ar.Files {
		if !strings.HasPrefix(f.Name, "want ") {
			files[f.Name] = string(f.Data)
		}
	}
	got := literalValues(t, files)
	max256 := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	hexID := func(h string) string {
		v, ok := new(big.Int).SetString(h, 16)
		require.True(t, ok)
		return v.String()
	}
	for text, want := range map[string]string{
		"type(uint8).max": "255", "type(int16).min": "-32768", "type(uint256).max": max256.String(),
		"type(Vault.Phase).min": "0", "type(Vault.Phase).max": "2", "type(Vault).name": "Vault",
		"type(IVault).interfaceId": hexID("3b10947e"), "type(IBase).interfaceId": hexID("5001f3b5"),
	} {
		require.Equal(t, want, got[text], "%s", text)
	}
}

// TestYulNeverPanics: the EVM dialect's arithmetic wraps and never fails (Solidity documentation, "EVM Dialect": div
// and mod by zero give zero), so no op of an assembly body carries a panic mark, even in a checked-arithmetic file.
func TestYulNeverPanics(t *testing.T) {
	ar, err := txtar.ParseFile("testdata/bodies/yul_core.txtar")
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range ar.Files {
		if !strings.HasPrefix(f.Name, "want ") {
			files[f.Name] = string(f.Data)
		}
	}
	tr := langtest.Translate(t, sharedLanguage(t), files, viewRecord)
	require.Empty(t, tr.Errs)
	for _, name := range []string{"Core.arith", "Core.control", "Core.funcs", "Core.funcs.yul1", "Core.funcs.yul2"} {
		b := tr.Bodies[name]
		require.NotNil(t, b, name)
		for i, p := range b.Ops.Panics {
			require.Zero(t, p, "%s op %d %v", name, i, b.Ops.Kind[i])
		}
	}
}

// TestGetterBodies: only a public state variable has a getter, so only it gets a synthesized body (Solidity
// documentation, "Getter Functions"); the internal variable hidden has none.
func TestGetterBodies(t *testing.T) {
	ar, err := txtar.ParseFile("testdata/bodies/getter_bodies.txtar")
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range ar.Files {
		if !strings.HasPrefix(f.Name, "want ") {
			files[f.Name] = string(f.Data)
		}
	}
	tr := langtest.Translate(t, sharedLanguage(t), files, viewRecord)
	require.Empty(t, tr.Errs)
	for _, name := range []string{"Store.owner#1", "Store.balances#1", "Store.allowed#1", "Store.history#1", "Store.positions#1", "Store.CAP#1"} {
		require.Contains(t, tr.Bodies, name)
	}
	for name := range tr.Bodies {
		require.NotContains(t, name, "hidden", "an internal variable has no getter")
	}
}
