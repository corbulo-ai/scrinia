package typescript

import (
	"maps"
	"strings"
)

// Narrowed library declarations (the declarations the repository's imports bind and the declarations
// their signatures name). A library file — a held dependency's, or third-party code of the checkout — is declared
// only as far as what imports it needs of it. Needs are per file, as a module's names are:
//
//   - what a file needs is what its importers bind from it: the names a named import or re-export selects; for a
//     default or namespace binding, a require or an import of the whole module, the names the importer selects from
//     the value (a repository importer: every identifier of its file; a library importer: every identifier its kept
//     pieces hold); a name a file needs and does not declare is needed of the modules it re-exports whole
//     (export * from, a bare require it re-exports);
//   - a kept piece's identifiers are needed of its own file when the file declares them (a declaration, an import
//     binding — which carries the need on to the imported module through the narrowed file's import), else of the
//     global scope;
//   - the global scope is what a declaration file without imports or exports declares, a declare global block and an
//     ambient module's body (declare module 'x'): their pieces are kept by every identifier of the repository's own
//     files and by the identifiers kept pieces name and no file declares.
//
// A piece needed is kept; everything else of the file is overwritten by spaces before the file is parsed, so it is
// never bound, declared or stored, and an import only dropped pieces used is never resolved: the library files planned
// are those kept pieces reach. lang.Libraries.Whole keeps every piece (the comparison run); function bodies are
// blanked either way.

// needScope is one scope's needs: a library file's module scope, or the global scope.
type needScope struct {
	need     map[string]bool        // names needed of the scope
	byName   map[string][]*libPiece // the pieces waiting for a name
	declares map[string]bool        // every name a piece of the scope declares, kept or not
	// all: every name the repository's files hold (libNeeds.selects) is needed too, but for those in except (names a
	// module re-exporting this one whole declares itself). Said once, not name by name: the repository's identifiers
	// times the library files its code can reach were most of the plan's time and memory on Mattermost
	// (565 libraries), for a few names each file declares.
	all    bool
	except map[string]bool
}

// needs reports whether name is needed of the scope, selects being the names the repository's files hold.
func (sc *needScope) needs(name string, selects map[string]bool) bool {
	return sc.need[name] || sc.all && selects[name] && !sc.except[name]
}

func newNeedScope() *needScope {
	return &needScope{need: map[string]bool{}, byName: map[string][]*libPiece{}, declares: map[string]bool{}}
}

// needed is one name to settle: needed of file's scope (file < 0: the global scope).
type needed struct {
	file int
	name string
}

// libNeeds are the needs of the run's library files and the pieces kept for them.
type libNeeds struct {
	whole  bool
	seeded bool // the global scope holds the repository's own identifiers (plan.seedNeeds, on the first library file)
	global *needScope
	files  map[int]*needScope
	// stars are per file the modules it re-exports whole: a name needed of it that it does not declare is needed of
	// each of them.
	stars map[int][]int
	// starred are per file the export * from pieces naming it, of the files re-exporting it whole; provides are the
	// files a kept named piece of which a need reached (a file that provides keeps the pieces re-exporting it).
	starred  map[int][]*libPiece
	provides map[int]bool
	// selects are the names the repository's own files hold: a member it may select (of a class, an interface or a
	// namespace a kept piece declares) is kept when one names it.
	selects map[string]bool
	// wholeIdents are the (repository file, library file) pairs of which every identifier of the repository file was
	// wanted (wantIdents): wanting a name of a file a second time changes nothing (wantExport), so each is wanted once,
	// not once per importing fact and configuration (on cal.com, 80% of a 4.8-minute plan was the same names wanted
	// again).
	wholeIdents map[[2]int]bool
	queue       []needed
	parent      map[*libPiece]*libPiece // a clause's specifier → its clause; a namespace's statement → the namespace
	pieces      map[int][]*libPiece     // per library file, its top-level pieces
	dirty       map[int]bool            // the library files whose kept pieces grew since they were last narrowed
	// wants counts the names importers asked of library files (wantExport calls): the needs' work, linear in the
	// library files and the names asked of each, not in the configurations resolving them (TestLibraryNeedsGrowth).
	wants int64
	// selectsAsked counts the names looked at where every name of selects is needed: those the file declares, whatever
	// the repository holds (TestLibraryNeedsOfUndeclaredNames).
	selectsAsked int64
}

