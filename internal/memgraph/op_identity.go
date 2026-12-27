package memgraph

import (
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// identityAttrs are the stored parts of op i that tell it from another op of its kind and operands, where no held
// attribute states them. A question comparing two bodies reads them: without one, a test for one variant and a test
// for another are the same row.
//   - resultSlot: the tuple slot an Extract takes.
//   - form: the form of a type test and of a collection literal (its Sub).
//   - assertedType: the type key (model.TypeKeys) of the type a TypeAssert tests for.
//   - typeKey: the type key of the op's own type, where opType and opBasic name none (a slice, a map, a function).
//   - typeForm: what such a type is (Slice, Map, Chan, Func, …), also where a part of it could not be established.
//   - arrayLength: the number of elements an array's type states (Go's [4]T, Rust's [T; 4]); none for any other
//     type, and none where Rust names the number (a parameter or a constant: the index evaluates no constant there).
//   - globalSymbol: the declaration a global's read, write or address names (package, receiver, name), also where no
//     declaration of the repository links to it: a global of the language or of a library.
//   - variant: the name of the enum variant a TypeAssert tests for, or the op's value is built by (its type is that
//     variant's own). Its key tells two variants apart and cannot be read.
//   - typeOpen, assertedOpen: the type, or a part of it, could not be established. It has no key: two such types may
//     be different ones.
//   - spread: the last argument is spread into the variadic parameter.
//   - span: the op's bytes in its file (first-last). The copies of one statement (a finally body, once per way into it)
//     have one span.
func identityAttrs(f *fnInfo, i uint32) []query.Attr {
	b := f.b
	var out []query.Attr
	add := func(name, value string) { out = append(out, query.Attr{Name: name, Value: value}) }
	keys := model.NewTypeKeys(&b.Syms, &b.Types, &b.TypeMembers, &b.Strings, &b.Lits)
	key := func(t model.TypeIx) string {
		k := keys.Key(t)
		return hex.EncodeToString(k[:])
	}
	variant := func(t model.TypeIx) {
		if int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypeVariant {
			if sym := b.Types.Sym[t]; int(sym) < len(b.Syms.Name) && b.Syms.Name[sym] != model.NoStr {
				add("variant", b.Strings.At(b.Syms.Name[sym]))
			}
		}
	}
	// only these ops have a part of their own no held attribute states
	kind := b.Ops.Kind[i]
	if kind == model.OpExtract {
		add("resultSlot", strconv.FormatUint(uint64(b.Ops.B[i]), 10))
	}
	if kind == model.OpTypeAssert {
		add("form", model.AssertForm(b.Ops.Sub[i]).String())
		variant(model.TypeIx(b.Ops.B[i]))
		if t := model.TypeIx(b.Ops.B[i]); int(t) >= len(b.Types.Kind) || !established(b, t) {
			add("assertedOpen", "true")
		} else {
			add("assertedType", key(t))
		}
	}
	if kind == model.OpConstructObject {
		variant(b.Ops.Type[i])
	}
	if kind == model.OpGlobalRead || kind == model.OpGlobalWrite || kind == model.OpAddrGlobal {
		if sym := b.Ops.A[i]; int(sym) < len(b.Syms.Kind) {
			var parts []string
			for _, x := range []model.StrIx{b.Syms.Pkg[sym], b.Syms.Recv[sym], b.Syms.Name[sym]} {
				if x != model.NoStr {
					parts = append(parts, b.Strings.At(x))
				}
			}
			if n := b.Syms.Ord[sym]; n != 0 {
				parts = append(parts, "#"+strconv.FormatUint(uint64(n), 10))
			}
			add("globalSymbol", b.Syms.Kind[sym].String()+" "+strings.Join(parts, "."))
		}
	}
	if kind == model.OpConstructCollection {
		add("form", model.CollectionForm(b.Ops.Sub[i]).String())
	}
	if t := b.Ops.Type[i]; int(t) < len(b.Types.Kind) && b.Types.Kind[t] != model.TypeBasic && f.typeKeys()[t] == "" {
		if established(b, t) {
			add("typeKey", key(t))
		} else {
			add("typeOpen", "true")
		}
		add("typeForm", strings.TrimPrefix(b.Types.Kind[t].String(), "Type"))
		if n := b.Types.Len[t]; b.Types.Kind[t] == model.TypeArray && n >= 0 {
			add("arrayLength", strconv.FormatInt(n, 10))
		}
	}
	if s := b.Ops.Site[i]; s.End > s.Start {
		add("span", strconv.FormatUint(uint64(s.Start), 10)+"-"+strconv.FormatUint(uint64(s.End), 10))
	}
	if b.Ops.Flags[i]&model.OpSpread != 0 {
		add("spread", "true")
	}
	return out
}

// established reports whether type t and every type it is made of could be established.
func established(b *model.Body, t model.TypeIx) bool {
	seen := map[model.TypeIx]bool{}
	todo := []model.TypeIx{t}
	for len(todo) > 0 {
		t, todo = todo[len(todo)-1], todo[:len(todo)-1]
		if t == model.NoType || int(t) >= len(b.Types.Kind) || seen[t] {
			continue
		}
		seen[t] = true
		if k := b.Types.Kind[t]; k == model.TypeUnresolved || k == model.TypeInvalid {
			return false
		}
		todo = append(todo, b.Types.Elem[t], b.Types.Key[t])
		if s := b.Types.Members[t]; s.N > 0 {
			todo = append(todo, b.TypeMembers.Type[s.Off:s.Off+s.N]...)
		}
	}
	return true
}
