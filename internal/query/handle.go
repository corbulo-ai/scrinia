package query

import (
	"fmt"
	"strings"
)

// HandleKind is the kind of subject a handle names. The five of §8.9 name callables and
// values; every other node kind the reader holds is named by its Section node kind, so any answer's node is a
// handle for the next question.
type HandleKind string

// The handle kinds of §8.9.
const (
	HandleFn    HandleKind = "fn"    // a callable: a repository callable, a declaration outside the repository, a dispatch node
	HandleCall  HandleKind = "call"  // the value of a call op (a call, a call whose callee is unknown)
	HandleRead  HandleKind = "read"  // the value of an op reading a cell other code may write: a package variable, a field, an element, through a pointer, a channel
	HandleOp    HandleKind = "op"    // the value of any other op
	HandleValue HandleKind = "value" // a value that is no op: a merge of a callable's derived facts
)

// The handle kinds of the other node kinds the reader holds, each its Section node kind's name.
const (
	HandleField                 = HandleKind(NodeField)
	HandleGlobal                = HandleKind(NodeGlobal)
	HandleConstant              = HandleKind(NodeConstant)
	HandleTypeDecl              = HandleKind(NodeTypeDecl)
	HandleMemory     HandleKind = "memory"
	HandleSlot       HandleKind = "slot"
	HandleBlock      HandleKind = "block"
	HandleObject     HandleKind = "object"
	HandleSet        HandleKind = "set"
	HandleElements   HandleKind = "elements"
	HandleWiring     HandleKind = "wiring"
	HandleType       HandleKind = "type"
	HandleDecl       HandleKind = "declaration"
	HandleLibPassed  HandleKind = "lib-passed"
	HandleFile       HandleKind = "file"
	HandleUnit       HandleKind = "unit"
	HandleModule     HandleKind = "module"
	HandleGeneration HandleKind = "generation"
	HandleFallback   HandleKind = "fallback"  // an indirect call's fallback node
	HandleValueSet   HandleKind = "value-set" // a value set a fallback node's rule reads
	// HandleClass names a class node: a value class of one callable or a similarity layer class, held nodes a question may start from, follow and get.
	HandleClass HandleKind = "class"
	// HandlePred names a row of a callable's typed branch predicate (a test, or the Not/And/Or of its children).
	HandlePred HandleKind = "pred"
	// HandleCollection and HandleStoreField name a collection of persisted data and a field of one.
	HandleCollection HandleKind = "collection"
	HandleStoreField HandleKind = "store-field"
	// HandleGroup names a group node of a group answer: a node of that answer only, so a reader refuses it as a
	// subject of the held graph (get, neighbours, a start); a find of kind group run on the answer reads it.
	HandleGroup = HandleKind(NodeGroup)
)

var handleKinds = map[HandleKind]bool{HandleFn: true, HandleCall: true, HandleRead: true, HandleOp: true, HandleValue: true,
	HandleField: true, HandleGlobal: true, HandleConstant: true, HandleTypeDecl: true, HandleMemory: true, HandleSlot: true, HandleBlock: true,
	HandleObject: true, HandleSet: true, HandleElements: true, HandleWiring: true, HandleType: true, HandleDecl: true,
	HandleLibPassed: true, HandleFile: true, HandleUnit: true, HandleModule: true,
	HandleGeneration: true, HandleFallback: true, HandleValueSet: true, HandleClass: true, HandlePred: true, HandleCollection: true,
	HandleStoreField: true, HandleGroup: true}

// Names reports whether a handle of kind k may name a subject of kind subject: its own kind, or a wider kind of the
// same node — op names any op's value (a call's, a read's), value any value.
func (k HandleKind) Names(subject HandleKind) bool {
	switch k {
	case subject:
		return true
	case HandleOp:
		return subject == HandleCall || subject == HandleRead
	case HandleValue:
		return subject == HandleCall || subject == HandleRead || subject == HandleOp
	}
	return false
}

// Handle names one subject of one generation: its kind, the generation's manifest address and the
// node's id in the Section. Its wire form is "kind|generation|id".
type Handle struct {
	Kind       HandleKind
	Generation string
	ID         string
}

// String is the handle's wire form.
func (h Handle) String() string { return string(h.Kind) + "|" + h.Generation + "|" + h.ID }

// ParseHandle reads a handle's wire form "kind|generation|id". A text that is not one is refused (invalid
// arguments); whether its generation is the one read and its id a node of it is the reader's to check.
func ParseHandle(s string) (Handle, error) {
	parts := strings.SplitN(s, "|", 3)
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		return Handle{}, Refuse(InvalidArguments, fmt.Errorf("handle %q is not kind|generation|id", s))
	}
	h := Handle{Kind: HandleKind(parts[0]), Generation: parts[1], ID: parts[2]}
	if !handleKinds[h.Kind] {
		return Handle{}, Refuse(InvalidArguments, fmt.Errorf("handle %q: %q is no handle kind", s, parts[0]))
	}
	return h, nil
}
