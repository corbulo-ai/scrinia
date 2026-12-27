package libfetch

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// A version of the git ecosystem is a commit of a repository. Its archive is the pack git's own protocol serves for
// that commit alone (protocol version 2, depth 1), asked for with the fetch's HTTP client, so its bytes are bounded
// and only a configured prefix is ever connected to. The git program then reads the pack offline: index-pack computes
// every object's id from its bytes and --strict refuses a pack that lacks an object the commit reaches, so what is
// read under the asked commit is that commit's tree. The files are written from the objects as data. There is no
// checkout: no hook, filter, submodule command or configuration of the repository is ever run or read.

// gitURL is the repository's URL in the one form a request is made with (its host in lower case), refused unless it is
// a plain http(s) URL (lang.GitModule) under a configured prefix.
func (r registries) gitURL(repository string) (string, error) {
	mod, err := lang.GitModule(repository)
	if err != nil {
		return "", err
	}
	u, err := neturl.Parse(repository)
	if err != nil {
		return "", err
	}
	host, _, _ := strings.Cut(mod, "/")
	base := u.Scheme + "://" + host + strings.TrimSuffix(u.EscapedPath(), "/")
	for _, p := range r.gitURLs {
		if strings.HasPrefix(base, strings.TrimSuffix(p, "/")+"/") {
			return base, nil
		}
	}
	return "", fmt.Errorf("%w: %s is under none of the configured git URLs (-git-url: none has a default)", ErrUsage, base)
}

// checkGitItem reports a git item whose parts do not agree: its module must be its URL's, its hash its version's.
func checkGitItem(it item) error {
	hash, ok := lang.GitHash(it.version)
	if !ok {
		return fmt.Errorf("its version %q is not a commit in full", it.version)
	}
	if it.hash != hash {
		return fmt.Errorf("its hash %q is not its commit's", it.hash)
	}
	if it.registry != "" {
		return errors.New("a git repository has no registry")
	}
	mod, err := lang.GitModule(it.url)
	if err != nil {
		return err
	}
	if mod != it.module {
		return fmt.Errorf("its repository is %s, not %s", mod, it.module)
	}
	return nil
}

const (
	gitRefsPath    = "/info/refs"
	gitRefsQuery   = "service=git-upload-pack"
	gitPackPath    = "/git-upload-pack"
	gitUserAgent   = "git/libfetch" // the "git/" start is how hosts tell a git client from a browser
	gitPackRequest = "application/x-git-upload-pack-request"
)

// downloadGit writes the pack of the repository at url holding commit, without its history, to the file at to.
func downloadGit(ctx context.Context, c *http.Client, reg registries, url, commit, to string, sp space) error {
	gc := *c
	gc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		// A renamed repository redirects its first request. The target is held to the same prefixes, and gets the
		// credentials of its own URL, never the ones of the URL it came from.
		if len(via) > 1 || req.Method != http.MethodGet {
			return errors.New("the repository redirects more than its first request")
		}
		base, ok := gitRefsBase(req.URL)
		if !ok {
			return fmt.Errorf("redirected to %s, which is no git repository's", req.URL.Redacted())
		}
		if _, err := reg.gitURL(base); err != nil {
			return fmt.Errorf("redirected: %w", err)
		}
		req.Header.Del("Authorization")
		if auth := reg.authorization(req.URL.String()); auth != "" {
			req.Header.Set("Authorization", auth)
		}
		return nil
	}
	base, err := gitVersion2(ctx, &gc, reg, url)
	if err != nil {
		return err
	}
	return gitPack(ctx, &gc, reg, base+gitPackPath, commit, to, sp)
}

// gitRefsBase is the repository URL of the URL of its first request.
func gitRefsBase(u *neturl.URL) (string, bool) {
	p, ok := strings.CutSuffix(u.EscapedPath(), gitRefsPath)
	return u.Scheme + "://" + u.Host + p, ok && u.User == nil && u.RawQuery == gitRefsQuery
}

