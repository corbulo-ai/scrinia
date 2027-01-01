package ruby

import "strings"

// loaded is the name of the class or module defined at path, whose head names head, in lexical scope lex. A loader that makes
// a module of each folder (Zeitwerk, Rails' own) finds head by the scopes too, though no file defines it: in module A, class
// B::C in the file a/b/c.rb is A::B::C. The file says which scope that is.
func (d *decls) loaded(lex *lexScope, head string, path *Node) string {
	qn := head + "::" + path.Str("name")
	file := folded(strings.TrimSuffix(path.doc.path, ".rb"))
	for s := lex; s != nil; s = s.up {
		full := s.ns.qn + "::" + qn
		if strings.HasSuffix("/"+file, "/"+folded(full)) {
			return full
		}
	}
	return qn
}

// folded is a constant path, or of the file that defines it, without what its spelling varies in: case, underscores, the separator.
func folded(name string) string {
	return strings.ToLower(strings.NewReplacer("::", "/", "_", "", "-", "").Replace(strings.Trim(name, "/")))
}
