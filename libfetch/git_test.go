package libfetch

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// gitOrigin is a repository served over HTTP by git upload-pack, as a host serves it.
type gitOrigin struct {
	*httptest.Server
	dir string
	mu  sync.Mutex
	log []string // "<method> <path> <Authorization>", in order
	// answer, when set, replaces what the host answers a fetch with.
	answer func(real []byte) []byte
}

func newGitOrigin(t *testing.T) *gitOrigin {
	t.Helper()
	o := &gitOrigin{dir: t.TempDir()}
	o.git(t, "", "init", "--quiet")
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		o.log = append(o.log, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")))
		o.mu.Unlock()
		args := []string{"upload-pack", "--stateless-rpc", o.dir}
		if r.URL.Path == "/oz/lib/info/refs" {
			args = []string{"upload-pack", "--stateless-rpc", "--advertise-refs", o.dir}
		} else if r.URL.Path != "/oz/lib/git-upload-pack" {
			http.NotFound(w, r)
			return
		}
		cmd := exec.Command("git", args...)
		cmd.Env = append(cmd.Environ(), "GIT_PROTOCOL="+r.Header.Get("Git-Protocol"))
		cmd.Stdin = r.Body
		out, err := cmd.Output() // a refused fetch answers with an ERR line and exits 128
		if r.Method == http.MethodPost && o.answer != nil {
			out, err = o.answer(out), nil
		}
		if err != nil && len(out) == 0 {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if _, err := w.Write(out); err != nil {
			t.Errorf("answering: %v", err)
		}
	}))
	t.Cleanup(o.Close)
	return o
}

// git runs git in the origin with stdin and returns its output's one value.
func (o *gitOrigin) git(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", o.dir, "-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	require.NoError(t, err, "git %v", args)
	return strings.TrimSpace(string(out))
}

// commit records files on top of what the origin holds.
func (o *gitOrigin) commit(t *testing.T, files map[string]string) string {
	t.Helper()
	for p, body := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(o.dir, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(o.dir, p), []byte(body), 0o755))
		o.git(t, "", "add", p)
	}
	o.git(t, "", "commit", "--quiet", "-m", "c")
	return o.git(t, "", "rev-parse", "HEAD")
}

// pack is the pack of exactly the objects ids.
func (o *gitOrigin) pack(t *testing.T, ids ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", "-C", o.dir, "pack-objects", "--stdout", "--quiet")
	cmd.Stdin = strings.NewReader(strings.Join(ids, "\n") + "\n")
	out, err := cmd.Output()
	require.NoError(t, err)
	return out
}

// packAnswer is the answer of a host that sends pack.
func packAnswer(pack []byte) []byte {
	var b bytes.Buffer
	pkt := func(s string) { fmt.Fprintf(&b, "%04x%s", len(s)+pktHeader, s) }
	pkt("packfile\n")
	for len(pack) > 0 {
		n := min(len(pack), 1000)
		pkt("\x01" + string(pack[:n]))
		pack = pack[n:]
	}
	b.WriteString("0000")
	return b.Bytes()
}

func (o *gitOrigin) item(commit string) item {
	url := o.URL + "/oz/lib"
	return item{eco: ecoGit, module: strings.TrimPrefix(url, "http://"), version: commit, hash: lang.GitHashPrefix + commit, url: url}
}

func (o *gitOrigin) registries() registries { return registries{gitURLs: []string{o.URL}, git: "git"} }

// A library kept as a submodule is fetched at its commit: what is held is that commit's tree and no later one, as
// data, nothing executable, no git repository. A link and a submodule are not followed, and VERIFIED names each. A
// second fetch asks for nothing.
func TestFetchGit(t *testing.T) {
	o := newGitOrigin(t)
	o.commit(t, map[string]string{"old.sol": "contract Old {}\n"})
	o.git(t, "", "rm", "--quiet", "old.sol")
	sub, target := strings.Repeat("7", 40), o.git(t, "/etc/passwd", "hash-object", "-w", "--stdin")
	o.git(t, "", "update-index", "--add", "--cacheinfo", "160000,"+sub+",lib/forge-std")
	o.git(t, "", "update-index", "--add", "--cacheinfo", "120000,"+target+",contracts/link.sol")
	files := map[string]string{"contracts/access/Ownable.sol": "contract Ownable {}\n", "contracts/odd name\n.sol": "contract Odd {}\n",
		"contracts/empty.sol": ""}
	commit := o.commit(t, files)
	o.commit(t, map[string]string{"contracts/access/Ownable.sol": "contract Changed {}\n"})

	held, it := t.TempDir(), o.item(commit)
	var out bytes.Buffer
	require.NoError(t, fetchAll(context.Background(), o.Client(), o.registries(), nil, held, []item{it}, &out))
	dir, err := heldDir(held, it)
	require.NoError(t, err)
	files[lang.HeldVerified] = "git-commit:" + commit + "\nlink \"contracts/link.sol\"\nsubmodule \"lib/forge-std\" " + sub + "\n"
	got := map[string]string{}
	require.NoError(t, filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		require.NoError(t, err)
		require.True(t, info.Mode().IsRegular(), p)
		require.Zero(t, info.Mode()&0o111, "%s is executable", p)
		rel, err := filepath.Rel(dir, p)
		require.NoError(t, err)
		got[rel] = read(t, p)
		return nil
	}))
	require.Equal(t, files, got)

	asked := len(o.log)
	out.Reset()
	require.NoError(t, fetchAll(context.Background(), o.Client(), o.registries(), nil, held, []item{it}, &out))
	require.Contains(t, out.String(), "held git ")
	require.Len(t, o.log, asked, "a held version is not asked for again")
}

