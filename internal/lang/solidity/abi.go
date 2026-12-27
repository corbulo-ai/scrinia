package solidity

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// ABI files (Solidity documentation, "Contract ABI Specification"): the JSON description
// of a contract's external surface the compiler writes and tools keep (a frontend's abi/ directory, Hardhat's
// artifacts, hardhat-deploy's deployments). The language owns them: their functions, events and errors are
// declarations typed by the language's own types and hashed by its own selector rule, which a data format could
// not state.

// abiForm is which layout claims a path as an ABI file.
type abiForm uint8

const (
	abiNone       abiForm = iota
	abiPlain              // *.abi, or *.json below a directory named abi or abis
	abiArtifact           // Hardhat's artifact: artifacts/**/<Source>.sol/<Name>.json (not its <Name>.dbg.json)
	abiDeployment         // hardhat-deploy's deployment record: deployments/**/<Name>.json
)

// abiPath is the layout that claims p as an ABI file, or abiNone. Claims sees the path only, so the layouts are
// the tools' directory conventions; Classify reads the content and ignores a claimed file that holds no ABI.
func abiPath(p string) abiForm {
	base := path.Base(p)
	if strings.HasSuffix(base, ".abi") {
		return abiPlain
	}
	if !strings.HasSuffix(base, ".json") {
		return abiNone
	}
	dirs := strings.Split(path.Dir(p), "/")
	for i, d := range dirs {
		switch d {
		case "artifacts":
			if !strings.HasSuffix(base, ".dbg.json") && i < len(dirs)-1 && strings.HasSuffix(dirs[len(dirs)-1], ".sol") {
				return abiArtifact
			}
		case "deployments":
			return abiDeployment
		}
	}
	for _, d := range dirs {
		if d == "abi" || d == "abis" {
			return abiPlain
		}
	}
	return abiNone
}

// classifyABI classifies a claimed ABI path: the compiler's and the deploy tool's output is Generated, a copy
// under node_modules Vendored, any other ABI file Source; a file whose content is no ABI document (abiDocument) is
// ignored with that reason, never guessed.
func classifyABI(p string, form abiForm, content []byte) lang.Classification {
	c := lang.Classification{Class: model.CodeClassSource, Role: lang.RoleSource}
	switch {
	case underNodeModules(p):
		c.Class = model.CodeClassVendored
	case form == abiArtifact || form == abiDeployment:
		c.Class = model.CodeClassGenerated
	}
	if !abiDocument(content) {
		c.Ignored = lang.IgnoredNotLanguage
	}
	return c
}

// abiDocument reports whether content is an ABI document: a JSON array of objects (the ABI itself), or a JSON
// object whose "abi" member is one (an artifact, a deployment record). Whether each entry is a valid ABI entry is
// the parse step's to check (a malformed entry fails the file's unit).
func abiDocument(content []byte) bool {
	var arr []map[string]json.RawMessage
	if json.Unmarshal(content, &arr) == nil {
		return true
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(content, &obj) != nil {
		return false
	}
	raw, ok := obj["abi"]
	return ok && json.Unmarshal(raw, &arr) == nil
}

// abiParam is one parameter of an ABI entry: its canonical ABI type ("tuple" with Components for a struct), the
// source type the compiler names it by (internalType, since solc 0.5.11), and for an event whether it is a topic.
type abiParam struct {
	Name         string     `json:"name"`
	Type         string     `json:"type"`
	InternalType string     `json:"internalType"`
	Indexed      bool       `json:"indexed"`
	Components   []abiParam `json:"components"`
}

// abiEntry is one entry of an ABI. Constant and Payable are the pre-0.6 form of the state mutability (solc 0.4
// writes them without stateMutability); Gas is Vyper's gas estimate, which the index does not read.
type abiEntry struct {
	Type            string          `json:"type"`
	Name            string          `json:"name"`
	Inputs          []abiParam      `json:"inputs"`
	Outputs         []abiParam      `json:"outputs"`
	StateMutability string          `json:"stateMutability"`
	Anonymous       bool            `json:"anonymous"`
	Constant        bool            `json:"constant"`
	Payable         bool            `json:"payable"`
	Gas             json.RawMessage `json:"gas"`
	site            model.Site      // the entry's bytes in the file
	sig             string          // its canonical signature: its name and its inputs' canonical types (check)
}

// abiDoc is one ABI file read: the contract it describes, the source file its compiler output names (an artifact's
// sourceName; "" when the file names none) and its entries in file order.
type abiDoc struct {
	name, source string
	entries      []abiEntry
}

// abiEntryKinds are the entry types of the specification ("function" when omitted).
var abiEntryKinds = map[string]bool{"function": true, "constructor": true, "receive": true, "fallback": true,
	"event": true, "error": true}

// abiMutabilities are the state mutabilities of the specification.
var abiMutabilities = map[string]bool{"pure": true, "view": true, "nonpayable": true, "payable": true}

// readABI reads an ABI file: a top-level ABI array, or an object whose "abi" member is one, with its contractName
// and sourceName when it has them (Hardhat's and Truffle's artifacts); other members are not read. The contract's
// name is contractName, else the file's name without its extensions. Every entry decodes strictly (an unknown
// member, an unknown entry type or mutability, a named parameter type that is no ABI type is an error).
func readABI(p string, content []byte) (*abiDoc, error) {
	doc := &abiDoc{}
	dec := json.NewDecoder(bytes.NewReader(content))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch tok {
	case json.Delim('['):
		if doc.entries, err = readEntries(dec, content); err != nil {
			return nil, err
		}
	case json.Delim('{'):
		found := false
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, _ := kt.(string)
			switch key {
			case "abi":
				t, err := dec.Token()
				if err != nil {
					return nil, err
				}
				if t != json.Delim('[') {
					return nil, fmt.Errorf("abi member is not an array")
				}
				if doc.entries, err = readEntries(dec, content); err != nil {
					return nil, err
				}
				found = true
			case "contractName":
				if err := dec.Decode(&doc.name); err != nil {
					return nil, fmt.Errorf("contractName: %w", err)
				}
			case "sourceName":
				if err := dec.Decode(&doc.source); err != nil {
					return nil, fmt.Errorf("sourceName: %w", err)
				}
			default:
				var skip json.RawMessage
				if err := dec.Decode(&skip); err != nil {
					return nil, err
				}
			}
		}
		if !found {
			return nil, fmt.Errorf("no abi member")
		}
	default:
		return nil, fmt.Errorf("neither an ABI array nor an object holding one")
	}
	if doc.name == "" {
		doc.name = abiFileName(p)
	}
	return doc, nil
}

