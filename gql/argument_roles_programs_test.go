package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// said are the lines of src that say after "#= " or "//= " what their call is, by their text.
func said(src string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(src, "\n") {
		if _, says, ok := strings.Cut(line, "//= "); ok {
			out[strings.TrimSpace(line)] = says
		}
	}
	return out
}

// TestArgumentRole_programs: in Node, Go, Java and Rust the calls that start programs or work on files say so, and say which argument is the
// program, its arguments, the text a shell reads, and the path.
func TestArgumentRole_programs(t *testing.T) {
	t.Parallel()
	cargo := "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"
	for name, tt := range map[string]struct {
		language, file string
		others         map[string]string
		src            string
	}{
		// a shell reads the text where the options say shell; where they do not show it, both are said
		"node": {"typescript", "m.ts", map[string]string{"package.json": "{}", "tsconfig.json": storeLayers["typescript"]["tsconfig.json"]}, `import { execFile, execFileSync, fork, spawn, spawnSync } from "node:child_process";
export function f(a: string, args: string[], o: any, sh: boolean) {
  spawn("ls", [a]); //= ProcExec, 0 Command, 1 CommandArg
  spawn("ls", args, { shell: true }); //= ProcExec, 0 CommandLine, 1 CommandLine
  spawn("ls " + a, { shell: true }); //= ProcExec, 0 CommandLine
  spawn("ls " + a, { shell: "/bin/bash" }); //= ProcExec, 0 CommandLine
  spawn("ls", args, { shell: false }); //= ProcExec, 0 Command, 1 CommandArg
  spawn("ls", args, { shell: "" }); //= ProcExec, 0 Command, 1 CommandArg
  spawn("ls", args, { cwd: a }); //= ProcExec, 0 Command, 1 CommandArg
  spawn("ls", args, { shell: sh }); //= ProcExec, 0 Command|CommandLine, 1 CommandArg|CommandLine
  spawn("ls", args, { ...o }); //= ProcExec, 0 Command|CommandLine, 1 CommandArg|CommandLine
  spawn("ls", args, o); //= ProcExec, 0 Command|CommandLine, 1 CommandArg|CommandLine
  execFile("ls", args, { shell: true }, () => {}); //= ProcExec+Schedule, 0 CommandLine, 1 CommandLine
  execFile("ls " + a, { shell: true }, () => {}); //= ProcExec+Schedule, 0 CommandLine
  execFile("ls", args, () => {}); //= ProcExec+Schedule, 0 Command, 1 CommandArg
  execFileSync("ls", args, { shell: true }); //= ProcExec, 0 CommandLine, 1 CommandLine
  spawnSync("ls", args, { shell: true }); //= ProcExec, 0 CommandLine, 1 CommandLine
  fork(a, args, { cwd: a }); //= ProcExec, 0 Command, 1 CommandArg
}
`},
		"libraries of node": {"typescript", "m.ts", map[string]string{"package.json": `{"dependencies": {"execa": "^9.0.0", "cross-spawn": "^7.0.0"}}`}, `import { execa, execaSync, execaCommand, execaNode } from "execa";
import old from "execa";
import spawn from "cross-spawn";
export async function f(a: string, args: string[]) {
  await execa("ls", args, { shell: true }); //= ProcExec, 0 CommandLine, 1 CommandLine
  execaSync("ls", args); //= ProcExec, 0 Command, 1 CommandArg
  await execaCommand("ls " + a); //= ProcExec, 0 Command|CommandArg
  await execaCommand("ls " + a, { shell: true }); //= ProcExec, 0 CommandLine
  await execaNode(a, args); //= ProcExec, 0 CommandArg, 1 CommandArg
  old.sync("ls", args, { shell: true }); //= ProcExec, 0 CommandLine, 1 CommandLine
  spawn("ls", args); //= ProcExec, 0 Command, 1 CommandArg
  spawn.sync("ls " + a, { shell: true }); //= ProcExec, 0 CommandLine
}
`},
		"go": {"go", "m.go", map[string]string{"go.mod": "module m\n\ngo 1.25\n"}, `package m

import (
	"context"
	"io/ioutil"
	"os"
	"os/exec"
	"path/filepath"
)

func f(ctx context.Context, a, b string, xs []string, r *os.Root) {
	_ = exec.Command("sh", "-c", a)       //= EnvRead+File+ProcExec, 0 Command, 1 CommandArg
	_ = exec.Command(a, xs...)            //= EnvRead+File+ProcExec, 0 Command, 1 CommandArg
	_ = exec.CommandContext(ctx, a, b)    //= EnvRead+File+ProcExec, 1 Command, 2 CommandArg
	_, _ = os.StartProcess(a, xs, nil)    //= ProcExec, 0 Command, 1 CommandArg
	_ = os.RemoveAll(a)                   //= File, 0 Path
	_, _ = os.Stat(a)                     //= File, 0 Path
	_ = os.Link(a, b)                     //= File, 0 Path, 1 Path
	_ = os.Chown(a, 1, 1)                 //= File, 0 Path
	_, _ = ioutil.ReadFile(a)             //= File, 0 Path
	_ = filepath.WalkDir(a, nil)          //= File, 0 Path
	_, _ = filepath.Glob(a)               //= File, 0 Path|Pattern
	_, _ = r.Open(a)                      //= File, 0 Path
	_ = filepath.Join(a, b)
}
`},
		"java": {"java", "a/M.java", nil, `package a;
import java.io.*;
import java.nio.file.*;
import java.util.*;
class M {
  void f(String a, String b, Path p, File dir, InputStream in, List<String> xs, Writer w) throws Exception {
    new ProcessBuilder("ls", a); //= ProcExec, 0 Command|CommandArg
    new ProcessBuilder(xs); //= ProcExec, 0 Command|CommandArg
    Runtime.getRuntime().exec("ls " + a); //= ProcExec, 0 Command|CommandArg
    Files.readString(p); //= File, 0 Path
    Files.writeString(p, b); //= File, 0 Path, 1 Data
    Files.copy(in, p); //= File, 0 Data, 1 Path
    Files.move(p, p.resolve(a)); //= File, 0 Path, 1 Path
    dir.delete(); //= File
    dir.renameTo(new File(dir, a)); //= File, 0 Path
    new FileInputStream(a); //= File, 0 Path
    new FileWriter(dir); //= File, 0 Path
    new RandomAccessFile(a, "rw"); //= File, 0 Path, 1 Mode
    new PrintWriter(w);
    new Scanner(a);
    new File(a).getName();
  }
}
`},
		"rust": {"rust", "src/lib.rs", map[string]string{"Cargo.toml": cargo}, `use std::path::Path;
use std::process::Command;
pub fn f(a: &str, b: &str, p: &Path, c: &mut Command) {
    Command::new(a); //= ProcExec, 0 Command
    c.arg(b); //= ProcExec, 0 CommandArg
    c.args([b]); //= ProcExec, 0 CommandArg
    let _ = c.spawn(); //= ProcExec
    let _ = std::fs::write(a, b); //= File, 0 Path, 1 Data
    let _ = std::fs::OpenOptions::new().open(a); //= File, 0 Path
    p.exists(); //= File
    let _ = p.read_dir(); //= File
    p.join(a);
}
`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{tt.file: tt.src}
			for n, text := range tt.others {
				files[n] = text
			}
			require.Equal(t, said(tt.src), rolesAt(t, tt.language, files, "ProcExec, File"))
		})
	}
}

