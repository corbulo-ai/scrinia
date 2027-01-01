package java

import (
	"crypto/sha256"
	"encoding/binary"
	"hash"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
)

// EmitInputs are the tree kinds and the release javac is run with (javaemit.Batch): part of each file's emit record
// key (front.Dependent), and which libraries javac has on its class path.
func (l *Language) EmitInputs() []byte {
	_, libs := l.classPath()
	return append([]byte("release "+Release+"\n"+strings.Join(l.t.kinds, ",")+"\n"), libs...)
}

// EmitDeps is what a file's javac document reads of the rest of the unit (front.Dependent): javac reads the source
// path for the declarations a file names, so a file's document depends on its own text, the unit's layout and class
// names, and the declarations of the classes it names and their supertypes.
func (l *Language) EmitDeps(dir string, unit []string) (front.EmitDeps, error) {
	lay, err := layoutOf(dir, unit)
	if err != nil {
		return nil, err
	}
	e := &emitDeps{lay: lay, files: map[string][]string{}, env: map[int][]byte{}}
	// every top-level class the unit's files declare or are named for, with its files: a class added, removed or
	// moved changes what a name resolves to in any file (an on-demand import, a class of the same package), so the
	// whole set is in every file's environment
	h := sha256.New()
	for _, f := range unit {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		pkg := packageOf(b)
		names := topLevelTypes(b)
		if n := strings.TrimSuffix(path.Base(f), ".java"); n != "package-info" && n != "module-info" {
			names = append(names, n)
		}
		slices.Sort(names)
		names = slices.Compact(names)
		for _, n := range names {
			q := n
			if pkg != "" {
				q = pkg + "." + n
			}
			e.files[q] = append(e.files[q], f)
			writeStr(h, f)
			writeStr(h, q)
		}
	}
	classes := h.Sum(nil)
	for k := range lay.sourcePath {
		ph := sha256.New()
		ph.Write(classes)
		for _, p := range lay.sourcePath[k] {
			writeStr(ph, "source path "+p)
		}
		for _, p := range lay.context[k] {
			writeStr(ph, "context "+p)
		}
		decl := make([]string, 0, len(lay.declared[k]))
		for c := range lay.declared[k] {
			decl = append(decl, c)
		}
		sort.Strings(decl)
		for _, c := range decl {
			writeStr(ph, "declared "+c+" at "+lay.declared[k][c])
		}
		e.env[k] = ph.Sum(nil)
	}
	return e, nil
}

// emitDeps is one unit's emit dependencies.
type emitDeps struct {
	lay   *layout
	files map[string][]string // the files declaring each top-level class, by qualified name
	env   map[int][]byte      // each program's environment
}

// Env is file p's program's environment: its source path, context files and classes declared in several places,
// and every class the unit declares.
func (e *emitDeps) Env(p string) []byte { return e.env[e.lay.program[p]] }

// Read is what document b of file p states (front.EmitInterface): the digest of its declarations as a reader reads
// them (declDigest), the files of the classes it names (a reference javac resolved into the unit's source), the files
// of its classes' supertypes, and whether a class of it has members an annotation processor generates (Lombok's:
// javac runs none, and every file is emitted again when such a file is). A document that cannot be read states
// nothing it read: it depends on every file, and its digest is its bytes'.
func (e *emitDeps) Read(p string, b []byte) (front.EmitInterface, error) {
	d, err := decode(b)
	if err != nil || d.File == nil {
		all := make([]string, 0, len(e.lay.program))
		for f := range e.lay.program {
			if f != p {
				all = append(all, f)
			}
		}
		sort.Strings(all)
		return front.EmitInterface{Digest: sha256.Sum256(b), Reads: all}, nil
	}
	if d.Rejected {
		return front.EmitInterface{}, nil
	}
	var out front.EmitInterface
	reads := map[string]bool{}
	for _, r := range d.Refs {
		if r.Origin == "source" && r.Bin != "" {
			for _, f := range e.filesOf(r) {
				reads[f] = true
			}
		}
	}
	supers := map[string]bool{}
	var walk func(c *Class)
	walk = func(c *Class) {
		if d.generates(c.Anns) {
			out.Whole = true
		}
		for _, t := range append([]int{c.Super}, c.Ifaces...) {
			if bin := d.unitClass(t); bin != "" {
				for _, f := range e.filesOfBin(bin, d) {
					supers[f] = true
				}
			}
		}
		for _, m := range c.Members {
			if m.M == "field" && d.generates(m.Anns) {
				out.Whole = true
			}
			if m.M == "class" && m.Class != nil {
				walk(m.Class)
			}
		}
	}
	for _, c := range d.File.Classes {
		walk(c)
	}
	delete(reads, p)
	delete(supers, p)
	for f := range reads {
		out.Reads = append(out.Reads, f)
	}
	for f := range supers {
		out.Supers = append(out.Supers, f)
	}
	sort.Strings(out.Reads)
	sort.Strings(out.Supers)
	out.Digest = declDigest(d)
	return out, nil
}

// filesOf are the files declaring the top-level class of class reference r (its package and binary name).
func (e *emitDeps) filesOf(r *Ref) []string {
	bin := r.Bin
	if r.Pkg != "" {
		bin = strings.TrimPrefix(bin, r.Pkg+".")
	}
	top, _, _ := strings.Cut(bin, "$")
	if r.Pkg != "" {
		top = r.Pkg + "." + top
	}
	return e.files[top]
}

// filesOfBin is filesOf for a class known by its binary name alone, its package the reference's that names it.
func (e *emitDeps) filesOfBin(bin string, d *doc) []string {
	for _, r := range d.Refs {
		if r.Bin == bin {
			return e.filesOf(r)
		}
	}
	return nil
}

func writeStr(h hash.Hash, s string) {
	h.Write(binary.AppendUvarint(nil, uint64(len(s))))
	h.Write([]byte(s))
}