func newLibNeeds(whole bool) *libNeeds {
	return &libNeeds{whole: whole, global: newNeedScope(), files: map[int]*needScope{}, stars: map[int][]int{}, selects: map[string]bool{},
		wholeIdents: map[[2]int]bool{}, starred: map[int][]*libPiece{}, provides: map[int]bool{},
		parent: map[*libPiece]*libPiece{}, pieces: map[int][]*libPiece{}, dirty: map[int]bool{}}
}

// scope is the scope of file f (f < 0: the global scope).
func (n *libNeeds) scope(f int) *needScope {
	if f < 0 {
		return n.global
	}
	sc := n.files[f]
	if sc == nil {
		sc = newNeedScope()
		n.files[f] = sc
	}
	return sc
}

// wantGlobal makes name needed of the global scope.
func (n *libNeeds) wantGlobal(name string) { n.want(-1, name) }

// want makes name needed of file f's scope (the global scope for f < 0).
func (n *libNeeds) want(f int, name string) {
	sc := n.scope(f)
	if sc.need[name] {
		return
	}
	sc.need[name] = true
	n.queue = append(n.queue, needed{f, name})
}

// wantExport makes name needed of library file f by an importer: of f when f declares it, else of the modules f
// re-exports whole.
func (n *libNeeds) wantExport(f int, name string) {
	n.wants++
	sc := n.scope(f)
	if sc.needs(name, n.selects) {
		return
	}
	n.want(f, name)
	if !sc.declares[name] {
		for _, t := range n.stars[f] {
			n.wantExport(t, name)
		}
	}
}

// wantSelects makes every name the repository's files hold (selects) needed of library file t by an importer, as a
// wantExport of each would: selects is complete before the first library file is read (plan.seedNeeds).
func (n *libNeeds) wantSelects(t int) { n.wantSelectsBut(t, nil) }

// wantSelectsBut is wantSelects without the names in except. What t does not declare is needed of the modules it
// re-exports whole. A second call changes something only when it leaves out fewer names, so a cycle of re-exports ends.
func (n *libNeeds) wantSelectsBut(t int, except map[string]bool) {
	sc := n.scope(t)
	if sc.all {
		both := map[string]bool{}
		for x := range sc.except {
			if except[x] {
				both[x] = true
			}
		}
		if len(both) == len(sc.except) {
			return
		}
		except = both
	}
	sc.all, sc.except = true, except
	for name := range sc.byName { // the names pieces wait for: any other one keeps nothing
		n.selectsAsked++
		if n.selects[name] && !except[name] {
			n.want(t, name)
		}
	}
	for _, u := range n.stars[t] {
		n.wantSelectsBut(u, n.undeclared(sc))
	}
}

// undeclared is what a module that the file of sc re-exports whole is not asked for when every name of selects is
// needed of sc: the names left out of sc and those its file declares.
func (n *libNeeds) undeclared(sc *needScope) map[string]bool {
	out := maps.Clone(sc.except)
	if out == nil {
		out = map[string]bool{}
	}
	for name := range sc.declares {
		if n.selects[name] {
			out[name] = true
		}
	}
	return out
}

// wantIdents makes ids, every identifier of repository file f, needed of library file t by an importer (wantExport),
// once per pair: a repository file's identifiers do not change. ids is called only for a pair not wanted yet; its
// error is returned and the pair stays unwanted.
func (n *libNeeds) wantIdents(f, t int, ids func(int) ([]string, error)) error {
	k := [2]int{f, t}
	if n.wholeIdents[k] {
		return nil
	}
	xs, err := ids(f)
	if err != nil {
		return err
	}
	n.wholeIdents[k] = true
	for _, x := range xs {
		n.wantExport(t, x)
	}
	return nil
}

