package libfetch

import (
	"archive/zip"
	"compress/flate"
	"crypto/sha1" //nolint:gosec // what Maven and Gradle state of a file they keep: it shows that the file is whole
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/java/maven"
)

const (
	ecoMaven    = lang.MavenEcosystem
	ecoMavenPom = lang.MavenPomEcosystem
)

// The bounds of a jar and a pom. The largest jars of class files known (the AWS SDK's bundle, ICU4J) have some 100,000 classes in 500 MB.
const (
	maxClasses    = 200_000
	maxClassBytes = 16 << 20
	maxJarClasses = 2 << 30
	maxPomBytes   = 4 << 20
)

// ErrInNoFolder is that no folder has the library.
var ErrInNoFolder = errors.New("no Maven or Gradle folder on this machine has it: a build of the project fetches it")

// mavenName is what a part of a coordinate is made of: each is a part of a URL.
var mavenName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+-]*$`)

// MavenFolders are the folders in which Maven and Gradle keep what they fetched for the builds of the user whose home directory is home.
func MavenFolders(home string) []string {
	gradle := os.Getenv("GRADLE_USER_HOME")
	if gradle == "" {
		gradle = filepath.Join(home, ".gradle")
	}
	return []string{filepath.Join(home, ".m2", "repository"), filepath.Join(gradle, "caches", "modules-2")}
}

// inFolders is the file of it in the first folder that has it, and the SHA-1 that the folder states for it; "" where it states none.
// Maven keeps <group as directories>/<artifact>/<version>/<file>, the hash in a file beside it; Gradle files-2.1/<group>/<artifact>/
// <version>/<hash>/<file>.
func inFolders(folders []string, it item) (file, sum string, err error) {
	group, artifact, ok := strings.Cut(it.module, ":")
	for _, p := range []string{group, artifact, it.version} {
		if !ok || !mavenName.MatchString(p) || strings.Contains(p, "..") {
			return "", "", fmt.Errorf("%s %s@%s: no name of a library of Maven", it.eco, it.module, it.version)
		}
	}
	name := artifact + "-" + it.version + ".jar"
	if it.eco == ecoMavenPom {
		name = artifact + "-" + it.version + ".pom"
	}
	for _, f := range folders {
		at := filepath.Join(f, filepath.FromSlash(strings.ReplaceAll(group, ".", "/")), artifact, it.version, name)
		if regular(at) {
			b, err := os.ReadFile(at + ".sha1")
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", "", err
			}
			if w := strings.Fields(string(b)); len(w) > 0 {
				sum = strings.ToLower(w[0]) // some have the file's name after it
			}
			return at, sum, nil
		}
		of := filepath.Join(f, "files-2.1", group, artifact, it.version)
		hashes, err := os.ReadDir(of)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", "", err
		}
		for _, h := range hashes {
			if at := filepath.Join(of, h.Name(), name); regular(at) {
				return at, strings.Repeat("0", max(40-len(h.Name()), 0)) + h.Name(), nil // Gradle leaves out zeros at the start
			}
		}
	}
	return "", "", ErrInNoFolder
}

// newestOf writes the pom that says which version of it is the newest whose jar the folders have; none where they have no jar of it.
func newestOf(folders []string, dir string, it item) (verified, to string, n int64, err error) {
	group, artifact, _ := strings.Cut(it.module, ":")
	if it.eco != ecoMavenPom || !mavenName.MatchString(group) || !mavenName.MatchString(artifact) || strings.Contains(it.module, "..") {
		return "", "", 0, fmt.Errorf("%s %s: no name of a library of Maven", it.eco, it.module)
	}
	var have []string
	for _, f := range folders {
		for _, in := range []string{filepath.Join(f, filepath.FromSlash(strings.ReplaceAll(group, ".", "/")), artifact), filepath.Join(f, "files-2.1", group, artifact)} {
			versions, err := os.ReadDir(in)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", "", 0, err
			}
			for _, v := range versions {
				if !v.IsDir() || !mavenName.MatchString(v.Name()) {
					continue
				}
				switch _, _, err := inFolders(folders, item{eco: ecoMaven, module: it.module, version: v.Name()}); {
				case err == nil:
					have = append(have, v.Name())
				case !errors.Is(err, ErrInNoFolder):
					return "", "", 0, err
				}
			}
		}
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", "", 0, err
	}
	newest := maven.Newest(have)
	if newest == "" {
		return it.hash + "\nnot there\n", dir, 0, nil
	}
	pom := "<project><groupId>" + group + "</groupId><artifactId>" + artifact + "</artifactId><version>" + newest + "</version></project>\n"
	return it.hash + "\nthe newest here\n", dir, int64(len(pom)), os.WriteFile(filepath.Join(dir, lang.MavenPom), []byte(pom), 0o644)
}

func regular(file string) bool {
	st, err := os.Stat(file)
	return err == nil && st.Mode().IsRegular()
}

// readMaven takes one jar or pom out of the folders, which it only reads. It is checked against the SHA-256 that the program's files
// state, where they do, and against the SHA-1 that the folder states.
func readMaven(folders []string, tmp string, it item, sp space) (verified, dir string, n int64, err error) {
	archive, dir := filepath.Join(tmp, "archive"), filepath.Join(tmp, "src")
	if it.eco == ecoMavenPom {
		sp = atMost(sp, maxPomBytes)
	}
	if it.version == lang.MavenAnyVersion {
		return newestOf(folders, dir, it)
	}
	file, sum, err := inFolders(folders, it)
	if errors.Is(err, ErrInNoFolder) && it.eco == ecoMavenPom { // held as an answer, so that the plan goes on without it
		return it.hash + "\nnot there\n", dir, 0, os.Mkdir(dir, 0o755)
	}
	if err != nil {
		return "", "", 0, err
	}
	if err := copyOf(file, archive, sp); err != nil { // a build may be writing there
		return "", "", 0, fmt.Errorf("%s: %w", file, err)
	}
	line, err := verifyMaven(it, archive, sum)
	if err != nil {
		return "", "", 0, fmt.Errorf("%s: %w", file, err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", "", 0, err
	}
	to := filepath.Join(dir, lang.MavenClasses)
	if it.eco == ecoMavenPom {
		to = filepath.Join(dir, lang.MavenPom)
		err = os.Rename(archive, to)
	} else {
		var newer int
		if newer, err = classesOf(archive, to); newer > 0 {
			line += "newer classes " + strconv.Itoa(newer) + "\n"
		}
	}
	if err != nil {
		return "", "", 0, err
	}
	st, err := os.Stat(to)
	if err != nil {
		return "", "", 0, err
	}
	return line, dir, st.Size(), nil
}

// copyOf writes the file at from, no larger than sp leaves, to a new one at to.
func copyOf(from, to string, sp space) (err error) {
	r, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	w, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = sp.copy(w, r)
	return errors.Join(err, w.Close())
}

// ForgetMaven removes from held what a build may have changed in the folders since: that a pom is not there, which version is the newest, and
// every SNAPSHOT.
func ForgetMaven(held string) error {
	poms, err := filepath.Glob(filepath.Join(held, ecoMavenPom, "*", "@v", "*"))
	if err != nil {
		return err
	}
	jars, err := filepath.Glob(filepath.Join(held, ecoMaven, "*", "@v", "*-SNAPSHOT"))
	if err != nil {
		return err
	}
	for _, p := range append(poms, jars...) {
		if !strings.HasSuffix(p, "-SNAPSHOT") && filepath.Base(p) != lang.MavenAnyVersion && regular(filepath.Join(p, lang.MavenPom)) {
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			return err
		}
	}
	return nil
}

// atMost is sp with no more than n bytes left of it.
func atMost(sp space, n int64) space {
	if !sp.bounded || sp.left > n {
		return space{bounded: true, left: n}
	}
	return sp
}

// verifyMaven checks the archive and returns the lines that state by what. want is its SHA-1; "" where none is stated.
func verifyMaven(it item, archive, want string) (string, error) {
	got, err := fileDigest(archive, sha1.New()) //nolint:gosec // see the import
	if err != nil {
		return "", err
	}
	if want != "" && hex.EncodeToString(got) != want {
		return "", fmt.Errorf("its SHA-1 is %x, and the folder states %q", got, want)
	}
	strong, err := fileDigest(archive, sha256.New())
	if err != nil {
		return "", err
	}
	if it.hash != lang.MavenFolderHash && it.hash != "sha256:"+hex.EncodeToString(strong) {
		return "", fmt.Errorf("its SHA-256 is %x, the program's files state %s", strong, it.hash)
	}
	return it.hash + "\nsha256:" + hex.EncodeToString(strong) + "\n", nil
}

// versioned is the directory of a jar with the classes for one release and later (the multi-release jar, JEP 238).
var versioned = regexp.MustCompile(`^META-INF/versions/([0-9]{1,4})/(.+)$`)

// classesOf writes the class files of the jar at from into a new zip at to, those for the newest release that is read in place of the
// others. Nothing else of a jar is kept: javac starts a plugin that META-INF/services of its class path names, and follows the manifest's
// Class-Path to other files. No entry is written to a path of its own. newer counts the classes left out because a later Java made them.
func classesOf(from, to string) (newer int, err error) {
	z, err := zip.OpenReader(from)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, z.Close()) }()
	type class struct {
		f       *zip.File
		release int
	}
	classes := map[string]class{}
	const java = lang.MaxClassVersion - 44 // JVMS 4.1: Java 1.1 is 45
	for _, f := range z.File {
		name, release := f.Name, 0
		if m := versioned.FindStringSubmatch(name); m != nil {
			if release, err = strconv.Atoi(m[1]); err != nil {
				return 0, err
			}
			name = m[2]
		}
		if !strings.HasSuffix(name, ".class") || !f.Mode().IsRegular() || release > java || strings.HasPrefix(name, "META-INF/") || name == "module-info.class" {
			continue
		}
		if rel, ok, err := inside(name, 0); err != nil || !ok || rel != name {
			return 0, fmt.Errorf("entry %q is no path of a class", f.Name)
		}
		if had, ok := classes[name]; !ok || release > had.release {
			classes[name] = class{f, release}
		}
		if len(classes) > maxClasses {
			return 0, fmt.Errorf("more than %d classes", maxClasses)
		}
	}
	names := make([]string, 0, len(classes))
	for n := range classes {
		names = append(names, n)
	}
	slices.Sort(names)
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	w := zip.NewWriter(out)
	w.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestSpeed) })
	var all int64
	for _, n := range names {
		b, err := classBytes(classes[n].f)
		if err != nil {
			return 0, fmt.Errorf("entry %q: %w", classes[n].f.Name, err)
		}
		if all += int64(len(b)); all > maxJarClasses {
			return 0, fmt.Errorf("more than %d bytes of classes", int64(maxJarClasses))
		}
		if binary.BigEndian.Uint16(b[6:8]) > lang.MaxClassVersion {
			newer++
			continue
		}
		e, err := w.Create(n)
		if err != nil {
			return 0, err
		}
		if _, err := e.Write(b); err != nil {
			return 0, err
		}
	}
	return newer, w.Close()
}

// classBytes is the class file that an entry holds, whatever length the jar says it has.
func classBytes(f *zip.File) (b []byte, err error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	b, err = io.ReadAll(io.LimitReader(r, maxClassBytes+1))
	switch {
	case err != nil:
		return nil, err
	case len(b) > maxClassBytes:
		return nil, fmt.Errorf("more than %d bytes", maxClassBytes)
	case len(b) < 8 || binary.BigEndian.Uint32(b) != 0xCAFEBABE:
		return nil, errors.New("it is no class file")
	}
	return b, nil
}
