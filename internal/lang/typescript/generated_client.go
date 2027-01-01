package typescript

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/lang/prismaschema"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Clients of a database that a tool writes from a schema file as the program is built (`prisma generate`). No checkout has them, and every call of
// the database goes through one. Its declarations are written here from the same file, to where the tool puts them: a package of a node_modules
// tree, or the directory that the schema names.

const (
	clientPackage = ".prisma/client" // what the tool writes, and the catalogue's rules name
	clientEntry   = "@prisma/client" // what programs import: it gives all of clientPackage
)

func isSchema(base string) bool { return strings.HasSuffix(base, prismaschema.Ext) }

// ReadsAlong reports a schema file, which is another reader's (lang.ReadsAlong).
func (*Language) ReadsAlong(p string) bool { return isSchema(path.Base(p)) && !inNodeModules(p) }

// writeClients adds the client of each schema of the checkout as a library package, but for those that are there.
func (x *libraries) writeClients(m *manifests) {
	heads := map[string][]string{} // the directory of the file with the generator → the schema's files
	var dirs []string
	for _, p := range m.schemas {
		if text := string(m.content[p]); strings.Contains(text, "generator ") || strings.Contains(text, "datasource ") {
			if heads[dirOf(p)] == nil {
				dirs = append(dirs, dirOf(p))
			}
			heads[dirOf(p)] = append(heads[dirOf(p)], p)
		}
	}
	for _, p := range m.schemas { // the others belong to the nearest above them
		for d := dirOf(p); ; d = dirOf(d) {
			if files := heads[d]; files != nil {
				if !contains(files, p) {
					heads[d] = append(files, p)
				}
				break
			}
			if d == "." {
				break
			}
		}
	}
	for _, d := range dirs {
		var texts []string
		for _, p := range heads[d] {
			texts = append(texts, string(m.content[p]))
		}
		s := prismaschema.Read(texts...)
		if len(s.Models) == 0 {
			continue
		}
		x.schemas = append(x.schemas, s)
		whole := []byte("export * from '" + clientPackage + "';\n")
		if s.Output != "" {
			if at := path.Clean(path.Join(d, s.Output)); !strings.HasPrefix(at, "..") && !x.taken(m, at) {
				x.write(m, at, at, map[string][]byte{"index.d.ts": whole, "client.d.ts": whole})
			}
		}
		owner := d // the package whose schema it is, and the checkout's root for the packages beside it
		for owner != "." && m.pkgs[join(owner, "package.json")] == nil {
			owner = dirOf(owner)
		}
		holder, file, _ := strings.Cut(clientPackage, "/")
		for _, in := range []string{owner, "."} {
			if m.links[in][holder] == "" {
				dir := join(in, "node_modules/"+holder)
				x.write(m, dir, clientPackage, map[string][]byte{file + "/index.d.ts": []byte(s.Declarations())})
				if x.client == "" {
					x.client = join(dir, file+"/index.d.ts")
				}
				m.link(in, holder, dir)
			}
			if m.links[in][clientEntry] == "" {
				dir := join(in, "node_modules/"+clientEntry)
				x.write(m, dir, clientEntry, map[string][]byte{"index.d.ts": whole})
				m.link(in, clientEntry, dir)
			}
		}
	}
}

// taken reports whether the checkout has source files in directory d: somebody has committed what the tool wrote.
func (x *libraries) taken(m *manifests, d string) bool {
	for p := range m.sources {
		if strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}

// write adds a library package of name in directory dir, with files that a tool writes.
func (x *libraries) write(m *manifests, dir, name string, files map[string][]byte) {
	h := sha256.New()
	for _, f := range sortedKeys(files) {
		p, sum := join(dir, f), sha256.Sum256(files[f])
		x.files[p] = &libFile{made: files[f], row: lang.File{Path: p, Size: int64(len(files[f])), Content: sum, Class: model.CodeClassVendored, Role: lang.RoleSource}}
		m.sources[p] = true
		h.Write(sum[:])
	}
	digest := hex.EncodeToString(h.Sum(nil))
	x.roots[dir] = &libPackage{root: dir, lib: lang.Library{Ecosystem: npm.Ecosystem, Module: name, Version: "schema-" + digest[:12], Hash: checkoutHash + digest}}
}
