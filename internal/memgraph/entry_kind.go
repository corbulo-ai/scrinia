package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// entryKindBits name the call layer's entry flags (CallLayerNodes.Flags) a callable holds as attribute entryKind:
// the program's entry point, an initialiser the runtime calls, a test the runner calls, a callable code outside the
// repository may call; and the kinds the entry rows state (rowEntryBit). The stored flags the questions' entries are (EntryFlags, OwnerEntry).
var entryKindBits = map[string]uint32{"Main": uint32(model.CallableMain), "Init": uint32(model.CallableInit),
	"TestEntry": uint32(model.CallableTest), "Outside": uint32(model.CallableOutside), "HTTPRoute": routeEntryBit,
	"Registered": registeredEntryBit}

// rowEntryFirst is the first bit of the kinds the manifest's entry rows state (rowEntryBit), past registeredEntryBit.
const rowEntryFirst = 10

// statedEntryKinds are the entry kinds an attribute value above already states: a main, an initialiser, a test, an
// exported callable, a route's handler. An entry row of one of them adds nothing.
var statedEntryKinds = map[model.EntryKind]bool{model.EntryMain: true, model.EntryInit: true, model.EntryTest: true,
	model.EntryExported: true, model.EntryHTTPRoute: true}

// rowEntryBit is the entryKind bit of kind k as the manifest's entry rows state it (entryCallables): a catalogue rule
// or a framework's interface names the callable; 0 for a kind stated otherwise (statedEntryKinds). It is held beside
// the other bits: a block hook that code outside the repository may also call is Outside and BlockHook.
func rowEntryBit(k model.EntryKind) uint32 {
	if statedEntryKinds[k] {
		return 0
	}
	return uint32(1) << (rowEntryFirst + uint32(k))
}

// rowEntryBits are every bit rowEntryBit gives.
var rowEntryBits uint32

// routeEntryBit is entryKind HTTPRoute: a callable an HTTP route serves (Graph.routeHandlers), beside the call layer's
// entry flags (a uint8: the bit is past them).
const routeEntryBit = uint32(1) << 8

// registeredEntryBit is entryKind Registered: a callable a library call registers, which code outside the repository
// calls after the call returns (a FamRegistration row into it), and that no HTTP route serves (that is HTTPRoute).
const registeredEntryBit = uint32(1) << 9

func init() {
	for _, k := range model.EntryKindValues() {
		if b := rowEntryBit(k); b != 0 {
			entryKindBits[k.String()] = b
			rowEntryBits |= b
		}
	}
	// a parameter or any node of a callable's range reads it at its owner: an input's entry kind. Every callable
	// carries it: a library callable or dispatch node (no unit of the repository) is no entry of the repository, its
	// set is empty, so "not an entry" holds there and a calls walk reaches library callees
	registerAttrs(&heldAttr{Name: "entryKind", Carriers: kinds(KindCallable), FromOwner: ownedK, Bits: true,
		Vocab: func() map[string]uint32 { return entryKindBits },
		Valid: func(v uint32) bool { return v&^(uint32(EntryFlags)|routeEntryBit|registeredEntryBit|rowEntryBits) == 0 },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if repoCallable(gr, n) {
				f := uint32(gr.cl.Nodes.Flags[n]) & uint32(EntryFlags)
				if gr.routeHandlers[n] {
					f |= routeEntryBit
				} else if gr.registeredFns[n] {
					f |= registeredEntryBit
				}
				if f&registeredEntryBit == 0 { // a registration states it: a worker's workflow, a task, a handler
					for _, k := range gr.entryCallables()[gr.cl.Nodes.Key[n]] {
						f |= rowEntryBit(k)
					}
				}
				if f != 0 {
					visit(f)
				}
			}
		}})
}