// Each of these is refused, alone and by its reason, and nothing of it is held.
func TestFetchGit_refused(t *testing.T) {
	o := newGitOrigin(t)
	commit := o.commit(t, map[string]string{"a.sol": "contract A {}\n", "b.sol": "contract B {}\n"})
	tree, blob := o.git(t, "", "rev-parse", "HEAD^{tree}"), o.git(t, "", "rev-parse", "HEAD:a.sol")
	other := o.commit(t, map[string]string{"a.sol": "contract Other {}\n"})
	otherTree, otherBlob := o.git(t, "", "rev-parse", "HEAD^{tree}"), o.git(t, "", "rev-parse", "HEAD:a.sol")
	bBlob := o.git(t, "", "rev-parse", "HEAD:b.sol")
	backslash := o.git(t, "100644 blob "+blob+"\ta\\b.sol\n", "mktree")
	backslashCommit := o.git(t, "", "commit-tree", "-m", "c", backslash)
	raw := "100644 ..\x00" + string(unhex(t, blob))
	dotdot := o.git(t, raw, "hash-object", "-t", "tree", "--literally", "-w", "--stdin")
	dotdotCommit := o.git(t, "", "commit-tree", "-m", "c", dotdot)

	inner := o.git(t, "100644 blob "+blob+"\tc.sol\n", "mktree")
	twice := o.git(t, "100644 a\x00"+string(unhex(t, blob))+"40000 a\x00"+string(unhex(t, inner)), "hash-object", "-t", "tree", "--literally", "-w", "--stdin")
	twiceCommit := o.git(t, "", "commit-tree", "-m", "c", twice)

	elsewhere := o.item(commit)
	elsewhere.url, elsewhere.module = "https://git.example/oz/lib", "git.example/oz/lib"
	sibling := o.registries()
	sibling.gitURLs = []string{strings.TrimSuffix(o.URL, o.URL[len(o.URL)-1:])} // a prefix that ends inside the port
	noProgram := o.registries()
	noProgram.git = ""
	missing := strings.Repeat("9", 40)

	for _, tt := range []struct {
		name   string
		it     item
		reg    registries
		answer func([]byte) []byte
		want   string
		asked  bool // the host was asked at all
	}{
		{"a host that is not configured", elsewhere, o.registries(), nil, "none of the configured git URLs", false},
		{"a prefix that is part of a host", o.item(commit), sibling, nil, "none of the configured git URLs", false},
		{"no git program", o.item(commit), noProgram, nil, "-git is not given", false},
		{"a commit the host does not have", o.item(missing), o.registries(), nil, "the repository refuses", true},
		{"an object that is not a commit", o.item(tree), o.registries(), func([]byte) []byte { return packAnswer(o.pack(t, tree, blob, bBlob)) }, "is a tree, not a commit", true},
		{"another commit than asked", o.item(commit), o.registries(), func([]byte) []byte { return packAnswer(o.pack(t, other, otherTree, otherBlob, bBlob)) }, "the pack", true},
		{"a file left out", o.item(commit), o.registries(), func([]byte) []byte { return packAnswer(o.pack(t, commit, tree, bBlob)) }, "the pack is not whole", true},
		{"a changed byte", o.item(commit), o.registries(), func(real []byte) []byte {
			real[bytes.Index(real, []byte("PACK"))+20] ^= 0xff
			return real
		}, "the pack is not whole", true},
		{"an answer cut off", o.item(commit), o.registries(), func(real []byte) []byte { return bytes.TrimSuffix(real, []byte("0000")) }, "unexpected EOF", true},
		{"an answer that stops", o.item(commit), o.registries(), func([]byte) []byte { return []byte("000dpackfile\n000a\x03full\n0000") }, "the repository stops", true},
		{"a path leaving the root", o.item(dotdotCommit), o.registries(), func([]byte) []byte { return packAnswer(o.pack(t, dotdotCommit, dotdot, blob)) }, "the pack is not whole", true},
		{"a file and a directory of one name", o.item(twiceCommit), o.registries(), func([]byte) []byte { return packAnswer(o.pack(t, twiceCommit, twice, inner, blob)) }, "the pack is not whole", true},
		{"an object of 1 GiB stated by a few bytes", o.item(commit), o.registries(), func([]byte) []byte { return packAnswer(hugeCommitPack(t)) }, "ut of memory", true},
		{"a path with a backslash", o.item(backslashCommit), o.registries(), nil, "names two different files", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o.answer, o.log = tt.answer, nil
			held := t.TempDir()
			err := fetchAll(context.Background(), o.Client(), tt.reg, nil, held, []item{tt.it}, io.Discard)
			require.ErrorContains(t, err, tt.want)
			require.Equal(t, tt.asked, len(o.log) > 0, "%v", o.log)
			vs, err := HeldVersions(held)
			require.NoError(t, err)
			require.Empty(t, vs)
			n, err := HeldBytes(held)
			require.NoError(t, err)
			require.Zero(t, n, "nothing of a refused commit is left")
		})
	}
}

