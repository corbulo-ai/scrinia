package solidity

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// docComment is the NatSpec comment written right before the declaration starting at off (Solidity documentation,
// "NatSpec Format": a /// line comment, or several in a row, or one /** … */ block, directly above the declaration
// with nothing but white space between), its comment markers removed; "" when there is none.
func docComment(src []byte, off uint32) string {
	end := len(bytes.TrimRight(src[:off], " \t\r\n"))
	if end >= 2 && string(src[end-2:end]) == "*/" {
		start := bytes.LastIndex(src[:end-2], []byte("/*"))
		if start < 0 || !bytes.HasPrefix(src[start:], []byte("/**")) || bytes.HasPrefix(src[start:], []byte("/**/")) {
			return ""
		}
		var b strings.Builder
		for _, l := range strings.Split(string(src[start+3:end-2]), "\n") {
			l = strings.TrimSpace(l)
			l = strings.TrimPrefix(l, "*")
			b.WriteString(strings.TrimSpace(l))
			b.WriteString("\n")
		}
		return b.String()
	}
	var lines []string
	for end > 0 {
		ls := bytes.LastIndexByte(src[:end], '\n') + 1
		l := strings.TrimSpace(string(src[ls:end]))
		if !strings.HasPrefix(l, "///") {
			break
		}
		lines = append([]string{strings.TrimSpace(strings.TrimPrefix(l, "///"))}, lines...)
		end = len(bytes.TrimRight(src[:ls], " \t\r\n"))
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// natspecTag is one tag of a doc comment: its name (after @) and its text up to the next tag.
type natspecTag struct{ name, text string }

// natspecTags are a doc comment's tags in order.
func natspecTags(doc string) []natspecTag {
	var out []natspecTag
	for _, l := range strings.Split(doc, "\n") {
		if strings.HasPrefix(l, "@") {
			name, text, _ := strings.Cut(l[1:], " ")
			out = append(out, natspecTag{name: strings.TrimSpace(name), text: strings.TrimSpace(text)})
			continue
		}
		if len(out) > 0 && l != "" {
			out[len(out)-1].text = strings.TrimSpace(out[len(out)-1].text + " " + l)
		}
	}
	return out
}

// upgradeAttributes writes the upgrade annotations of declaration d (node n) as typed attributes: OpenZeppelin's
// NatSpec tags @custom:oz-upgrades-from <reference> on a contract (AttributeUpgradesFrom, the reference resolved in
// the file's scope: a contract name, or a fully qualified source:Name naming a source unit of the plan; NoSym when it
// resolves to no contract, never a guess by name) and @custom:oz-upgrades-unsafe-allow[-reachable] <check> … on any
// declaration (AttributeUpgradesUnsafeAllow, one per check named). Nothing is compared here: whether two layouts are
// compatible is a reader's comparison of their storage rows.
func (dw *declWriter) upgradeAttributes(d model.DeclIx, n treesitter.Node, contract bool) {
	doc := docComment(dw.w.t.Source(), n.Start())
	if doc == "" {
		return
	}
	for _, t := range natspecTags(doc) {
		switch t.name {
		case "custom:oz-upgrades-from":
			if !contract || t.text == "" {
				continue
			}
			ref := strings.Fields(t.text)[0]
			sym := model.NoSym
			if r, ok := dw.upgradeRef(ref); ok {
				sym = dw.fb.Sym(translate.SymSpec{Kind: model.SymType, Pkg: dw.p.pkg(r.file), Recv: r.owner, Name: r.name})
			}
			dw.fb.AddAttributeRef(d, model.AttributeUpgradesFrom, dw.fb.String(ref), model.NoStr, site(n),
				model.AttributeRef{Scope: model.NoDecl, Call: model.NoOp, Ref: sym})
		case "custom:oz-upgrades-unsafe-allow", "custom:oz-upgrades-unsafe-allow-reachable":
			value := model.NoStr
			if strings.HasSuffix(t.name, "-reachable") {
				value = dw.fb.String("reachable")
			}
			for _, check := range strings.Fields(t.text) {
				dw.fb.AddAttribute(d, model.AttributeUpgradesUnsafeAllow, dw.fb.String(check), value, site(n))
			}
		}
	}
}

// upgradeRef resolves an @custom:oz-upgrades-from reference: source:Name names the top-level contract Name of the
// source unit whose path is source; a plain name the contract it names in the file's scope.
func (dw *declWriter) upgradeRef(ref string) (typeRef, bool) {
	if source, name, qualified := strings.Cut(ref, ":"); qualified {
		for i, f := range dw.p.files {
			if f.Path == source {
				if c := dw.p.contractOf(ckey{i, name}); c != nil && (c.Kind == declContract || c.Kind == declAbstract) {
					return typeRef{file: i, name: name, kind: c.Kind}, true
				}
			}
		}
		return typeRef{}, false
	}
	r, why := dw.p.globalType(dw.f, strings.Split(ref, "."))
	if why != model.ReasonInvalid || r.owner != "" || r.kind != declContract && r.kind != declAbstract {
		return typeRef{}, false
	}
	return r, true
}

// storageGap writes the storage-gap attribute of state variable d (node n, named name): a variable named __gap whose
// type is a fixed-size uint256 array reserves that many slots for its contract's later versions (OpenZeppelin's
// convention in its upgradeable contracts before namespaced storage). Key is the element type, Value the slot count.
func (dw *declWriter) storageGap(d model.DeclIx, n treesitter.Node, name string) {
	if name != "__gap" {
		return
	}
	tn, ok := n.Field(dw.w.f.typ)
	if !ok {
		return
	}
	t, err := dw.w.typeOf(tn)
	if err != nil {
		return
	}
	elem, rest, ok := strings.Cut(t.canonical(), "[")
	count, closed := strings.CutSuffix(rest, "]")
	if !ok || !closed || elem != "uint256" || strings.ContainsAny(count, "[]") {
		return
	}
	k, err := strconv.ParseUint(count, 10, 64)
	if err != nil || k == 0 {
		return
	}
	dw.fb.AddAttribute(d, model.AttributeStorageGap, dw.fb.String(elem), dw.fb.String(strconv.FormatUint(k, 10)), site(n))
}