// wantLocal makes an identifier a kept piece of file f holds needed: of f when f declares it, else of the global
// scope.
func (n *libNeeds) wantLocal(f int, name string) {
	if n.scope(f).declares[name] {
		n.want(f, name)
		return
	}
	n.wantGlobal(name)
}

// starPiece records that piece sp, an export * from of its file, names library file t: the names needed of its file
// and not declared there are needed of t (star), and sp is kept once t provides one.
func (n *libNeeds) starPiece(sp *libPiece, t int) {
	for _, x := range n.starred[t] {
		if x == sp {
			return
		}
	}
	n.starred[t] = append(n.starred[t], sp)
	n.star(sp.file, t)
	if n.provides[t] {
		n.keep(sp)
	}
}

// provide records that library file f holds a kept piece a need reached: the export * from pieces naming it are kept.
func (n *libNeeds) provide(f int) {
	if n.provides[f] {
		return
	}
	n.provides[f] = true
	for _, sp := range n.starred[f] {
		n.keep(sp)
	}
}

// star records that library file f re-exports library file t whole: every name needed of f that f does not declare,
// now and later, is needed of t.
func (n *libNeeds) star(f, t int) {
	for _, x := range n.stars[f] {
		if x == t {
			return
		}
	}
	n.stars[f] = append(n.stars[f], t)
	sc := n.scope(f)
	for name := range sc.need {
		if !sc.declares[name] {
			n.wantExport(t, name)
		}
	}
	if sc.all {
		n.wantSelectsBut(t, n.undeclared(sc))
	}
}

// keptIdents are the identifiers the kept pieces of library file f hold that name no other module's export: what f
// may select from a module value it imports whole.
func (n *libNeeds) keptIdents(f int) []string {
	var out []string
	var walk func(ps []*libPiece)
	walk = func(ps []*libPiece) {
		for _, p := range ps {
			if !p.kept {
				continue
			}
			if !p.remote {
				out = append(out, p.idents...)
			}
			walk(p.parts)
			walk(p.members)
		}
	}
	walk(n.pieces[f])
	return out
}

// add indexes library file f's pieces and keeps those already needed.
func (n *libNeeds) add(f int, pieces []*libPiece) {
	n.pieces[f] = pieces
	n.declare(pieces)
	n.index(pieces, nil)
	n.settle()
}

// declare registers the names the pieces declare in their scopes, at every depth.
func (n *libNeeds) declare(pieces []*libPiece) {
	for _, p := range pieces {
		sc := n.scopeOf(p)
		for _, name := range p.names {
			sc.declares[name] = true
		}
		n.declare(p.parts)
	}
}

// scopeOf is the scope piece p declares in.
func (n *libNeeds) scopeOf(p *libPiece) *needScope {
	if p.global {
		return n.global
	}
	return n.scope(p.file)
}

// index registers pieces under parent: an always-kept piece (every piece of a run declaring whole) is kept, a piece
// declaring a needed name is kept, any other waits for its names; the statements of a namespace and the specifiers of
// a clause are indexed with it.
func (n *libNeeds) index(pieces []*libPiece, parent *libPiece) {
	for _, p := range pieces {
		if parent != nil {
			n.parent[p] = parent
		}
		if p.clause {
			n.index(p.parts, p)
			continue
		}
		sc := n.scopeOf(p)
		keep := n.whole || p.always
		for _, name := range p.names {
			keep = keep || sc.needs(name, n.selects)
		}
		if keep {
			n.keep(p)
		} else {
			for _, name := range p.names {
				sc.byName[name] = append(sc.byName[name], p)
			}
		}
		n.index(p.parts, p)
	}
}

