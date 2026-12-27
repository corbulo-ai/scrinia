package solidity

import (
	"encoding/hex"
	"math/big"
	"strconv"
	"strings"

	"golang.org/x/crypto/sha3"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// keccak256 is Ethereum's Keccak-256 (the pre-standard SHA-3 solc uses for selectors and topics).
func keccak256(s string) []byte {
	h := sha3.NewLegacyKeccak256()
	h.Write([]byte(s))
	return h.Sum(nil)
}

// abiType is a type's canonical ABI name (Solidity documentation, "Contract ABI Specification": uint256 for uint,
// address for address payable and contracts, uint8 for an enum, a value type's underlying type, a tuple for a
// struct, function for a function type); ok false when a part does not resolve.
func (p *plan) abiType(t *st) (string, bool) {
	switch t.k {
	case kElem:
		if t.is("address payable") {
			return "address", true
		}
		return t.name, true
	case kArray:
		e, ok := p.abiType(t.elem)
		if t.n < 0 {
			return e + "[]", ok
		}
		return e + "[" + strconv.FormatInt(t.n, 10) + "]", ok
	case kUser:
		switch t.ref.kind {
		case declContract, declAbstract, declInterface:
			return "address", true
		case declEnum:
			return "uint8", true
		case declValueType:
			tf := p.typeOfName(t.ref.file, t.ref.owner, t.ref.name)
			return tf.Under, tf != nil
		case declStruct:
			_, ts := p.fieldsOf(t)
			var parts []string
			for _, f := range ts {
				a, ok := p.abiType(f)
				if !ok {
					return "", false
				}
				parts = append(parts, a)
			}
			return "(" + strings.Join(parts, ",") + ")", true
		case declLibrary, declError, declEvent, declFunction, declConstant:
		}
	case kFunc:
		return "function", true
	case kMap, kTuple, kUnres:
	}
	return "", false
}

// signature is a function's, error's or event's canonical signature: its name and its parameters' ABI types.
func (p *plan) signature(name string, ps []*st) (string, bool) {
	parts := make([]string, len(ps))
	for i, t := range ps {
		a, ok := p.abiType(t)
		if !ok {
			return "", false
		}
		parts[i] = a
	}
	return name + "(" + strings.Join(parts, ",") + ")", true
}

// hashConst is the constant a selector or topic is: the first k bytes of the signature's Keccak-256, as an integer
// literal of its own width converted implicitly to bytes<k> (an aggregate literal has no creation rule in derive).
func (x *bx) hashConst(n treesitter.Node, sig string, k int) model.ValIx {
	sum := keccak256(sig)[:k]
	v := new(big.Int).SetBytes(sum)
	it := elemT("uint" + strconv.Itoa(8*k))
	var bits uint64
	if v.IsUint64() {
		bits = v.Uint64()
	}
	h := x.head(n, it)
	h.Flags |= model.OpImplicit
	lit := x.typedV(x.b.Ops().Literal(h, x.b.Lit(model.LitInt, bits, v.String()), model.NoSym), it)
	bt := elemT("bytes" + strconv.Itoa(k))
	ch := x.head(n, bt)
	ch.Flags |= model.OpImplicit
	return x.typedV(x.b.Ops().Convert(ch, model.ConvertValue, lit), bt)
}

// hexOf is a selector's or topic's hexadecimal text (tests compare it with solc's).
func hexOf(sig string, k int) string { return hex.EncodeToString(keccak256(sig)[:k]) }

// builtinCall is a call of a function the language declares (abi.*, keccak256, bytes.concat, …: Solidity
// documentation, "Units and Globally Available Variables"): FuncRef.Function naming it (a symbol of BuiltinPackage,
// the catalogue's builtin tier says what it does), resolved, its result type the language's.
func (x *bx) builtinCall(n, callee treesitter.Node, recv, name string, res *st, args []arg) model.ValIx {
	var vals []model.ValIx
	for _, a := range args {
		vals = append(vals, x.expr(a.n))
	}
	return x.builtinCallOf(n, callee, recv, name, res, vals)
}

// builtinCallOf is builtinCall with its arguments evaluated.
func (x *bx) builtinCallOf(n, callee treesitter.Node, recv, name string, res *st, vals []model.ValIx) model.ValIx {
	var ps []*st
	for _, v := range vals {
		ps = append(ps, x.typeOf(v))
	}
	rs := []*st{res}
	if res.k == kTuple {
		rs = res.mems
	}
	ch := chosen{ps: ps, rs: rs, vals: vals, ok: true}
	x.ctxRow(n, rBuiltinCall)
	return x.callTo(n, callee, ch, translate.SymSpec{Kind: model.SymFunction, Pkg: BuiltinPackage, Recv: recv, Name: name}, model.FuncRefFunction,
		model.NoOp, resolved, 0)
}

// abiCall is abi.encode, encodePacked, encodeWithSelector, encodeWithSignature, encodeCall and decode (Solidity
// documentation, "ABI Encoding and Decoding Functions"): builtin calls with typed results (bytes memory; decode's
// the types it names). encodeCall(f, (a, b)) passes f's selector, computed (a constant), then the arguments.
func (x *bx) abiCall(n, callee treesitter.Node, name string) model.ValIx {
	x.ctxRow(n, rAbi)
	args := x.callArgs(n)
	data := elemT("bytes").withLoc("memory")
	switch name {
	case "decode":
		if len(args) != 2 {
			break
		}
		d := x.exprWant(args[0].n, data)
		res := x.typesOf(args[1].n)
		return x.builtinCallOf(n, callee, "abi", name, res, []model.ValIx{d})
	case "encodeCall":
		if len(args) != 2 {
			break
		}
		sel, ps := x.selectorOf(args[0].n)
		vals := []model.ValIx{sel}
		elems := []treesitter.Node{args[1].n}
		if u := x.unwrap(args[1].n); x.w.kind(u) == "tuple_expression" {
			elems = nil
			for _, s := range x.slots(u) {
				if s != nil {
					elems = append(elems, *s)
				}
			}
		}
		for i, e := range elems {
			var w *st
			if i < len(ps) {
				w = ps[i]
			}
			vals = append(vals, x.exprWant(e, w))
		}
		return x.builtinCallOf(n, callee, "abi", name, data, vals)
	}
	return x.builtinCall(n, callee, "abi", name, data, args)
}

// typesOf is the type list abi.decode names ((uint256, address) or one type): a tuple of them.
func (x *bx) typesOf(n treesitter.Node) *st {
	u := x.unwrap(n)
	for x.w.kind(u) == "parenthesized_expression" { // one type alone: (uint256)
		cs := x.named(u)
		if len(cs) != 1 {
			break
		}
		u = x.unwrap(cs[0])
	}
	var nodes []treesitter.Node
	if x.w.kind(u) == "tuple_expression" {
		for _, s := range x.slots(u) {
			if s != nil {
				nodes = append(nodes, *s)
			}
		}
	} else {
		nodes = []treesitter.Node{u}
	}
	var ts []*st
	for _, c := range nodes {
		te, err := x.exprAsType(x.unwrap(c))
		if err != nil {
			ts = append(ts, &st{k: kUnres, name: x.w.text(c), why: model.ReasonParseRecovery})
			continue
		}
		t := x.p.stOf(te, x.f, x.tk.contract, "")
		ts = append(ts, t.withLoc("memory"))
	}
	if len(ts) == 1 {
		return ts[0]
	}
	return &st{k: kTuple, mems: ts}
}

// exprAsType reads an expression that writes a type (abi.decode's arguments): an elementary type, a name, an array.
func (x *bx) exprAsType(n treesitter.Node) (*typeExpr, error) {
	switch x.w.kind(n) {
	case "primitive_type", "user_defined_type":
		return x.w.typeOf(n)
	case "identifier", "member_expression":
		return &typeExpr{kind: tUser, name: x.path(n)}, nil
	case "array_access":
		base, _ := n.Field(x.fl.base)
		el, err := x.exprAsType(x.unwrap(base))
		if err != nil {
			return nil, err
		}
		length := ""
		if idx, ok := n.Field(x.fl.index); ok {
			length = literalLength(x.w.text(idx))
		}
		return &typeExpr{kind: tArray, elem: el, length: length}, nil
	}
	return nil, errNotType
}

// errNotType is an expression that writes no type.
var errNotType = &notTypeError{}

type notTypeError struct{}

func (*notTypeError) Error() string { return "not a type" }

// selectorOf is the 4-byte selector of the function an expression names (I.f, C.f, this.f, a contract value's f,
// f of this contract), computed from its signature as a constant, and its parameter types; a name that is not one
// function is an opaque value of order 3d's call rows.
func (x *bx) selectorOf(n treesitter.Node) (model.ValIx, []*st) {
	if c, ok := x.namedFunction(n); ok {
		ps, _ := x.sigOf(c)
		if sig, ok := x.p.signature(c.f.Name, ps); ok {
			return x.hashConst(n, sig, 4), ps
		}
	}
	return x.opaque(n, rTypeMember, elemT("bytes4")), nil
}

// namedFunction is the one function a function-naming expression denotes (no overload of its name).
func (x *bx) namedFunction(n treesitter.Node) (fnRef, bool) {
	n = x.unwrap(n)
	var cands []fnRef
	switch x.w.kind(n) {
	case "identifier":
		if r := x.lookup(x.w.text(n)); r.kind == refFuncs {
			cands = r.fns
		}
	case "member_expression":
		obj, _ := n.Field(x.fl.object)
		prop, _ := n.Field(x.fl.property)
		ou := x.unwrap(obj)
		var ref typeRef
		switch {
		case x.w.kind(ou) == "identifier" && x.w.text(ou) == "this":
			ref = typeRef{file: x.f, name: x.tk.contract, kind: declContract}
		case x.w.kind(ou) == "identifier" && !x.isValue(ou):
			r := x.lookup(x.w.text(ou))
			if r.kind != refType {
				return fnRef{}, false
			}
			ref = r.ty
		default:
			return fnRef{}, false
		}
		if ref.kind == declLibrary {
			for _, f := range x.p.funcsOf(ref.file, ref.name, x.w.text(prop)) {
				if f.Kind == fnFunction {
					cands = append(cands, fnRef{owner: ckey{ref.file, ref.name}, kind: declLibrary, f: f})
				}
			}
		} else {
			cands = x.contractFuncs(ref, x.w.text(prop))
		}
	}
	if len(cands) == 0 || !sameParams(cands) {
		return fnRef{}, false
	}
	for _, c := range cands[1:] {
		if c.f.Name != cands[0].f.Name {
			return fnRef{}, false
		}
	}
	return cands[0], true
}

// builtinFuncs are the language's functions translated as builtin calls, with their result types (gasleft is the
// environment's: order 3e).
var builtinFuncs = map[string]*st{"keccak256": elemT("bytes32"), "sha3": elemT("bytes32"), "sha256": elemT("bytes32"),
	"ripemd160": elemT("bytes20"), "ecrecover": tAddress, "addmod": tUint256, "mulmod": tUint256,
	"blockhash": elemT("bytes32"), "blobhash": elemT("bytes32")}