func gitRequest(ctx context.Context, c *http.Client, reg registries, method, url string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", gitUserAgent)
	req.Header.Set("Git-Protocol", "version=2")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", gitPackRequest)
	}
	if auth := reg.authorization(url); auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Join(fmt.Errorf("%s %s: %s", method, url, resp.Status), resp.Body.Close())
	}
	return resp, nil
}

// gitVersion2 asks the repository at url whether it speaks protocol version 2, and returns the URL it is served at.
func gitVersion2(ctx context.Context, c *http.Client, reg registries, url string) (base string, err error) {
	resp, err := gitRequest(ctx, c, reg, http.MethodGet, url+gitRefsPath+"?"+gitRefsQuery, http.NoBody)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	base, ok := gitRefsBase(resp.Request.URL)
	if !ok {
		return "", fmt.Errorf("%s answered as %s, which is no git repository's", url, resp.Request.URL.Redacted())
	}
	r := bufio.NewReader(resp.Body)
	_, line, err := readPkt(r)
	if err == nil && strings.HasPrefix(string(line), "# service=") { // older servers announce it, then a flush
		if _, _, err = readPkt(r); err == nil {
			_, line, err = readPkt(r)
		}
	}
	if err != nil {
		return "", fmt.Errorf("%s does not answer as a git repository: %w", url, err)
	}
	if strings.TrimSuffix(string(line), "\n") != "version 2" {
		return "", fmt.Errorf("%s does not speak version 2 of the git protocol", url)
	}
	return base, nil
}

// gitPack asks for the pack of commit alone and writes it to the file at to.
func gitPack(ctx context.Context, c *http.Client, reg registries, url, commit, to string, sp space) (err error) {
	var body strings.Builder
	pkt := func(s string) { fmt.Fprintf(&body, "%04x%s", len(s)+pktHeader, s) }
	pkt("command=fetch\n")
	pkt("object-format=sha1\n")
	body.WriteString("0001")
	pkt("no-progress\n")
	pkt("want " + commit + "\n")
	pkt("deepen 1\n")
	pkt("done\n")
	body.WriteString("0000")
	resp, err := gitRequest(ctx, c, reg, http.MethodPost, url, strings.NewReader(body.String()))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	pack := &packReader{r: bufio.NewReader(resp.Body)}
	if err := pack.start(); err != nil {
		return fmt.Errorf("POST %s: %w", url, err)
	}
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = sp.copy(f, pack)
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("POST %s: %w", url, err)
	}
	return nil
}

// pktKind is what a pkt-line, the frame of git's protocol, is.
type pktKind int

const (
	pktFlush pktKind = iota
	pktDelim
	pktEnd
	pktData
)

// pktHeader is the size of a pkt-line's header: its whole length, in hexadecimal.
const pktHeader = 4

func readPkt(r io.Reader) (pktKind, []byte, error) {
	var head [pktHeader]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, cutOff(err)
	}
	n, err := strconv.ParseUint(string(head[:]), 16, 16)
	if err != nil {
		return 0, nil, fmt.Errorf("%q is no pkt-line length", head[:])
	}
	switch n {
	case 0:
		return pktFlush, nil, nil
	case 1:
		return pktDelim, nil, nil
	case 2:
		return pktEnd, nil, nil
	case 3:
		return 0, nil, fmt.Errorf("%q is no pkt-line length", head[:])
	}
	data := make([]byte, n-pktHeader)
	if _, err := io.ReadFull(r, data); err != nil {
		return 0, nil, cutOff(err)
	}
	return pktData, data, nil
}