// TestOrigins_madeByAConstructor: an object that a library's constructor makes of a text (a File of a folder and a name, a URL) is that text in
// another form: where the text comes from is where the object does. So is the name of an archive's entry, which is from outside the program.
func TestOrigins_madeByAConstructor(t *testing.T) {
	t.Parallel()
	type origin struct {
		Kind, Input string
		At          struct{ Place string }
	}
	for name, tt := range map[string]struct {
		language string
		files    map[string]string
		want     map[string][]string // by the place of the call: the places and kinds its path or address comes from, but for where the object is made
	}{
		"java": {"java", map[string]string{"M.java": `import java.io.*;
import java.util.zip.*;
class M {
  void f(File dir, String name) throws Exception {
    new FileOutputStream(new File(dir, name));
  }
  void g(File dir, InputStream in) throws Exception {
    ZipEntry e = new ZipInputStream(in).getNextEntry();
    new FileOutputStream(new File("/tmp", e.getName()));
  }
}
`}, map[string][]string{"M.java:5": {"M.java:4 NoCaller", "M.java:4 NoCaller"}, "M.java:9": {"M.java:8 LibraryResult File", "M.java:9 Literal"}}},
		"typescript": {"typescript", map[string]string{"package.json": "{}", "tsconfig.json": storeLayers["typescript"]["tsconfig.json"], "m.ts": `export function f(a: string) {
  return fetch(new URL(a));
}
`}, map[string][]string{"m.ts:2": {"m.ts:1 NoCaller"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got struct {
				Ops struct {
					Rows []struct {
						Place     string
						Arguments []struct {
							Role []string
							Op   struct{ Origins struct{ Rows []origin } }
						}
					}
				}
			}
			askGQL(t.Context(), t, languageReader(t, tt.language, tt.files), newSession(t),
				`{ ops(effect: [File, Network], op: [Call]) { rows { place arguments { role op { origins { rows { kind input at { place } } } } } } } }`, &got)
			from := map[string][]string{}
			for _, r := range got.Ops.Rows {
				for _, a := range r.Arguments {
					for _, o := range a.Op.Origins.Rows {
						if len(a.Role) > 0 && o.Kind != "Allocation" {
							from[r.Place] = append(from[r.Place], strings.TrimSpace(o.At.Place+" "+o.Kind+" "+o.Input))
						}
					}
				}
			}
			require.Len(t, from, len(tt.want))
			for place, want := range tt.want {
				require.ElementsMatch(t, want, from[place], place)
			}
		})
	}
}
