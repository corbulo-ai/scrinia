package solidity

import (
	"math/big"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// envTypes are the types of the environment's members (Solidity documentation, "Block and Transaction
// Properties"); reading them is order 3e's.
var envTypes = map[string]*st{"msg.sender": tAddress, "msg.value": tUint256, "msg.data": elemT("bytes").withLoc("calldata"),
	"msg.sig": elemT("bytes4"), "msg.gas": tUint256, "tx.origin": tAddress, "tx.gasprice": tUint256,
	"block.timestamp": tUint256, "block.number": tUint256, "block.difficulty": tUint256, "block.prevrandao": tUint256,
	"block.gaslimit": tUint256, "block.chainid": tUint256, "block.basefee": tUint256, "block.blobbasefee": tUint256,
	"block.coinbase": elemT("address payable")}

// member reads obj.prop: a struct's member, an array's length, an enum's member, a constant of a contract or a
// unit; the environment (msg, tx, block), an address's members, a function or selector named through a type or
// a contract value are of later orders (pending).
func (x *bx) member(n treesitter.Node) model.ValIx {
	obj, _ := n.Field(x.fl.object)
	prop, _ := n.Field(x.fl.property)
	name := x.w.text(prop)
	ou := x.unwrap(obj)
	if name == "selector" {
		if v, ok := x.selector(n, obj); ok {
			return v
		}
	}
	if x.w.kind(ou) == "meta_type_expression" {
		return x.metaMember(n, ou, name)
	}
	if x.w.kind(ou) == "identifier" && !x.isValue(ou) {
		on := x.w.text(ou)
		r := x.lookup(on)
		switch r.kind {
		case refBuiltin:
			switch on {
			case "msg", "tx", "block":
				return x.envMember(n, on, name)
			case "abi":
				return x.opaque(n, rAbi, nil)
			case "super":
				return x.opaque(n, rSuper, nil)
			}
			return x.opaque(n, rTypeMember, nil)
		case refType:
			return x.typeMember(n, r.ty, name)
		case refUnit:
			return x.unitMember(n, r.ty.file, name)
		case refUnknown:
			sym := x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: r.pkg, Name: on})
			x.b.Unresolved(model.UnresolvedMember, on, r.why, x.site(ou), sym, model.NoOp)
			return x.opaqueWhy(n, r.why)
		case refFuncs:
			return x.opaque(n, rTypeMember, nil) // f.selector, f.address
		case refLocal, refState, refConst:
		}
	}
	return x.read(x.place(n), n)
}

// memberOf is a member of a value that is no struct: an array's or bytes' length, an address's members (order 3e),
// a function named through a contract value, a function value's selector or address (order 3d).
func (x *bx) memberOf(n treesitter.Node, bv model.ValIx) model.ValIx {
	prop, _ := n.Field(x.fl.property)
	name := x.w.text(prop)
	t := x.typeOf(bv)
	switch {
	case name == "length" && t != nil && (t.k == kArray || t.is("bytes") || t.k == kElem && len(t.name) > 5 && t.name[:5] == "bytes"):
		h := x.head(n, tUint256)
		if storageBytes(t) {
			h.Panics = model.PanicCorruptEncoding
		}
		return x.typedV(x.b.Ops().Operator(h, model.OperatorLen, bv, model.NoOp), tUint256)
	case t != nil && t.isAddress() && (name == "balance" || name == "code" || name == "codehash"):
		mt := map[string]*st{"balance": tUint256, "code": elemT("bytes").withLoc("memory"), "codehash": elemT("bytes32")}[name]
		return x.envRead(n, rAddressMember, "address", name, mt, bv)
	case t != nil && t.k == kUser && name == "balance" && (t.ref.kind == declContract || t.ref.kind == declAbstract):
		// before 0.5 a contract value had its address's members (solc 0.4.26: "Using contract member "balance"
		// inherited from the address type is deprecated"): this.balance is address(this).balance
		return x.envRead(n, rAddressMember, "address", name, tUint256, bv)
	case t != nil && t.k == kUnres:
		return x.opaqueWhy(n, t.why)
	}
	x.pendingNode(n, rTypeMember)
	return x.typedV(x.b.OpaqueValue(translate.OpaqueSpec{Row: translate.Row{No: rTypeMember}, Kind: model.OpaqueValue,
		Reason: model.ReasonNotBuilt, Open: model.LayerValue, Site: x.site(n), Sym: model.NoSym, Type: x.p.intern(nil, x.b)},
		open(model.ReasonNotBuilt), bv), nil)
}

// typeMember is T.m for a type T: an enum's member (its ordinal: Solidity documentation, "Enums"), a constant of
// a contract or library; a function or member type named through T is order 3d's.
func (x *bx) typeMember(n treesitter.Node, ty typeRef, name string) model.ValIx {
	switch ty.kind {
	case declEnum:
		tf := x.p.typeOfName(ty.file, ty.owner, ty.name)
		for i, f := range tf.Fields {
			if f.Name == name {
				t := &st{k: kUser, ref: ty}
				sym := x.b.Sym(translate.SymSpec{Kind: model.SymConstant, Pkg: x.p.pkg(ty.file), Recv: recvOf(ty), Name: name})
				return x.typedV(x.b.Ops().Literal(x.head(n, t), x.b.Lit(model.LitInt, uint64(i), big.NewInt(int64(i)).String()), sym), t)
			}
		}
		x.fail("line %d: enum %s has no member %s", x.w.line(n.Start()), ty.name, name)
		return model.NoOp
	case declContract, declAbstract, declInterface, declLibrary:
		if r, ok := x.memberRef(ckey{ty.file, ty.name}, name); ok && r.kind == refConst {
			return x.constRead(n, r)
		}
		if ty.kind != declInterface && ty.kind != declLibrary {
			if fns := x.contractFuncs(ty, name); len(fns) > 0 && x.throughBase(ty, fns[0]) == resolved {
				return x.funcValue(n, nameRef{kind: refFuncs, fns: fns}, true)
			}
		}
	case declStruct, declValueType, declError, declEvent, declFunction, declConstant:
	}
	return x.opaque(n, rTypeMember, nil)
}

// unitMember is U.m for a unit an import aliases: a constant of it; anything else named through it is read where
// it is used (a call, a type).
func (x *bx) unitMember(n treesitter.Node, file int, name string) model.ValIx {
	if bs := x.p.globals[file][name]; len(bs) > 0 {
		if r := x.globalRef(bs); r.kind == refConst && r.v != nil {
			return x.constRead(n, r)
		}
	}
	return x.opaque(n, rTypeMember, nil)
}
