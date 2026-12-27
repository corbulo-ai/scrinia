package rust

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate"

	"github.com/corbulo-ai/scrinia/internal/lang/rust/shapes"
)

// shapeSet is the shapes the index reads: the standard library's crates (by name), decoded once per process, and
// the stub artifact, whose crate versions are decoded on first use (stubCache).
type shapeSet struct {
	std     map[string]*shapeCrate
	digest  string           // the artifacts' digests: a unit's key reads them
	items   map[string]entry // std paths the language itself names (Option, Result, Box, Deref, …) → declaration
	stubArt *shapes.Artifact
}

// langPaths are the std items the translation names by path (facade path as a user writes it): resolved once
// through std's surface to their declaring crate and path.
var langPaths = []string{"option::Option", "option::Option::Some", "option::Option::None", "result::Result",
	"result::Result::Ok", "result::Result::Err", "boxed::Box", "vec::Vec", "string::String", "rc::Rc", "sync::Arc",
	"ops::Range", "ops::RangeInclusive", "ops::RangeFrom", "ops::RangeTo", "ops::RangeToInclusive", "ops::RangeFull",
	"ops::Deref", "ops::DerefMut", "ops::Drop", "ops::Add", "ops::Sub", "ops::Mul", "ops::Div", "ops::Rem", "ops::BitAnd", "ops::BitOr",
	"ops::BitXor", "ops::Shl", "ops::Shr", "ops::Neg", "ops::Not", "ops::AddAssign", "ops::SubAssign", "ops::MulAssign",
	"ops::DivAssign", "ops::RemAssign", "ops::BitAndAssign", "ops::BitOrAssign", "ops::BitXorAssign", "ops::ShlAssign",
	"ops::ShrAssign", "cmp::PartialEq", "cmp::PartialOrd", "convert::From", "fmt::Arguments", "thread::LocalKey",
	"collections::HashMap", "collections::BTreeMap", "collections::HashSet", "collections::BTreeSet",
	"collections::VecDeque", "collections::LinkedList", "collections::BinaryHeap", "ops::Fn", "ops::FnMut", "ops::FnOnce",
	"convert::Into", "default::Default"}

// loadShapes decodes the embedded artifacts.
func loadShapes() (*shapeSet, error) {
	std, err := shapes.Std()
	if err != nil {
		return nil, err
	}
	stubs, err := shapes.Stubs()
	if err != nil {
		return nil, err
	}
	s := &shapeSet{std: map[string]*shapeCrate{}, items: map[string]entry{},
		digest: std.Header.Digest + " " + stubs.Header.Digest, stubArt: stubs}
	for i := range std.Header.Crates {
		c := &std.Header.Crates[i]
		sc, err := decodeShape(std.Record(c))
		if err != nil {
			return nil, fmt.Errorf("std shapes, %s: %w", c.Name, err)
		}
		s.std[c.Name] = sc
	}
	for _, p := range langPaths {
		e, ok := s.stdPath("std", strings.Split(p, "::"))
		if !ok {
			return nil, fmt.Errorf("std shapes: std::%s does not resolve", p)
		}
		s.items[p] = e
	}
	return s, nil
}

// stdPath resolves a path from a std crate's root through the std crates' surfaces: the declaration it names.
func (s *shapeSet) stdPath(crate string, segs []string) (entry, bool) {
	cur := entry{kind: eCrate, crate: crate}
	for i, seg := range segs {
		sc, ok := s.std[cur.crate]
		if !ok {
			return entry{}, false
		}
		es := sc.surface.containers[cur.path][seg]
		var next []entry
		for _, e := range es {
			if i < len(segs)-1 && (e.kind == eMod || e.kind == eEnum || e.kind == eCrate) || i == len(segs)-1 {
				next = append(next, e)
			}
		}
		e, ok := pick(next)
		if !ok {
			return entry{}, false
		}
		cur = e
	}
	return cur, true
}

// item is the declaration of a std path the language names (one of langPaths); false without the shapes.
func (x *bx) item(p string) (entry, bool) {
	if x.us == nil {
		return entry{}, false
	}
	e, ok := x.us.set.items[p]
	return e, ok
}

// langTrait is the identity of a std trait the language names (ops::Deref, …); zero without the shapes.
func (x *bx) langTrait(p string) traitID {
	e, ok := x.item(p)
	if !ok {
		return traitID{}
	}
	return traitID{e.crate, e.path}
}

// isItem reports whether a type's symbol is the std item the language names by p.
func (x *bx) isItem(s *translate.SymSpec, p string) bool {
	e, ok := x.item(p)
	return ok && s != nil && s.Pkg == e.crate && s.Name == e.path
}

// itemType is the type of a std item the language names (Vec, String, Range, …), nil without the shapes.
func (x *bx) itemType(p string) *rt {
	e, ok := x.item(p)
	if !ok {
		return nil
	}
	return entryT(e)
}
