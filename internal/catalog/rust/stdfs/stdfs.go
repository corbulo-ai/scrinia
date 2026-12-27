// Package stdfs is the direction of the File effects of Rust's standard library: which way each std::fs call the
// hunted std rules label File moves data (rules/rust/std, rustc 1.99.1 library/std/src/fs.rs and env.rs). A hunted
// rule states labels but not directions (catalog/record has no access form); a directional label without one is
// undecided at the call (no_rule), so the label and its direction are stated here, a hand rule above the hunted one
// (catalog.New), as Go's os package states its own.
package stdfs

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "std"

// Package is the direction of the Rust standard library's File effects.
var Package = &c.Package{ID: 116, Name: "rust-std-fs", Entries: entries()}

// reads are the calls that only read the filesystem (fs.rs): a file's or directory's contents or metadata, a link's
// destination, a path's resolution or existence; File::open opens read-only (fs.rs:568, OpenOptions::new().read(true))
// and the working directory is read (env.rs:53, getcwd).
var reads = []c.Callee{
	c.Fn(pkg, "fs::read"), c.Fn(pkg, "fs::read_to_string"), c.Fn(pkg, "fs::metadata"), c.Fn(pkg, "fs::symlink_metadata"),
	c.Fn(pkg, "fs::read_link"), c.Fn(pkg, "fs::canonicalize"), c.Fn(pkg, "fs::read_dir"), c.Fn(pkg, "fs::exists"),
	c.M(pkg, "fs::File", "open"), c.M(pkg, "fs::File", "open_buffered"), c.M(pkg, "fs::File", "metadata"),
	c.M(pkg, "<fs::File as alloc::io::read::Read>", "read"), c.M(pkg, "<fs::File as alloc::io::read::Read>", "read_vectored"),
	c.M(pkg, "<fs::File as alloc::io::read::Read>", "read_buf"), c.M(pkg, "<fs::File as alloc::io::read::Read>", "read_to_end"),
	c.M(pkg, "<fs::File as alloc::io::read::Read>", "read_to_string"), c.Fn(pkg, "env::current_dir"),
}

// writes are the calls that change the filesystem (fs.rs): write, remove, rename, copy, link, create a directory, set
// permissions; File::create and create_new open for writing, creating the file (fs.rs:634, 706); set_len truncates or
// extends, sync_all and sync_data flush to the device, the Write impl's methods write.
var writes = []c.Callee{
	c.Fn(pkg, "fs::write"), c.Fn(pkg, "fs::remove_file"), c.Fn(pkg, "fs::rename"), c.Fn(pkg, "fs::copy"),
	c.Fn(pkg, "fs::hard_link"), c.Fn(pkg, "fs::create_dir"), c.Fn(pkg, "fs::create_dir_all"), c.Fn(pkg, "fs::remove_dir"),
	c.Fn(pkg, "fs::remove_dir_all"), c.Fn(pkg, "fs::set_permissions"),
	c.M(pkg, "fs::File", "create"), c.M(pkg, "fs::File", "create_new"), c.M(pkg, "fs::File", "create_buffered"),
	c.M(pkg, "fs::File", "set_len"), c.M(pkg, "fs::File", "sync_all"), c.M(pkg, "fs::File", "sync_data"),
	c.M(pkg, "fs::File", "set_permissions"),
	c.M(pkg, "<fs::File as core::io::write::Write>", "write"), c.M(pkg, "<fs::File as core::io::write::Write>", "write_vectored"),
	c.M(pkg, "<fs::File as core::io::write::Write>", "flush"),
}

// OpenOptions::open opens with the options set on the receiver by earlier builder calls (fs.rs:1978): no operand of
// the call states them, so it states no direction (undecided at the call).
func entries() []c.Entry {
	var out []c.Entry
	// each rule states its label with its direction (a direction is of a label its callee's rules state; the hunted
	// rule's label is the same), so the package holds on its own
	at := func(callee c.Callee, a c.Access) c.Entry {
		e := c.Rule(callee, c.Entry{Labels: []model.LabelKind{model.LabelFile}, Access: []c.Access{a}})
		e.Module, e.Versions = c.StandardModule, c.Versions{Min: "1.99.1", Max: "1.99.1"}
		return e
	}
	for _, callee := range reads {
		out = append(out, at(callee, c.Read(model.LabelFile)))
	}
	for _, callee := range writes {
		out = append(out, at(callee, c.Write(model.LabelFile)))
	}
	return out
}