// keep keeps piece p and what holds it (its clause, its namespace): its file is to be narrowed again and its
// identifiers are needed.
func (n *libNeeds) keep(p *libPiece) {
	if p.kept {
		return
	}
	p.kept = true
	n.dirty[p.file] = true
	if (!p.always || p.reexport) && len(p.parts) == 0 { // a namespace provides through its statements kept
		n.provide(p.file)
	}
	if c := n.parent[p]; c != nil {
		if c.clause {
			c.kept = true
		} else {
			n.keep(c)
		}
	}
	for _, m := range p.members {
		if n.whole || m.always || n.selected(m.names) {
			n.keep(m)
		}
	}
	if p.selectable { // a namespace: the statements the repository may select from it are kept with it
		for _, s := range p.parts {
			if n.selected(s.names) {
				n.keep(s)
			}
		}
	}
	if p.remote {
		return // its identifiers name the imported module's exports: the narrowed file's import carries them there
	}
	for _, id := range p.idents {
		if p.global {
			n.wantGlobal(id)
		} else {
			n.wantLocal(p.file, id)
		}
	}
}

// selected reports whether the repository's files hold one of names (a member they may select), or one is a member
// the language selects without naming it (memberAlways).
func (n *libNeeds) selected(names []string) bool {
	for _, name := range names {
		if n.selects[name] || memberAlways[name] {
			return true
		}
	}
	return false
}

// memberAlways are the members the language selects without the code naming them: awaiting a value reads its then,
// iterating it its next, return and throw, a conversion its valueOf, toString and toJSON.
var memberAlways = map[string]bool{"then": true, "next": true, "return": true, "throw": true, "valueOf": true,
	"toString": true, "toJSON": true}

// settle keeps every piece waiting for a needed name, until no name is left.
func (n *libNeeds) settle() {
	for len(n.queue) > 0 {
		q := n.queue[len(n.queue)-1]
		n.queue = n.queue[:len(n.queue)-1]
		sc := n.scope(q.file)
		ps := sc.byName[q.name]
		delete(sc.byName, q.name)
		for _, p := range ps {
			n.keep(p)
		}
	}
}

// release drops what only the closure reads, once it is settled: the scopes, the waiting pieces and every piece's
// identifiers. The pieces stay, with what was kept.
func (n *libNeeds) release() {
	n.global, n.files, n.stars, n.selects, n.parent = newNeedScope(), map[int]*needScope{}, map[int][]int{}, map[string]bool{}, map[*libPiece]*libPiece{}
	n.starred, n.provides = map[int][]*libPiece{}, map[int]bool{}
	n.wholeIdents = map[[2]int]bool{}
	var drop func(ps []*libPiece)
	drop = func(ps []*libPiece) {
		for _, p := range ps {
			p.idents = nil
			drop(p.parts)
		}
	}
	for _, ps := range n.pieces {
		drop(ps)
	}
}

// takeDirty returns the library files whose kept pieces grew since the last call, in order.
func (n *libNeeds) takeDirty() []int {
	set := map[int]bool{}
	for f := range n.dirty {
		set[f] = true
	}
	n.dirty = map[int]bool{}
	return sortedInts(set)
}

// wordStart are the ASCII bytes an identifier starts with, wordDigits those it also continues with; a byte of a
// multi-byte character is part of a word.
const (
	wordStart  = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_$"
	wordDigits = "0123456789"
)

// identifiers calls want for every identifier-shaped word of content: a letter, "_" or "$", then letters, digits,
// "_" and "$". Comments and string literals are read too: a member a string names (obj["name"]) is a name the file
// selects, and telling a comment from a regular expression needs the parse the names are gathered before.
func identifiers(content []byte, want func(string)) {
	start := -1
	for i := 0; i <= len(content); i++ {
		var c byte
		if i < len(content) {
			c = content[i]
		}
		word := i < len(content) && (c&0x80 != 0 || strings.IndexByte(wordStart, c) >= 0 || (start >= 0 && strings.IndexByte(wordDigits, c) >= 0))
		switch {
		case word && start < 0:
			start = i
		case !word && start >= 0:
			want(string(content[start:i]))
			start = -1
		}
	}
}
