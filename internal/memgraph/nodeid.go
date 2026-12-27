package memgraph

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// NodeID is node n's stable id within the generation: for a value ("v:<unit>:<key>:<op>"),
// a field ("f:<unit>:<key>"), a package variable ("g:…"), a package constant ("k:…"), a type declaration ("y:…"), a repository callable ("c:<unit>:<key>") and an
// external node ("x:<link unit kind>:<key>"); "<prefix>:<unit>:<key>:<index>" for the other local nodes; "e:…", "d:…", "t:<key>"
// for element, other declaration and type nodes; "fb:<key>" and "vs:<key>" for a fallback node and a value set; "fr:<file row>", "u:<unit>", "md:<module row>", "gen:0" for the
// structure nodes (structure.go).
func (gr *Graph) NodeID(n uint32) string {
	k := gr.Kinds[n]
	switch k {
	case KindCallable:
		if gr.Fn(n) || gr.cl.Nodes.Unit[n] != model.NoIndex {
			return fmt.Sprintf("c:%d:%x", gr.cl.Nodes.Unit[n], gr.cl.Nodes.Key[n][:])
		}
		return fmt.Sprintf("x:%d:%x", gr.cl.Nodes.Kind[n], gr.cl.Nodes.Key[n][:])
	case KindFallback:
		d, ok := gr.Decl(n)
		if !ok {
			return "?" // no node of the held declarations: NodeOf refuses it
		}
		return "fb:" + hex.EncodeToString(d.Key[:])
	case KindValueSet:
		d, ok := gr.Decl(n)
		if !ok {
			return "?"
		}
		return "vs:" + hex.EncodeToString(d.Key[:])
	case KindDecl, KindElems, KindType:
		d, ok := gr.Decl(n)
		if !ok {
			return "?"
		}
		switch {
		case k == KindType:
			return "t:" + hex.EncodeToString(d.Key[:])
		case k == KindDecl && d.Unit != model.NoIndex && d.Sub == 0 && gr.Flags[n]&FlagConstant != 0:
			return fmt.Sprintf("k:%d:%x", d.Unit, d.Key[:])
		case k == KindDecl && d.Unit != model.NoIndex && d.Sub == 0 && gr.isTypeDecl(n):
			return fmt.Sprintf("y:%d:%x", d.Unit, d.Key[:])
		case k == KindDecl && d.Unit != model.NoIndex && d.Sub == 0 && gr.Flags[n]&FlagGlobal != 0:
			return fmt.Sprintf("g:%d:%x", d.Unit, d.Key[:])
		case k == KindDecl && d.Unit != model.NoIndex && d.Sub == 0:
			return fmt.Sprintf("f:%d:%x", d.Unit, d.Key[:])
		}
		p := "d"
		if k == KindElems {
			p = "e"
		}
		if d.Unit != model.NoIndex {
			return fmt.Sprintf("%s:%d:%x:%d", p, d.Unit, d.Key[:], d.Sub)
		}
		return fmt.Sprintf("%s:x%d:%s:%x:%d", p, d.Ext, d.Path, d.Key[:], d.Sub)
	case KindFile, KindUnit, KindModule, KindGeneration:
		return gr.structureID(n)
	case KindCollection, KindStoreField:
		return gr.persistID(n)
	case KindClass:
		if i, ok := gr.layerClass(n); ok {
			return layerClassID(i)
		}
	case KindInvalid, KindGroup, kindCount:
		return "?"
	}
	c := gr.Owner[n]
	return fmt.Sprintf("%s:%d:%x:%d", idPrefix[k], gr.cl.Nodes.Unit[c], gr.cl.Nodes.Key[c][:], gr.Local(n))
}

// extKey is an external call-layer node's identity: its kind and key.
type extKey struct {
	kind model.LinkUnitKind
	key  model.KeyHash
}