// hugeCommitPack is a pack of one object, a commit whose stated size is 1 GiB: git takes that much before it reads the
// object's bytes, of which there are few.
func hugeCommitPack(t *testing.T) []byte {
	t.Helper()
	const commitType, size = 1, 1 << 30
	b := bytes.NewBufferString("PACK\x00\x00\x00\x02\x00\x00\x00\x01")
	c, left := byte(commitType<<4|size&0xf), size>>4
	for ; left > 0; left >>= 7 {
		b.WriteByte(c | 0x80)
		c = byte(left & 0x7f)
	}
	b.WriteByte(c)
	z := zlib.NewWriter(b)
	_, err := z.Write(make([]byte, 1<<10))
	require.NoError(t, err)
	require.NoError(t, z.Close())
	return append(b.Bytes(), make([]byte, 20)...)
}

// A file larger than the largest object git may hold (gitObjectBytes) is read in pieces, so it is held all the same.
func TestFetchGit_largeFile(t *testing.T) {
	o := newGitOrigin(t)
	commit := o.commit(t, map[string]string{"large.bin": strings.Repeat("z", gitObjectBytes+1)})
	held := t.TempDir()
	require.NoError(t, fetchAll(context.Background(), o.Client(), o.registries(), nil, held, []item{o.item(commit)}, io.Discard))
	n, err := HeldBytes(held)
	require.NoError(t, err)
	require.Greater(t, n, int64(gitObjectBytes))
}

func unhex(t *testing.T, id string) []byte {
	t.Helper()
	var out []byte
	_, err := fmt.Sscanf(id, "%x", &out)
	require.NoError(t, err)
	return out
}

// A server that speaks an older protocol only is refused by that reason: it would send every branch's history.
func TestFetchGit_olderProtocol(t *testing.T) {
	srv := serve(t, map[string][]byte{"/a/b/info/refs": []byte("001e# service=git-upload-pack\n0000" + "0032" + strings.Repeat("1", 40) + " HEAD\n" + "0000")})
	commit := strings.Repeat("1", 40)
	it := item{eco: ecoGit, module: strings.TrimPrefix(srv.URL, "http://") + "/a/b", version: commit, hash: lang.GitHashPrefix + commit, url: srv.URL + "/a/b"}
	err := fetchAll(context.Background(), srv.Client(), registries{gitURLs: []string{srv.URL}, git: "git"}, nil, t.TempDir(), []item{it}, io.Discard)
	require.ErrorContains(t, err, "does not speak version 2")
}

// A renamed repository is followed to a configured prefix, with the credentials of where it leads and never those of
// where it was; anywhere else it is refused before the target is asked.
func TestFetchGit_redirect(t *testing.T) {
	o := newGitOrigin(t)
	commit := o.commit(t, map[string]string{"a.sol": "contract A {}\n"})
	var asked []string
	renamed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Header.Get("Authorization"))
		http.Redirect(w, r, o.URL+"/oz/lib/info/refs?"+r.URL.RawQuery, http.StatusMovedPermanently)
	}))
	t.Cleanup(renamed.Close)
	it := item{eco: ecoGit, module: strings.TrimPrefix(renamed.URL, "http://") + "/old/lib", version: commit, hash: lang.GitHashPrefix + commit, url: renamed.URL + "/old/lib"}
	reg := registries{git: "git", gitURLs: []string{renamed.URL}, auth: []credential{{prefix: renamed.URL + "/", value: "Bearer old"}}}

	require.ErrorContains(t, fetchAll(context.Background(), o.Client(), reg, nil, t.TempDir(), []item{it}, io.Discard), "none of the configured git URLs")
	require.Equal(t, []string{"Bearer old"}, asked)
	require.Empty(t, o.log, "the target is not asked")

	reg.gitURLs = append(reg.gitURLs, o.URL)
	require.NoError(t, fetchAll(context.Background(), o.Client(), reg, nil, t.TempDir(), []item{it}, io.Discard))
	require.Equal(t, []string{"GET /oz/lib/info/refs", "POST /oz/lib/git-upload-pack"}, o.log, "asked without the other host's credentials")

	o.log = nil
	reg.auth = append(reg.auth, credential{prefix: o.URL + "/", value: "Bearer new"})
	require.NoError(t, fetchAll(context.Background(), o.Client(), reg, nil, t.TempDir(), []item{it}, io.Discard))
	require.Equal(t, []string{"GET /oz/lib/info/refs Bearer new", "POST /oz/lib/git-upload-pack Bearer new"}, o.log)
}