// abiFileName is the contract an ABI file names by its file name: the base name without .json and .abi.
func abiFileName(p string) string {
	b := path.Base(p)
	b = strings.TrimSuffix(b, ".json")
	return strings.TrimSuffix(b, ".abi")
}

// readEntries reads the entries of an ABI array whose opening bracket dec has read, each with its bytes in content.
func readEntries(dec *json.Decoder, content []byte) ([]abiEntry, error) {
	var out []abiEntry
	for dec.More() {
		start := int(dec.InputOffset())
		for start < len(content) && strings.IndexByte(", \t\r\n", content[start]) >= 0 {
			start++
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		var e abiEntry
		ed := json.NewDecoder(bytes.NewReader(raw))
		ed.DisallowUnknownFields()
		if err := ed.Decode(&e); err != nil {
			return nil, fmt.Errorf("entry %d: %w", len(out), err)
		}
		if _, err := ed.Token(); !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("entry %d: trailing data", len(out))
		}
		if err := e.check(); err != nil {
			return nil, fmt.Errorf("entry %d: %w", len(out), err)
		}
		e.site = model.Site{Start: uint32(start), End: uint32(dec.InputOffset())}
		out = append(out, e)
	}
	if _, err := dec.Token(); err != nil { // the closing bracket
		return nil, err
	}
	return out, nil
}

// check validates an entry against the specification and fills its defaults (the type function when omitted, the
// state mutability of the legacy members when stateMutability is absent) and its canonical signature.
func (e *abiEntry) check() error {
	if e.Type == "" {
		e.Type = "function"
	}
	if !abiEntryKinds[e.Type] {
		return fmt.Errorf("unknown entry type %q", e.Type)
	}
	switch e.Type {
	case "function", "event", "error":
		if e.Name == "" {
			return fmt.Errorf("%s without a name", e.Type)
		}
	}
	if e.StateMutability == "" {
		switch {
		case e.Payable:
			e.StateMutability = "payable"
		case e.Constant:
			e.StateMutability = "view"
		default:
			e.StateMutability = "nonpayable"
		}
	}
	if e.Type != "event" && e.Type != "error" && !abiMutabilities[e.StateMutability] {
		return fmt.Errorf("unknown state mutability %q", e.StateMutability)
	}
	for i := range e.Outputs {
		if _, err := e.Outputs[i].canonical(); err != nil {
			return err
		}
	}
	parts := make([]string, len(e.Inputs))
	for i := range e.Inputs {
		c, err := e.Inputs[i].canonical()
		if err != nil {
			return err
		}
		parts[i] = c
	}
	e.sig = e.Name + "(" + strings.Join(parts, ",") + ")"
	return nil
}

// canonical is a parameter's canonical ABI type: a tuple is its components' types in parentheses, with the
// tuple's array suffixes after them.
func (a *abiParam) canonical() (string, error) {
	base, suffix := splitArray(a.Type)
	if base != "tuple" {
		if len(a.Components) > 0 {
			return "", fmt.Errorf("parameter %q: components on type %s", a.Name, a.Type)
		}
		t, err := parseType(a.Type)
		if err != nil || !elementaryOrArray(t) {
			return "", fmt.Errorf("parameter %q: %q is no ABI type", a.Name, a.Type)
		}
		return a.Type, nil
	}
	parts := make([]string, len(a.Components))
	for i := range a.Components {
		c, err := a.Components[i].canonical()
		if err != nil {
			return "", err
		}
		parts[i] = c
	}
	return "(" + strings.Join(parts, ",") + ")" + suffix, nil
}

// elementaryOrArray reports an elementary type or arrays of one (or the external function type, "function").
func elementaryOrArray(t *typeExpr) bool {
	for t.kind == tArray {
		t = t.elem
	}
	return t.kind == tElementary || t.kind == tUser && t.name == "function"
}

// splitArray splits a type at its first array suffix: "tuple[2][]" is "tuple" and "[2][]".
func splitArray(t string) (base, suffix string) {
	if i := strings.IndexByte(t, '['); i >= 0 {
		return t[:i], t[i:]
	}
	return t, ""
}