// NodeOf is the node an id names (NodeID's inverse).
func (gr *Graph) NodeOf(id string) (uint32, error) {
	bad := func(why string) (uint32, error) { return 0, fmt.Errorf("memgraph: node id %q: %s", id, why) }
	parts := strings.Split(id, ":")
	key := func(s string) (model.KeyHash, bool) {
		var k model.KeyHash
		raw, err := hex.DecodeString(s)
		if err != nil || len(raw) != len(k) {
			return k, false
		}
		copy(k[:], raw)
		return k, true
	}
	num := func(s string) (uint32, bool) {
		v, err := strconv.ParseUint(s, 10, 32)
		return uint32(v), err == nil
	}
	if strings.HasPrefix(id, "sc:") {
		if n, ok := gr.layerClassOf(id); ok {
			return n, nil
		}
		return bad("no similarity class")
	}
	switch p := parts[0]; {
	case (p == "col" || p == "cf") && len(parts) == 2:
		i, ok := num(parts[1])
		if n, found := gr.persistOf(p, i); ok && found {
			return n, nil
		}
		return bad("no such collection or field")
	case (p == "fr" || p == "u" || p == "md" || p == "gen") && len(parts) == 2:
		i, ok := num(parts[1])
		if n, found := gr.structureOf(p, i); ok && found {
			return n, nil
		}
		return bad("no such file, unit, module or generation")
	case p == "x" && len(parts) == 3:
		kind, okk := num(parts[1])
		k, ok := key(parts[2])
		if c, found := gr.ext[extKey{kind: model.LinkUnitKind(kind), key: k}]; ok && okk && found {
			return c, nil
		}
		return bad("no external node")
	case p == "fb" && len(parts) == 2:
		k, ok := key(parts[1])
		if n, found := gr.Decls[fallbackKey(k)]; ok && found {
			return n, nil
		}
		return bad("no fallback node")
	case p == "vs" && len(parts) == 2:
		k, ok := key(parts[1])
		if n, found := gr.Decls[valueSetKey(k)]; ok && found {
			return n, nil
		}
		return bad("no value set")
	case p == "t" && len(parts) == 2:
		k, ok := key(parts[1])
		if n, found := gr.Decls[DeclKey{Unit: model.NoIndex, Key: k, Plane: KindType}]; ok && found {
			return n, nil
		}
		return bad("no type node")
	case (p == "f" || p == "g" || p == "k" || p == "y") && len(parts) == 3:
		u, ok1 := num(parts[1])
		k, ok2 := key(parts[2])
		if n, found := gr.Decls[DeclKey{Unit: u, Key: k, Plane: KindDecl}]; ok1 && ok2 && found {
			return n, nil
		}
		return bad("no declaration node")
	case (p == "d" || p == "e") && len(parts) >= 4:
		plane := KindDecl
		if p == "e" {
			plane = KindElems
		}
		d := DeclKey{Plane: plane}
		var ok bool
		if strings.HasPrefix(parts[1], "x") && len(parts) >= 5 {
			// "<p>:x<ext>:<path>:<key>:<sub>": the path is a package path, which may itself hold ':' (node:fs)
			ext, okx := num(strings.TrimPrefix(parts[1], "x"))
			d.Unit, d.Ext, d.Path = model.NoIndex, model.LinkUnitKind(ext), strings.Join(parts[2:len(parts)-2], ":")
			k, okk := key(parts[len(parts)-2])
			s, oks := num(parts[len(parts)-1])
			d.Key, d.Sub, ok = k, s, okx && okk && oks
		} else if len(parts) == 4 {
			u, oku := num(parts[1])
			k, okk := key(parts[2])
			s, oks := num(parts[3])
			d.Unit, d.Key, d.Sub, ok = u, k, s, oku && okk && oks
		}
		if n, found := gr.Decls[d]; ok && found {
			return n, nil
		}
		return bad("no such node")
	}
	if len(parts) < 3 {
		return bad("too few fields")
	}
	u, ok1 := num(parts[1])
	k, ok2 := key(parts[2])
	c, found := gr.repo[unitKey{u, k}]
	if !ok1 || !ok2 || !found {
		return bad("no callable")
	}
	if parts[0] == "c" && len(parts) == 3 {
		return c, nil
	}
	if len(parts) != 4 {
		return bad("too few fields")
	}
	i, ok := num(parts[3])
	f := gr.fns[c]
	if !ok || f == nil {
		return bad("no index or no facts")
	}
	for li, kind := range localKinds {
		if idPrefix[kind] == parts[0] {
			if i >= f.n[li] {
				return bad("index past the range")
			}
			return f.off[li] + i, nil
		}
	}
	return bad("unknown kind")
}

// intern is the node of declaration key k.
func (gr *Graph) intern(k DeclKey) uint32 {
	if id, ok := gr.Decls[k]; ok {
		return id
	}
	id := gr.declBase + uint32(len(gr.decl))
	gr.Decls[k] = id
	gr.decl = append(gr.decl, k)
	return id
}

// Decl is the key of a declaration-like node.
func (gr *Graph) Decl(n uint32) (DeclKey, bool) {
	if n < gr.declBase || n-gr.declBase >= uint32(len(gr.decl)) {
		return DeclKey{}, false
	}
	return gr.decl[n-gr.declBase], true
}