// cutOff is the error of an answer that ends before it says so.
func cutOff(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// packReader reads the pack out of the answer to a fetch: its "packfile" section's band 1. The pack ends at the
// section's flush; an answer that ends before it is cut off.
type packReader struct {
	r    io.Reader
	data []byte // of the current pkt-line, not yet read
	done bool
}

// start reads up to the pack.
func (p *packReader) start() error {
	for {
		kind, line, err := readPkt(p.r)
		if err != nil {
			return err
		}
		text := strings.TrimSuffix(string(line), "\n")
		switch {
		case strings.HasPrefix(text, "ERR "):
			return fmt.Errorf("the repository refuses: %q", text)
		case text == "packfile":
			return nil
		case kind == pktFlush || kind == pktEnd:
			return errors.New("the repository sends no pack")
		}
	}
}

func (p *packReader) Read(b []byte) (int, error) {
	for len(p.data) == 0 {
		if p.done {
			return 0, io.EOF
		}
		kind, line, err := readPkt(p.r)
		switch {
		case err != nil:
			return 0, err
		case kind == pktFlush:
			p.done = true
			continue
		case kind != pktData || len(line) == 0:
			return 0, errors.New("the pack is not in side-band form")
		}
		switch line[0] {
		case 1:
			p.data = line[1:]
		case 2: // progress
		case 3:
			return 0, fmt.Errorf("the repository stops: %q", line[1:])
		default:
			return 0, fmt.Errorf("the pack is in the unknown band %d", line[0])
		}
	}
	n := copy(b, p.data)
	p.data = p.data[n:]
	return n, nil
}

// gitStore is the empty repository, of this fetch alone, a pack is read in.
type gitStore struct {
	program string // the git program
	dir     string // the repository
	tmp     string // where the fetch writes
	// memory is the address space, in bytes, a git program that reads the pack may take (gitMemory); 0: no bound
	memory int64
}

// The memory git needs to read a pack is that of the objects it rebuilds: a delta's base, the delta and what it makes,
// beside the bases it keeps for the next delta. A few KB of pack can state an object of any size, and git allocates it
// before any size could be refused, so the kernel holds the bound: past it git's allocation fails and that library is
// the one that is not fetched.
const (
	// gitObjectBytes is the largest object that is read in memory: GitHub refuses a file over 100 MiB (GitHub Docs,
	// "About large files on GitHub"). A larger file stored whole is read in pieces (core.bigFileThreshold).
	gitObjectBytes = 100 << 20
	// gitObjectsHeld are a delta's base, the delta and its result.
	gitObjectsHeld = 3
	// gitBaseCacheBytes is what git keeps of the bases it has rebuilt (core.deltaBaseCacheLimit, its default).
	gitBaseCacheBytes = 96 << 20
	// gitProgramBytes is the program with its libraries and tables of the pack's objects.
	gitProgramBytes = 64 << 20
)

// gitMemory is the address space git may take to read a pack of n bytes, which it maps.
func gitMemory(n int64) int64 {
	return n + gitObjectsHeld*gitObjectBytes + gitBaseCacheBytes + gitProgramBytes
}

// limited starts its arguments after the first with the address space the first states, in KiB (POSIX sh's ulimit
// has the option -v in dash, bash and busybox alike). The arguments are the program's own: none is read as text.
const limited = `ulimit -v "$0" && exec "$@"`

// command is git with args, reading no configuration but the empty repository's own and connecting to nothing.
func (g gitStore) command(ctx context.Context, args ...string) *exec.Cmd {
	if args[0] != "init" {
		args = append([]string{"--git-dir=" + g.dir}, args...)
	}
	program := g.program
	if g.memory > 0 {
		program = "/bin/sh"
		args = append([]string{"-c", limited, strconv.FormatInt(g.memory>>10, 10), g.program,
			"-c", "core.bigFileThreshold=" + strconv.Itoa(gitObjectBytes), "-c", "core.deltaBaseCacheLimit=" + strconv.Itoa(gitBaseCacheBytes)}, args...)
	}
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = g.tmp
	cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "HOME=" + g.tmp, "GIT_ALLOW_PROTOCOL=",
		"GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C"}
	return cmd
}

