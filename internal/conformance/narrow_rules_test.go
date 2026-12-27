package conformance

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// modelNarrowFile holds the shared checked narrowing helpers (model.U32, model.U16, model.U8): the one file of the
// packages below allowed to narrow an integer into a stored field or encoded bytes.
const modelNarrowFile = "internal/model/narrow.go"

// narrowScope are the packages that build stored tables outside the store whose narrowings the rule judges.
var narrowScope = []string{"internal/link/", "internal/derive/", "internal/model/"}

// boundedEncodings are the narrowings into encoded bytes whose value is bounded by a column of a stored record,
// which store.EncodeSection checks (at most 2^32−1 rows), so they cannot wrap: each a hash input's length or count
// prefix. Keyed by file and expression; an entry that names no narrowing fails the rule.
var boundedEncodings = map[string]string{
	"internal/link/merge_rows.go: uint32(len(s))": "a string of a stored string pool (its Bytes column) or of a " +
		"unit identity read from stored records",
	"internal/link/merge_rows.go: uint32(hi - lo)": "a row count of one structure of a stored portion (a column)",
	"internal/model/stablekey.go: uint32(len(b))": "a package, name or receiver string interned in the " +
		"fragment's string pool, whose Bytes column the fragment's write checks; or a canonical condition, at most " +
		"2 + 255 × (2 + 65,535) bytes since CanonicalCond checks its prefixes",
}

// narrowingConversion reports whether c is a conversion of a non-constant integer to a smaller integer type.
func narrowingConversion(f typedFile, c *ast.CallExpr) (from, to *types.Basic, ok bool) {
	if len(c.Args) != 1 {
		return nil, nil, false
	}
	fun, ok1 := f.info.Types[c.Fun]
	arg, ok2 := f.info.Types[c.Args[0]]
	if !ok1 || !ok2 || !fun.IsType() || arg.Value != nil {
		return nil, nil, false
	}
	to, ok1 = fun.Type.Underlying().(*types.Basic)
	from, ok2 = arg.Type.Underlying().(*types.Basic)
	if ok1 && ok2 && to.Info()&types.IsInteger != 0 && from.Info()&types.IsInteger != 0 && sizes.Sizeof(to) < sizes.Sizeof(from) {
		return from, to, true
	}
	return nil, nil, false
}

// storedScalarFields are the exported integer fields of the exported model struct types that are stored as a
// section's single values: every such struct but one that occurs only as a column element ([]T) of another model
// struct. A column element is bounded by its column, whose row count store.EncodeSection checks (store/section.go);
// a single value has no such check.
//
// Fields are keyed by their declaration's position: the model package is type-checked more than once (with and
// without its tests), so one field has several *types.Var.
func storedScalarFields(fset *token.FileSet, model *types.Package) map[string]string {
	structs := map[*types.TypeName]*types.Struct{}
	for _, name := range model.Scope().Names() {
		tn, ok := model.Scope().Lookup(name).(*types.TypeName)
		if !ok || !tn.Exported() {
			continue
		}
		if s, ok := tn.Type().Underlying().(*types.Struct); ok {
			structs[tn] = s
		}
	}
	direct, element := map[*types.TypeName]bool{}, map[*types.TypeName]bool{}
	for _, s := range structs {
		for i := 0; i < s.NumFields(); i++ {
			t := s.Field(i).Type()
			sl, isSlice := t.(*types.Slice)
			if isSlice {
				t = sl.Elem()
			}
			if n, ok := t.(*types.Named); ok && structs[n.Obj()] != nil {
				if isSlice {
					element[n.Obj()] = true
				} else {
					direct[n.Obj()] = true
				}
			}
		}
	}
	out := map[string]string{}
	for tn, s := range structs {
		if element[tn] && !direct[tn] {
			continue // only ever a column element
		}
		for i := 0; i < s.NumFields(); i++ {
			v := s.Field(i)
			if b, ok := v.Type().Underlying().(*types.Basic); ok && v.Exported() && b.Info()&types.IsInteger != 0 {
				out[fset.Position(v.Pos()).String()] = tn.Name() + "." + v.Name()
			}
		}
	}
	return out
}

