package cxxstd

import (
	"slices"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// fileSource is where the file streams, the file system and the clocks are specified.
const fileSource = "ISO C++17 [fstreams], [filesystems], [fs.op.funcs], [fs.class.path], [istream], [time.clock], [thread.thread.this], [rand.device]"

// A member's or a function's rule here states what is written of it; what else it does with its operands is not (no summary is complete).

// of are the rules of the callees, each with labels and with the path or paths at its arguments.
func of(callees []c.Callee, access c.Access, paths ...uint8) []c.Entry {
	out := make([]c.Entry, 0, len(callees))
	for _, callee := range callees {
		e := c.Entry{Source: fileSource, Labels: []model.LabelKind{model.LabelFile}, RolesComplete: len(paths) > 0}
		if access.Label != model.LabelInvalid {
			e.Access = []c.Access{access}
		}
		for _, i := range paths {
			e.Roles = append(e.Roles, c.OperandRole{Role: model.EffectPath, At: c.Arg(i), Pointed: true})
		}
		out = append(out, c.Rule(callee, e))
	}
	return out
}

func named(names ...string) []c.Callee {
	out := make([]c.Callee, 0, len(names))
	for _, n := range names {
		out = append(out, c.Fn(pkg, n))
	}
	return out
}

// files are the file streams' and the file system's operations. A file stream opens the file its first argument names, to be read or to be
// written as its class says (basic_fstream: as its second argument says, which is no flag a direction is read from); made with no argument
// it opens none.
func files() []c.Entry {
	read, write, either := c.Read(model.LabelFile), c.Write(model.LabelFile), c.Access{}
	var out []c.Entry
	for class, access := range map[string]c.Access{"basic_ifstream": read, "basic_ofstream": write, "basic_fstream": either, "basic_filebuf": either} {
		if class != "basic_filebuf" { // whose constructor opens nothing
			for _, e := range of([]c.Callee{c.M(pkg, "std::"+class, class)}, access, 0) {
				e.Where = &c.LabelsWhere{At: c.Arg(0), Absent: true}
				out = append(out, e)
			}
		}
		out = append(out, of([]c.Callee{c.M(pkg, "std::"+class, "open")}, access, 0)...)
		out = append(out, of([]c.Callee{c.M(pkg, "std::"+class, "close")}, access)...)
	}
	slices.SortFunc(out, func(a, b c.Entry) int { return compare(a.Callee.String(), b.Callee.String()) }) // a rule's number is its place
	const fs = "std::filesystem::"
	return slices.Concat(out,
		of(named(fs+"exists", fs+"is_regular_file", fs+"is_directory", fs+"is_symlink", fs+"is_empty", fs+"is_other", fs+"is_fifo", fs+"is_socket",
			fs+"is_block_file", fs+"is_character_file", fs+"file_size", fs+"hard_link_count", fs+"status", fs+"symlink_status", fs+"space",
			fs+"read_symlink", fs+"canonical", fs+"weakly_canonical", fs+"absolute"), read, 0),
		of(named(fs+"equivalent", fs+"relative", fs+"proximate"), read, 0, 1),
		of(named(fs+"temp_directory_path"), read),
		of([]c.Callee{c.M(pkg, fs+"directory_iterator", "directory_iterator"), c.M(pkg, fs+"recursive_directory_iterator", "recursive_directory_iterator")}, read, 0),
		of(named(fs+"remove", fs+"remove_all", fs+"create_directory", fs+"create_directories", fs+"resize_file", fs+"permissions"), write, 0),
		of(named(fs+"rename", fs+"copy", fs+"copy_file", fs+"copy_symlink", fs+"create_symlink", fs+"create_directory_symlink",
			fs+"create_hard_link"), write, 0, 1),
		of(named(fs+"current_path", fs+"last_write_time"), either, 0), // it reads, or sets what it is given
		paths(), inputs(), surroundings())
}

func compare(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// paths are what std::filesystem::path is put together from and gives: its value stands for its text, as basic_string's does.
func paths() []c.Entry {
	const path = "std::filesystem::path"
	recv := c.Recv()
	into := func(name string, params uint8, results ...c.Result) c.Entry {
		s := &c.Summary{Params: params, Variadic: params > 1, NResults: uint8(len(results)), Results: results}
		for i := range params {
			below := c.Arg(i)
			below.Below = true
			s.Flows = append(s.Flows, c.Flow{From: c.Arg(i), To: recv, How: c.HowDerived}, c.Flow{From: below, To: recv, How: c.HowDerived})
		}
		return c.Rule(c.M(pkg, path, name), c.Entry{Source: fileSource, Summary: s})
	}
	self := c.Result{Slot: 0, Alias: &recv, Nil: c.NilNever}
	out := []c.Entry{into(path[len("std::filesystem::"):], 1), into("operator=", 1, self), into("assign", 2, self), into("operator/=", 1, self),
		into("append", 2, self), into("operator+=", 1, self), into("concat", 2, self)}
	for _, name := range []string{"string", "c_str", "native", "generic_string", "u8string", "filename", "parent_path", "extension", "stem", "relative_path",
		"root_path", "root_directory", "root_name", "lexically_normal", "lexically_relative", "lexically_proximate"} {
		out = append(out, c.Rule(c.M(pkg, path, name), c.Entry{Source: fileSource, Summary: &c.Summary{NResults: 1,
			Flows: []c.Flow{{From: object(), To: c.Res(0), How: c.HowDerived}}, Results: []c.Result{{Slot: 0, Nil: c.NilNever}}}}))
	}
	join := &c.Summary{Params: 2, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}
	for i := range uint8(2) {
		below := c.Arg(i)
		below.Below = true
		join.Flows = append(join.Flows, c.Flow{From: c.Arg(i), To: c.Res(0), How: c.HowDerived}, c.Flow{From: below, To: c.Res(0), How: c.HowDerived})
	}
	return append(out, c.Rule(c.Fn(pkg, "std::filesystem::operator/"), c.Entry{Source: fileSource, Summary: join}))
}

// inputs are the reads of a stream, which may be of a file or standard input: what comes in is written into the variable the argument refers to.
func inputs() []c.Entry {
	brings := func(callee c.Callee, params, at uint8) c.Entry {
		to := c.Arg(at)
		to.Below = true
		return c.Rule(callee, c.Entry{Source: fileSource, Summary: &c.Summary{Params: params, Variadic: true, NResults: 1,
			Externals: []c.External{{To: to, Source: model.InputFile}, {To: to, Source: model.InputStdin}}}})
	}
	const in = "std::basic_istream"
	return []c.Entry{brings(c.Fn(pkg, "std::getline"), 3, 1), brings(c.Fn(pkg, "std::operator>>"), 3, 1), brings(c.M(pkg, in, "operator>>"), 2, 0),
		brings(c.M(pkg, in, "read"), 3, 0), brings(c.M(pkg, in, "getline"), 3, 0), brings(c.M(pkg, in, "readsome"), 3, 0)}
}

// surroundings are the reads of the clock and of chance, and the waits for time to pass. libstdc++ has its clocks in an inline namespace.
func surroundings() []c.Entry {
	from := func(callee c.Callee, label model.LabelKind, source model.InputSource) c.Entry {
		return c.Rule(callee, c.Entry{Source: fileSource, Labels: []model.LabelKind{label}, Summary: &c.Summary{NResults: 1, Complete: true,
			Externals: []c.External{{To: c.Res(0), Source: source}}}})
	}
	var out []c.Entry
	for _, clock := range []string{"system_clock", "steady_clock", "high_resolution_clock"} {
		for _, in := range []string{"std::chrono::", "std::chrono::_V2::"} {
			out = append(out, from(c.M(pkg, in+clock, "now"), model.LabelTimeRead, model.InputClock))
		}
	}
	out = append(out, from(c.M(pkg, "std::random_device", "operator()"), model.LabelRandomRead, model.InputRandom))
	for _, name := range []string{"std::this_thread::sleep_for", "std::this_thread::sleep_until"} {
		out = append(out, c.Rule(c.Fn(pkg, name), c.Entry{Source: fileSource, Labels: []model.LabelKind{model.LabelSleep, model.LabelBlocking}}))
	}
	return out
}