// run runs git, giving its output to read (nil: it has none to give). When read fails the program is stopped.
func (g gitStore) run(ctx context.Context, stdin io.Reader, read func(io.Reader) error, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := g.command(ctx, args...)
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = stdin, &stderr
	failed := func(err error) error {
		if err == nil {
			return nil
		}
		return fmt.Errorf("git %s: %w: %q", args[0], err, strings.TrimSpace(stderr.String()))
	}
	if read == nil {
		return failed(cmd.Run())
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return failed(err)
	}
	if err := read(out); err != nil {
		cancel()
		if werr := cmd.Wait(); stderr.Len() > 0 {
			return errors.Join(err, failed(werr)) // git's own reason, when it had one
		}
		return err
	}
	return failed(cmd.Wait())
}

// verifyGit checks that the pack in the file archive holds commit and every object it reaches, each the content its
// id names, and returns the store they are read from.
func verifyGit(ctx context.Context, program, commit, archive string) (gitStore, error) {
	tmp := filepath.Dir(archive)
	program, err := exec.LookPath(program) // the shell that sets the bound is given no PATH
	if err != nil {
		return gitStore{}, err
	}
	g := gitStore{program: program, dir: filepath.Join(tmp, "repository"), tmp: tmp}
	if err := g.run(ctx, nil, nil, "init", "--quiet", "--bare", "--template=", g.dir); err != nil {
		return g, err
	}
	// The pack holds no parent of the commit: the repository states that, or the parents would be missing objects.
	if err := os.WriteFile(filepath.Join(g.dir, "shallow"), []byte(commit+"\n"), 0o644); err != nil {
		return g, err
	}
	packs := filepath.Join(g.dir, "objects", "pack")
	if err := os.MkdirAll(packs, 0o755); err != nil {
		return g, err
	}
	pack := filepath.Join(packs, "pack-fetched.pack")
	if err := os.Link(archive, pack); err != nil { // the one copy of its bytes the space counts
		return g, err
	}
	st, err := os.Stat(pack)
	if err != nil {
		return g, err
	}
	g.memory = gitMemory(st.Size())
	if err := g.run(ctx, nil, nil, "index-pack", "--strict", "--threads=1", pack); err != nil {
		return g, fmt.Errorf("the pack is not whole: %w", err)
	}
	var kind strings.Builder
	err = g.run(ctx, nil, func(r io.Reader) error { _, err := io.Copy(&kind, r); return err }, "cat-file", "-t", commit)
	if err != nil {
		return g, fmt.Errorf("the pack does not hold commit %s: %w", commit, err)
	}
	if k := strings.TrimSpace(kind.String()); k != "commit" {
		return g, fmt.Errorf("%s is a %s, not a commit", commit, k)
	}
	return g, nil
}

// gitEntry is one path of a commit's tree.
type gitEntry struct {
	mode, kind, id string
	size           int64 // of a blob
	path           string
}

// parseGitEntry reads "<mode> <type> <object> <size>\t<path>", a line of git ls-tree -r -z -l.
func parseGitEntry(line string) (gitEntry, error) {
	meta, p, ok := strings.Cut(line, "\t")
	f := strings.Fields(meta)
	if !ok || len(f) != 4 {
		return gitEntry{}, fmt.Errorf("%q is no entry of a tree", line)
	}
	e := gitEntry{mode: f[0], kind: f[1], id: f[2], path: p}
	if e.kind != "blob" {
		return e, nil
	}
	var err error
	if e.size, err = strconv.ParseInt(f[3], 10, 64); err != nil {
		return gitEntry{}, fmt.Errorf("%q states no size: %w", line, err)
	}
	return e, nil
}

const (
	gitLinkMode      = "120000" // a symbolic link
	gitSubmoduleMode = "160000" // the commit of another repository
)

