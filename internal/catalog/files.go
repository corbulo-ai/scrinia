package catalog

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// SegmentKind is what a directory segment of a file route convention spells.
type SegmentKind uint8

// Segment kinds.
const (
	SegmentInvalid          SegmentKind = iota
	SegmentDrop                         // no route segment (a group or a slot of the layout)
	SegmentParam                        // one path parameter, named by the text inside the delimiters
	SegmentCatchAll                     // every remaining segment, one or more
	SegmentOptionalCatchAll             // every remaining segment, zero or more
)

// SegmentForm is one spelling of a directory segment: the text between Open and Close (Close "" reads to the end).
type SegmentForm struct {
	Open, Close string
	Kind        SegmentKind
}

// FileExport is an export of a route file that is an entry, with the request method it serves.
type FileExport struct {
	Name   string // the export name ("default" for the default export)
	Method model.RequestMethod
}

// FileRule is a rule keyed by a file path convention (basis Convention; a kind-2 recogniser, never hunted): in a project whose manifest depends on
// Requires, a file below one of Roots with one of Exts whose stem is in Stems (every stem when Stems is empty) is a
// route module; each of its exports named in Exports is an entry of kind Entry for the route its path spells.
type FileRule struct {
	Requires string   // the module identity the project must depend on
	Roots    []string // project-relative directories the convention reads, most specific first
	// Prefix is the route path the root itself spells, with its leading slash ("/api" for pages/api); "" for /.
	Prefix   string
	Stems    []string // file stems that are routes (their directory is the route); empty: every stem is a segment
	Index    string   // the stem meaning the directory itself, when Stems is empty
	Private  string   // a segment or stem prefix that is never routed
	Exts     []string // file extensions, with the dot
	Exports  []FileExport
	Entry    model.EntryKind
	Segments []SegmentForm // checked in order; a segment matching none is literal
	Source   string
	rule     uint32
	pkg      *Package
	digest   model.KeyHash
}

func (f *FileRule) validate() error {
	var errs []error
	if f.Requires == "" || len(f.Roots) == 0 || len(f.Exts) == 0 || len(f.Exports) == 0 {
		errs = append(errs, errors.New("a file rule names the dependency, roots, extensions and exports it reads"))
	}
	if f.Entry == model.EntryInvalid || f.Source == "" {
		errs = append(errs, errors.New("a file rule names its entry kind and source"))
	}
	if len(f.Stems) == 0 && f.Index == "" {
		errs = append(errs, errors.New("a file rule whose every stem is a segment names the stem meaning its directory (Index)"))
	}
	for i, s := range f.Segments {
		if s.Open == "" || s.Kind == SegmentInvalid || s.Kind > SegmentOptionalCatchAll {
			errs = append(errs, fmt.Errorf("segment form %d names its opening text and a defined kind", i))
		}
	}
	for i, x := range f.Exports {
		if x.Name == "" || x.Method == model.MethodInvalid {
			errs = append(errs, fmt.Errorf("export %d names its export and request method", i))
		}
	}
	return errors.Join(errs...)
}

// RuleRef is the file rule's reference.
func (f *FileRule) RuleRef() model.RuleRef { return model.RuleRef{Framework: f.pkg.ID, Rule: f.rule} }

// FileConvention is a file rule whose Source is the rule's definition.
func FileConvention(r FileRule) FileRule {
	r.Source = Here()
	return r
}

// Route returns the route a project-relative file path spells under the rule (":name" a parameter, "*name" a
// catch-all, "*name?" an optional catch-all); ok is false when the rule does not cover the file.
func (f *FileRule) Route(rel string) (route string, ok bool) {
	ext := path.Ext(rel)
	if !contains(f.Exts, ext) {
		return "", false
	}
	for _, root := range f.Roots {
		rest, found := strings.CutPrefix(rel, root+"/")
		if !found {
			continue
		}
		dir, stem := path.Dir(rest), strings.TrimSuffix(path.Base(rest), ext)
		var segs []string
		if dir != "." {
			segs = strings.Split(dir, "/")
		}
		switch {
		case len(f.Stems) > 0 && !contains(f.Stems, stem):
			return "", false
		case len(f.Stems) == 0 && stem != f.Index:
			segs = append(segs, stem)
		}
		var out []string
		for _, s := range segs {
			if f.Private != "" && strings.HasPrefix(s, f.Private) {
				return "", false
			}
			if r, keep := f.segment(s); keep {
				out = append(out, r)
			}
		}
		if len(out) == 0 && f.Prefix != "" {
			return f.Prefix, true
		}
		return f.Prefix + "/" + strings.Join(out, "/"), true
	}
	return "", false
}

// segment is the route text of one directory segment; keep is false for a dropped one.
func (f *FileRule) segment(s string) (text string, keep bool) {
	for _, form := range f.Segments {
		inner, found := strings.CutPrefix(s, form.Open)
		if !found {
			continue
		}
		if form.Close != "" {
			if inner, found = strings.CutSuffix(inner, form.Close); !found {
				continue
			}
		}
		switch form.Kind {
		case SegmentDrop:
			return "", false
		case SegmentParam:
			return ":" + inner, true
		case SegmentCatchAll:
			return "*" + inner, true
		case SegmentOptionalCatchAll:
			return "*" + inner + "?", true
		case SegmentInvalid:
		}
	}
	return s, true
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// Files returns the file path convention rules.
func (c *Catalog) Files() []*FileRule { return c.files }

// FileRoute is one route a file of a project spells under a file rule: the rule and the route's path.
type FileRoute struct {
	Rule *FileRule
	Path string
}

// UnitFileRoutes are, per build unit (in the publication's order), its files' routes by a file rule's path
// convention (Next.js's app/**/route.ts): file ordinal → the routes it spells, computed once per publication from
// the files' paths and their projects' requirements. Link opens the caller sets of the callables a routed file
// exports under a rule's export names, and derive across makes them entries; both read this one table.
type UnitFileRoutes = []map[uint32][]FileRoute

// Export is the method the rule's route serves for an export of the file named name; ok false when the rule names
// no such export (a helper a route file exports is no route).
func (f *FileRule) Export(name string) (model.RequestMethod, bool) {
	for _, x := range f.Exports {
		if x.Name == name {
			return x.Method, true
		}
	}
	return model.MethodInvalid, false
}
