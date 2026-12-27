package cfamily

import (
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// duplicates are the functions with external linkage several files define, by USR, each with those files in order:
// separate programs of one repository (an examples directory, a tools directory), each linked on its own.
func duplicates(decls []*Decl) map[string][]string {
	files := map[string][]string{}
	for _, d := range decls {
		if d.Decl == "Function" && d.Body != nil && !d.Self.Internal && !slices.Contains(files[d.Self.USR], d.File) {
			files[d.Self.USR] = append(files[d.Self.USR], d.File)
		}
	}
	out := map[string][]string{}
	for u, fs := range files {
		if len(fs) > 1 {
			sort.Strings(fs)
			out[u] = fs
		}
	}
	return out
}

// internalVars are the qualified names of the variables with internal linkage (static at file scope, in an anonymous
// namespace) that several translation units each declare: a.c's and b.c's static int n are two variables,
// named with their unit (GlobalName). A name one unit alone declares keeps its name.
func internalVars(decls []*Decl, unitOf map[*Decl]string) map[string]bool {
	units := map[string]map[string]bool{}
	for _, d := range decls {
		if d.Decl != "Var" || !d.Self.Internal || d.StaticLocal {
			continue
		}
		if units[d.Self.Q] == nil {
			units[d.Self.Q] = map[string]bool{}
		}
		units[d.Self.Q][unitOf[d]] = true
	}
	out := map[string]bool{}
	for q, us := range units {
		if len(us) > 1 {
			out[q] = true
		}
	}
	return out
}

// Ambiguous reports a function with external linkage that several files define (the programs a repository holds,
// one main each) and the file being translated does not: which one a call reaches depends on the program built.
func (c *Ctx) Ambiguous(r *Ref) bool {
	fs := c.dups[r.USR]
	return len(fs) > 0 && r.Owner == "" && !slices.Contains(fs, c.self)
}

// Undeclared reports a call of a function the unit never declares (C's implicit declaration, which clang writes
// as a function returning int) that no file of the program defines: its declaration is in a header the unit did
// not read, so what is called is not known. One the program does define is that function: C links a call by name.
func (c *Ctx) Undeclared(r *Ref) bool {
	return r.Implicit && r.Kind == "Function" && r.Owner == "" && !r.Builtin && !c.defined[r.USR]
}

// EmitMemory is what one emit of a translation unit holds, as a scheduling estimate (front.EmitMemory): 512 MiB. An
// emit holds two things in turn. First the clang process running the emitter: measured peaks over 128 sampled
// units of four repositories are 78-94 MB (zlib), 79-484 MB (yaml-cpp with its googletest), 192-431 MB
// (nlohmann_json), 81-274 MB (abseil). Then, the process gone, its output while it is decoded (program.Decode): the
// bytes and their decoded form, measured at 1.5-1.7 bytes of heap per byte of output, together 79 MB for the
// largest output of yaml-cpp's units (29 MB). The estimate is the first, the larger of the two. The bytes are
// released when decoded; the decoded form is held until the files before it in path order are added, and what is
// kept of it, the declarations no earlier file gave, is charged from then on by its shape (program.Held), in place
// of the estimate (front's emit).
func (*Language) EmitMemory() int64 { return 512 << 20 }

// TagNames is true: a C tag is in a name space of its own, and a C++ class may share its name with a function or
// variable of its scope (front.TagNames).
func (*Language) TagNames() bool { return true }

// DefinedIn names the definition in file f of a function several files define.
func DefinedIn(q, f string) string { return q + "@" + f }

// UnreadFile is the record of a file no compiled translation unit read (a header nothing includes, or whose
// includers all failed): none of its declarations is known, so every layer is open there (front.Unread).
func (l *Language) UnreadFile(path string) ctree.FileOpaque {
	return ctree.FileOpaque{Row: RowUnread, Reason: model.ReasonNotBuilt,
		Open: model.LayerDecl | model.LayerControl | model.LayerValue | model.LayerCall}
}
