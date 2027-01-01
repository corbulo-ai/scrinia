package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// A method that a library or the language calls has callers that no call in the repository is: nobody is to read "no callers" of it as "nobody
// calls it". There are three ways in. The class is derived from a library's (DeclLibraryCalls), the language calls the method by its name
// (DeclLanguageCalls): both are stated on its declaration by the language's front end. And an object of its class is handed to a library.

// noteCalledUnseen notes of callable n what its declaration's flags state of such callers.
func (gr *Graph) noteCalledUnseen(n uint32, fl model.DeclFlags) {
	if fl &= model.DeclLibraryCalls | model.DeclLanguageCalls | model.DeclUnimportedExport; fl == 0 {
		return
	}
	if gr.calledUnseen == nil {
		gr.calledUnseen = map[uint32]model.DeclFlags{}
	}
	gr.calledUnseen[n] = fl
}

// libraryCalls is how a library or the language calls callable c, where its declaration states that one does.
func (gr *Graph) libraryCalls(c uint32) (way string, ok bool) {
	switch fl := gr.calledUnseen[c]; {
	case fl&model.DeclLibraryCalls != 0:
		return "its class is derived from a library's, which calls it", true
	case fl&model.DeclLanguageCalls != 0:
		return "the language calls it by its name", true
	}
	return "", false
}

// onlyImporters reports whether all callers of callable c in the repository are named, and another can only be code that loads its file from
// outside: the file exports it, and no file of the repository imports that (DeclUnimportedExport). The list of callers says so, and whether
// it is reached is not known. What is worked out of the program takes it as it is: its callers are all there, and what stands in front of a
// route is not open for somebody who might load the file.
func (gr *Graph) onlyImporters(c uint32) bool {
	return gr.calledUnseen[c] == model.DeclUnimportedExport && !gr.callerSetOpen(c)
}

// holdLoaded marks what code that loads a file from outside may reach (openReach), once the declarations are read that say which files those
// are: the reach record is held before. Only whether an entry reaches a callable (entryReached) is undecided for it: whoever loads a file is
// no test, and what is asked of the program's own code has it as before.
func (gr *Graph) holdLoaded() {
	gr.openLoaded = openReach(gr, gr.reach, ^uint8(0), true)
}

// entryClosed reports a callable no entry reaches, with nothing unseen reaching it either, nor code that loads a file from outside.
func (gr *Graph) entryClosed(c uint32) bool {
	return gr.reachClosed(c) && (int(c) >= len(gr.openLoaded) || !gr.openLoaded[c])
}

func init() {
	// onlyImporters (yes): a callable another caller of which can only be code that loads its file from outside; no other carries it, as every
	// answer that lists functions holds what each of them carries
	registerAttrs(&heldAttr{Name: "onlyImporters", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid,
		Has: func(gr *Graph, n uint32) bool { return gr.Kinds[n] == KindCallable && gr.onlyImporters(n) },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] == KindCallable && gr.onlyImporters(n) {
				visit(yesNoOf(true))
			}
		}})
}
