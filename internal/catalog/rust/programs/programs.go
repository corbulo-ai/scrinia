// Package programs is what Rust's standard library and tokio do with programs and files where no other rule says it: the program a
// Command is made for and its arguments, which no shell reads (std::process::Command: "no shell is involved"); what Path's own
// methods ask the file system; and tokio's fs and process, which do in a task what std's functions of the same names do.
//
// Read at std 1.99.1 (library/std/src/process.rs, path.rs) and tokio 1.55.0 (tokio/src/fs, tokio/src/process/mod.rs).
package programs

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the catalogue package.
var Package = &c.Package{ID: 374, Name: "rust-programs", Entries: entries()}

func entries() []c.Entry {
	var out []c.Entry
	role := func(r model.EffectRole, at ...c.Endpoint) []c.OperandRole {
		var of []c.OperandRole
		for _, e := range at {
			of = append(of, c.OperandRole{Role: r, At: e})
		}
		return of
	}
	add := func(label model.LabelKind, access []c.Access, roles []c.OperandRole, callees ...c.Callee) {
		for _, callee := range callees {
			out = append(out, c.Rule(callee, c.Entry{Labels: []model.LabelKind{label}, Access: access, Roles: roles}))
		}
	}
	a0, a1 := c.Arg(0), c.Arg(1)
	reads, writes := []c.Access{c.Read(model.LabelFile)}, []c.Access{c.Write(model.LabelFile)}
	path, both := role(model.EffectPath, a0), role(model.EffectPath, a0, a1)

	for _, lib := range []string{"std", "tokio"} {
		of := func(name string) c.Callee { return c.M(lib, "process::Command", name) }
		add(model.LabelProcExec, nil, role(model.EffectCommand, a0), of("new"))
		add(model.LabelProcExec, nil, role(model.EffectCommandArg, a0), of("arg"), of("args"))
	}
	for _, m := range []string{"exists", "try_exists", "is_file", "is_dir", "is_symlink", "metadata", "symlink_metadata", "canonicalize", "read_link", "read_dir"} {
		add(model.LabelFile, reads, role(model.EffectPath, c.Recv()), c.M("std", "path::Path", m))
	}

	// a folder's entry asks the file system for what it is (DirEntry::metadata, file_type: an lstat where the folder does not tell it)
	add(model.LabelFile, reads, nil, c.M("std", "fs::DirEntry", "metadata"), c.M("std", "fs::DirEntry", "file_type"))
	add(model.LabelFile, writes, path, c.M("std", "fs::DirBuilder", "create"))
	add(model.LabelFile, writes, both, c.Fn("std", "os::unix::fs::symlink"))
	add(model.LabelFile, writes, path, c.Fn("std", "os::unix::fs::chown"), c.Fn("std", "os::unix::fs::lchown"))

	process := func(name string) c.Callee { return c.M("tokio", "process::Command", name) }
	add(model.LabelProcExec, nil, nil, process("spawn"), process("status"), process("output"))
	fs := func(names ...string) []c.Callee { // tokio declares each in a file of its own name
		var of []c.Callee
		for _, n := range names {
			of = append(of, c.Fn("tokio", "fs::"+n+"::"+n))
		}
		return of
	}
	add(model.LabelFile, reads, path, fs("read", "read_to_string", "metadata", "symlink_metadata", "read_link", "canonicalize", "read_dir", "try_exists")...)
	add(model.LabelFile, writes, path, fs("create_dir", "create_dir_all", "remove_dir", "remove_dir_all", "remove_file")...)
	add(model.LabelFile, writes, both, fs("rename", "copy", "hard_link", "symlink")...)
	add(model.LabelFile, writes, append(role(model.EffectPath, a0), role(model.EffectData, a1)...), fs("write")...)
	add(model.LabelFile, writes, append(role(model.EffectPath, a0), role(model.EffectMode, a1)...), fs("set_permissions")...)
	file := func(name string) c.Callee { return c.M("tokio", "fs::file::File", name) }
	add(model.LabelFile, reads, path, file("open"))
	add(model.LabelFile, writes, path, file("create"), file("create_new"))
	add(model.LabelFile, reads, nil, file("metadata"))
	add(model.LabelFile, writes, nil, file("sync_all"), file("sync_data"), file("set_len"), file("set_permissions"), file("set_times"), file("set_modified"),
		c.M("std", "fs::File", "set_times"), c.M("std", "fs::File", "set_modified"))
	add(model.LabelFile, nil, path, c.M("tokio", "fs::open_options::OpenOptions", "open"))
	add(model.LabelFile, writes, path, c.M("tokio", "fs::dir_builder::DirBuilder", "create"))
	return out
}