// A commit that does not fit what the bound leaves is over it, alone: by its pack, by the sizes its files state, and
// by the paths it names (ten levels of ten times the same directory, ten thousand million files in a pack of a
// kilobyte). The next version is fetched.
func TestFetchGit_overBound(t *testing.T) {
	o := newGitOrigin(t)
	small := o.commit(t, map[string]string{"a.sol": "contract A {}\n"})
	big := o.commit(t, map[string]string{"big.txt": strings.Repeat("y", 1<<20)}) // a small pack of a large file
	var text strings.Builder
	for i := range 40_000 {
		fmt.Fprintf(&text, "%d ", i*i)
	}
	packed := o.commit(t, map[string]string{"numbers.txt": text.String()})
	tree := o.git(t, "100644 blob "+o.git(t, "", "rev-parse", small+":a.sol")+"\ta.sol\n", "mktree")
	for range 10 {
		var level strings.Builder
		for i := range 10 {
			fmt.Fprintf(&level, "040000 tree %s\td%d\n", tree, i)
		}
		tree = o.git(t, level.String(), "mktree")
	}
	paths := o.git(t, "", "commit-tree", "-m", "c", tree)

	held := t.TempDir()
	list := &List{items: []item{o.item(big), o.item(packed), o.item(paths), o.item(small)}}
	got, err := Fetch(context.Background(), FetchRequest{Client: o.Client(), Registries: Registries{GitURLs: []string{o.URL + "/"}, Git: "git"},
		OSVReport: absReport(t), Held: held, Bound: 64 << 10, Now: func() time.Time { return time.Unix(0, 0) }}, list)
	require.NoError(t, err)
	require.Len(t, got, 4)
	for _, r := range got[:3] {
		require.Equal(t, OverBound, r.Outcome, "%v", r.Err)
	}
	require.Equal(t, Fetched, got[3].Outcome, "%v", got[3].Err)
	require.Equal(t, noGitAdvisories, got[3].Provenance)
	used, err := HeldBytes(held)
	require.NoError(t, err)
	require.Equal(t, got[3].Bytes, used)
}

// A git line whose parts do not agree names no one version: the list is refused, and a plan names the version as not
// fetchable with why.
func TestGitItems(t *testing.T) {
	commit := strings.Repeat("ab", 20)
	line := "git github.com/a/b " + commit + " git-commit:" + commit + " https://github.com/a/b.git"
	items, err := parseList(strings.NewReader(line + "\n"))
	require.NoError(t, err)
	require.Equal(t, line, items[0].String())
	for bad, want := range map[string]string{
		"git github.com/a/b main git-commit:main https://github.com/a/b":                                                "not a commit in full",
		"git github.com/a/b " + commit + " git-commit:" + strings.Repeat("cd", 20) + " https://github.com/a/b":          "not its commit's",
		"git github.com/a/b " + commit + " git-commit:" + commit + " https://github.com/evil/b":                         "github.com/evil/b, not github.com/a/b",
		"git github.com/a/b " + commit + " git-commit:" + commit:                                                        "its repository",
		"git github.com/a/b " + commit + " git-commit:" + commit + " git@github.com:a/b":                                "its repository",
		"git github.com/a/b " + commit + " git-commit:" + commit + " https://github.com/a/b registry=https://x.example": "no registry",
	} {
		_, err := parseList(strings.NewReader(bad + "\n"))
		require.ErrorContains(t, err, want, bad)
	}

	p := Planned{Dependency: Dependency{Ecosystem: "git", Module: "github.com/a/b", Version: commit}, Hash: "git-commit:" + commit, URL: "https://github.com/a/b.git"}
	branch := Planned{Dependency: Dependency{Ecosystem: "git", Module: "github.com/a/c", Version: "main"}, Hash: "git-commit:main", URL: "https://github.com/a/c"}
	l, err := Plan([]Planned{p, branch}, t.TempDir())
	require.NoError(t, err)
	require.Equal(t, []string{line, `# not fetchable: git github.com/a/c main: its version "main" is not a commit in full`}, l.Lines())
}