// isEncodingCall is append to a byte slice, or an encoding/binary function or byte-order method (Append*, Put*):
// what they take becomes encoded bytes.
func isEncodingCall(f typedFile, c *ast.CallExpr) bool {
	if id, ok := c.Fun.(*ast.Ident); ok {
		if _, builtin := f.info.Uses[id].(*types.Builtin); builtin && id.Name == "append" && len(c.Args) > 0 {
			if sl, ok := f.info.TypeOf(c.Args[0]).Underlying().(*types.Slice); ok {
				b, ok := sl.Elem().Underlying().(*types.Basic)
				return ok && b.Kind() == types.Byte
			}
		}
		return false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	fn, ok := f.info.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Pkg().Path() != "encoding/binary" {
		return false
	}
	return strings.HasPrefix(fn.Name(), "Append") || strings.HasPrefix(fn.Name(), "Put")
}

// checkNarrowRules reports every narrowing conversion in narrowScope (outside modelNarrowFile) whose value is stored
// directly as a single value (a composite literal's field or an assignment to a field, of a storedScalarFields
// field) or becomes encoded bytes (an argument of an isEncodingCall): those go through the checked helpers of
// modelNarrowFile, but for the bounded encodings listed (file: expression → why the value is bounded). A narrowing bounded by a column of its record (an index, a span, a count into a column) is not
// judged: store.EncodeSection checks every column's row count.
func checkNarrowRules(files []typedFile, model *types.Package, bounded map[string]string) []string {
	if len(files) == 0 {
		return nil
	}
	fields := storedScalarFields(files[0].fset, model)
	field := func(f typedFile, v *types.Var) (string, bool) {
		if v == nil {
			return "", false
		}
		name, ok := fields[f.fset.Position(v.Pos()).String()]
		return name, ok
	}
	var out []string
	used := map[string]bool{}
	report := func(f typedFile, c *ast.CallExpr, where string) {
		if k := f.rel + ": " + types.ExprString(c); where == "encoded bytes" && bounded[k] != "" {
			used[k] = true
			return
		}
		from, to, _ := narrowingConversion(f, c)
		out = append(out, fmt.Sprintf("%s: %s narrows %v to %v into %s (use a checked helper of %s)", position(f, c),
			types.ExprString(c), from, to, where, modelNarrowFile))
	}
	// conversion is e itself when e is a narrowing conversion (parentheses removed).
	conversion := func(f typedFile, e ast.Expr) (*ast.CallExpr, bool) {
		c, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok {
			return nil, false
		}
		_, _, ok = narrowingConversion(f, c)
		return c, ok
	}
	for _, f := range files {
		if isTest(f.rel) || f.rel == modelNarrowFile || !hasPrefixAny2(f.rel, narrowScope) {
			continue
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				st, ok := f.info.TypeOf(n).Underlying().(*types.Struct)
				if !ok {
					return true
				}
				for i, e := range n.Elts {
					var v *types.Var
					value := e
					if kv, ok := e.(*ast.KeyValueExpr); ok {
						id, ok := kv.Key.(*ast.Ident)
						if !ok {
							continue
						}
						v, _ = f.info.Uses[id].(*types.Var)
						value = kv.Value
					} else if i < st.NumFields() {
						v = st.Field(i)
					}
					if name, ok := field(f, v); ok {
						if c, ok := conversion(f, value); ok {
							report(f, c, "stored field "+name)
						}
					}
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					sel, ok := lhs.(*ast.SelectorExpr)
					if !ok || i >= len(n.Rhs) {
						continue
					}
					s := f.info.Selections[sel]
					if s == nil || s.Kind() != types.FieldVal {
						continue
					}
					if name, ok := field(f, s.Obj().(*types.Var)); ok {
						if c, ok := conversion(f, n.Rhs[i]); ok {
							report(f, c, "stored field "+name)
						}
					}
				}
			case *ast.CallExpr:
				if !isEncodingCall(f, n) {
					return true
				}
				for _, a := range n.Args {
					ast.Inspect(a, func(m ast.Node) bool {
						if c, ok := m.(*ast.CallExpr); ok {
							if _, _, ok := narrowingConversion(f, c); ok {
								report(f, c, "encoded bytes")
								return false
							}
						}
						return true
					})
				}
			}
			return true
		})
	}
	for k := range bounded {
		if !used[k] {
			out = append(out, k+": an entry of boundedEncodings names no narrowing into encoded bytes")
		}
	}
	sort.Strings(out)
	return out
}