// eachGitEntry gives every entry of the listing in the file at name.
func eachGitEntry(name string, give func(gitEntry) error) (err error) {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadString(0)
		if errors.Is(err, io.EOF) && line == "" {
			return nil
		}
		if err != nil {
			return cutOff(err)
		}
		e, err := parseGitEntry(strings.TrimSuffix(line, "\x00"))
		if err != nil {
			return err
		}
		if err := give(e); err != nil {
			return err
		}
	}
}

// unpackGit writes the files of commit's tree into dir (which must not exist) as data, none executable, and returns
// their bytes. A symbolic link and a submodule are not followed: each is a line of left, which the held version's
// VERIFIED states (lang.HeldVerified), so a reader that misses a file there learns why. The tree's listing and its
// files are counted against sp, the files' stated sizes before any is written.
func (g gitStore) unpackGit(ctx context.Context, commit, dir string, sp space) (n int64, left []string, err error) {
	listing, ids := filepath.Join(g.tmp, "listing"), filepath.Join(g.tmp, "ids")
	list, err := os.Create(listing)
	if err != nil {
		return 0, nil, err
	}
	var listed int64
	err = g.run(ctx, nil, func(r io.Reader) error {
		// One small pack can name more paths than any disk holds (a tree of the same tree, over and over).
		var err error
		listed, err = sp.copy(list, r)
		return err
	}, "ls-tree", "-r", "-z", "-l", "--full-tree", commit)
	if err := errors.Join(err, list.Close()); err != nil {
		return 0, nil, err
	}
	sp.left -= listed

	want, err := os.Create(ids)
	if err != nil {
		return 0, nil, err
	}
	w := bufio.NewWriter(want)
	var total int64
	err = eachGitEntry(listing, func(e gitEntry) error {
		switch {
		case strings.Contains(e.path, "\\"):
			return fmt.Errorf("%q: a path with a backslash names two different files", e.path)
		case e.mode == gitLinkMode:
			left = append(left, "link "+strconv.Quote(e.path))
			return nil
		case e.mode == gitSubmoduleMode:
			left = append(left, "submodule "+strconv.Quote(e.path)+" "+e.id)
			return nil
		case e.kind != "blob":
			return fmt.Errorf("%q is a %s", e.path, e.kind)
		}
		if total += e.size; sp.bounded && total > sp.left {
			return ErrOverBound
		}
		_, err := fmt.Fprintln(w, e.id)
		return err
	})
	if err := errors.Join(err, w.Flush(), want.Close()); err != nil {
		return 0, nil, err
	}

	asked, err := os.Open(ids)
	if err != nil {
		return 0, nil, err
	}
	defer func() { err = errors.Join(err, asked.Close()) }()
	t := newTree(dir, sp)
	err = g.run(ctx, asked, func(out io.Reader) error {
		r := bufio.NewReader(out)
		return eachGitEntry(listing, func(e gitEntry) error {
			if e.mode == gitLinkMode || e.mode == gitSubmoduleMode {
				return nil
			}
			return t.gitBlob(e, r)
		})
	}, "cat-file", "--batch")
	if err != nil {
		return t.n, nil, err
	}
	return t.n, left, os.MkdirAll(dir, 0o755) // a tree of no files is an empty source
}

// gitBlob writes the next object of git cat-file --batch's output, which must be e's, as e's file.
func (t *tree) gitBlob(e gitEntry, r *bufio.Reader) error {
	head, err := r.ReadString('\n')
	if err != nil {
		return cutOff(err)
	}
	if want := fmt.Sprintf("%s blob %d\n", e.id, e.size); head != want {
		return fmt.Errorf("%q: git gives %q, not %q", e.path, head, want)
	}
	rel, ok, err := inside(e.path, 0)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%q names no file", e.path)
	}
	if err := t.file(rel, e.path, io.LimitReader(r, e.size)); err != nil {
		return err
	}
	switch end, err := r.ReadByte(); {
	case err != nil:
		return cutOff(err)
	case end != '\n' || t.files[rel] != e.size:
		return fmt.Errorf("%q: git gives other bytes than the %d it states", e.path, e.size)
	}
	return nil
}