func hasPrefixAny2(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// TestNarrowRules: no narrowing of link, derive or model reaches a stored single value or encoded bytes unchecked
// (spec 7 M-107).
func TestNarrowRules(t *testing.T) {
	files, model := loadTyped(t)
	require.Empty(t, checkNarrowRules(files, model, boundedEncodings))
}

// TestNarrowRules_fire proves the rule on a synthetic model and derive package: it reports a narrowing into a
// stored single value (keyed or positional literal, assignment) and into encoded bytes (append to a byte slice, an
// encoding/binary call), and not a narrowing into a column element, a checked value, a listed bounded encoding,
// or a narrowing outside the judged packages.
func TestNarrowRules_fire(t *testing.T) {
	fset := token.NewFileSet()
	modelSrc := `package model

type Head struct{ Work, Ops uint32 }
type Span struct{ Off, N uint32 }
type Rec struct {
	Head  Head
	Spans []Span
}

func U32(n int, what string) (uint32, error) { return 0, nil }
`
	deriveSrc := `package derive

import (
	"encoding/binary"

	"example.com/model"
)

func f(n int, w uint64, r *model.Rec, b []byte) []byte {
	r.Head = model.Head{Work: uint32(w), Ops: 1}          // fires: keyed
	r.Head = model.Head{uint32(n), 2}                      // fires: positional
	r.Head.Ops = uint32(n)                                 // fires: assignment
	r.Spans = append(r.Spans, model.Span{Off: uint32(n)}) // column element: bounded by its column
	ops, _ := model.U32(n, "ops")
	r.Head.Ops = ops                                       // checked
	b = append(b, byte(n>>8), byte(n))                     // fires twice: encoded bytes
	b = binary.LittleEndian.AppendUint32(b, uint32(n))     // fires: encoded bytes
	return binary.LittleEndian.AppendUint16(b, uint16(len(b))) // listed bounded encoding
}
`
	outsideSrc := `package other

func g(n int, b []byte) []byte { return append(b, byte(n)) }
`
	parse := func(name, src string) *ast.File {
		f, err := parser.ParseFile(fset, name, src, 0)
		require.NoError(t, err)
		return f
	}
	std := importer.ForCompiler(fset, "source", nil)
	mf := parse("model.go", modelSrc)
	model, err := (&types.Config{Importer: std}).Check("example.com/model", fset, []*ast.File{mf}, nil)
	require.NoError(t, err)
	imp := importerFunc(func(path string) (*types.Package, error) {
		if path == "example.com/model" {
			return model, nil
		}
		return std.Import(path)
	})
	check := func(rel, src string) typedFile {
		f := parse(rel, src)
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{},
			Defs: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
		_, err := (&types.Config{Importer: imp}).Check(f.Name.Name, fset, []*ast.File{f}, info)
		require.NoError(t, err)
		return typedFile{rel: rel, fset: fset, file: f, info: info}
	}
	files := []typedFile{check("internal/derive/a.go", deriveSrc), check("internal/translate/b.go", outsideSrc)}
	bounded := map[string]string{"internal/derive/a.go: uint16(len(b))": "test"}
	got := checkNarrowRules(files, model, bounded)
	var exprs []string
	for _, g := range got {
		_, rest, _ := strings.Cut(g, ": ")
		e, _, _ := strings.Cut(rest, " narrows")
		into := rest[strings.Index(rest, " into ")+len(" into "):]
		into, _, _ = strings.Cut(into, " (")
		exprs = append(exprs, e+" → "+into)
	}
	require.Equal(t, []string{
		"byte(n >> 8) → encoded bytes",
		"byte(n) → encoded bytes",
		"uint32(n) → encoded bytes",
		"uint32(n) → stored field Head.Ops",
		"uint32(n) → stored field Head.Work",
		"uint32(w) → stored field Head.Work",
	}, sortedCopy(exprs))

	// A listed bounded encoding that names nothing fails the rule.
	stale := map[string]string{"internal/derive/a.go: uint16(len(b))": "test", "internal/derive/a.go: byte(nothing)": "stale"}
	require.Contains(t, strings.Join(checkNarrowRules(files, model, stale), "\n"), "byte(nothing): an entry of boundedEncodings names no narrowing")
}

func sortedCopy(xs []string) []string {
	out := append([]string(nil), xs...)
	sort.Strings(out)
	return out
}
