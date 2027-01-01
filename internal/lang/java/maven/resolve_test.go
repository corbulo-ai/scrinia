package maven

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// repository answers from poms by coordinate; a name that begins with "private" is not there, and any other is not known yet.
func repository(poms map[string]string) Repository {
	return func(c Coord) ([]byte, string, bool) {
		if p, ok := poms[c.String()]; ok {
			return []byte(p), "", true
		}
		if strings.HasPrefix(c.Group, "private") {
			return nil, "Maven Central does not have it", true
		}
		return nil, "", false
	}
}

func names(r *Resolution) (out []string) {
	for _, l := range r.Libraries {
		out = append(out, l.String())
	}
	return out
}

func why(r *Resolution) string {
	var b strings.Builder
	for _, u := range r.Unresolved {
		b.WriteString(u.Name + ": " + u.Why + "\n")
	}
	return b.String()
}

const leaf = `<project><groupId>%g</groupId><artifactId>%a</artifactId><version>%v</version></project>`

func leafOf(g, a, v string) string {
	return strings.NewReplacer("%g", g, "%a", a, "%v", v).Replace(leaf)
}

// TestResolve_maven: versions from a parent of the checkout, a property, a list of the repository and its parent; what a library needs
// itself; an exclusion; scopes; a module of the program; the nearest version.
func TestResolve_maven(t *testing.T) {
	files := map[string][]byte{"pom.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0"><groupId>p</groupId><artifactId>root</artifactId><version>1</version><packaging>pom</packaging>
<properties><guava.version>33.4.0-jre</guava.version><v>${guava.version}</v></properties>
<dependencyManagement><dependencies>
 <dependency><groupId>com.google.guava</groupId><artifactId>guava</artifactId><version>${v}</version></dependency>
 <dependency><groupId>org.b</groupId><artifactId>bom</artifactId><version>2</version><type>pom</type><scope>import</scope></dependency>
</dependencies></dependencyManagement></project>`),
		"a/pom.xml": []byte(`<project><parent><groupId>p</groupId><artifactId>root</artifactId><version>1</version></parent><artifactId>a</artifactId>
<dependencies>
 <dependency><groupId>p</groupId><artifactId>b</artifactId><version>${project.version}</version></dependency>
 <dependency><groupId>com.google.guava</groupId><artifactId>guava</artifactId></dependency>
 <dependency><groupId>org.b</groupId><artifactId>core</artifactId><exclusions><exclusion><groupId>org.x</groupId><artifactId>*</artifactId></exclusion></exclusions></dependency>
 <dependency><groupId>org.t</groupId><artifactId>junit</artifactId><version>5</version><scope>test</scope></dependency>
 <dependency><groupId>private.corp</groupId><artifactId>secret</artifactId><version>1</version></dependency>
 <dependency><groupId>org.r</groupId><artifactId>range</artifactId><version>[1,2)</version></dependency>
</dependencies></project>`),
		"b/pom.xml": []byte(`<project><parent><groupId>p</groupId><artifactId>root</artifactId><version>1</version></parent><artifactId>b</artifactId>
<dependencies><dependency><groupId>org.l</groupId><artifactId>log</artifactId><version>[1.5]</version></dependency></dependencies></project>`)}
	poms := map[string]string{
		"com.google.guava:guava:33.4.0-jre": leafOf("com.google.guava", "guava", "33.4.0-jre"),
		"org.b:bom:2": `<project><parent><groupId>org.b</groupId><artifactId>up</artifactId><version>9</version></parent><artifactId>bom</artifactId><version>2</version>
<dependencyManagement><dependencies><dependency><groupId>org.b</groupId><artifactId>core</artifactId><version>${core}</version></dependency></dependencies></dependencyManagement></project>`,
		"org.b:up:9": `<project><groupId>org.b</groupId><artifactId>up</artifactId><version>9</version><properties><core>2.1</core></properties></project>`,
		"org.b:core:2.1": `<project><groupId>org.b</groupId><artifactId>core</artifactId><version>2.1</version><dependencies>
<dependency><groupId>org.x</groupId><artifactId>gone</artifactId><version>1</version></dependency>
<dependency><groupId>org.o</groupId><artifactId>maybe</artifactId><version>1</version><optional>true</optional></dependency>
<dependency><groupId>org.l</groupId><artifactId>log</artifactId><version>1.4</version></dependency>
<dependency><groupId>org.n</groupId><artifactId>next</artifactId><version>3</version></dependency></dependencies></project>`,
		"org.l:log:1.5": leafOf("org.l", "log", "1.5"), "org.l:log:1.4": leafOf("org.l", "log", "1.4"),
	}
	r := Resolve(files, repository(poms))
	require.Equal(t, []Coord{{"org.n", "next", "3"}}, r.Need) // asked for, and the rest is there already
	poms["org.n:next:3"] = leafOf("org.n", "next", "3")
	r = Resolve(files, repository(poms))
	require.Empty(t, r.Need)
	got := names(r)
	slices.Sort(got)
	require.Equal(t, []string{"com.google.guava:guava:33.4.0-jre", "org.b:core:2.1", "org.l:log:1.5", "org.n:next:3", "private.corp:secret:1"}, got)
	require.Contains(t, why(r), "private.corp:secret:1: Maven Central does not have it")
	require.Contains(t, why(r), `org.r:range: its version "[1,2)" is not written out`)
}

// TestResolve_strangersFiles: a pom that declares entities or a document type, that is too deep or its own parent is named, and the rest read.
func TestResolve_strangersFiles(t *testing.T) {
	good := `<project><groupId>p</groupId><artifactId>good</artifactId><version>1</version><dependencies><dependency><groupId>g</groupId><artifactId>a</artifactId><version>1</version></dependency></dependencies></project>`
	repo := repository(map[string]string{"g:a:1": leafOf("g", "a", "1"),
		"g:loop:1": `<project><parent><groupId>g</groupId><artifactId>loop</artifactId><version>1</version></parent><artifactId>loop</artifactId></project>`})
	for name, c := range map[string]struct{ pom, says string }{
		"an entity from outside": {`<!DOCTYPE project [<!ENTITY x SYSTEM "file:///etc/passwd">]><project><artifactId>&x;</artifactId></project>`, "it declares a document type"},
		"a name of no entity":    {`<project><artifactId>&x;</artifactId></project>`, "it is not read"},
		"too deep":               {strings.Repeat("<a>", 100) + strings.Repeat("</a>", 100), "more than 64 deep"},
		"too long":               {"<project><!--" + strings.Repeat("x", maxPom) + "--></project>", "bytes, more than"},
		"its own parent":         {`<project><parent><groupId>g</groupId><artifactId>loop</artifactId><version>1</version></parent><artifactId>x</artifactId></project>`, "its own parent"},
		"a path as a version": {`<project><groupId>p</groupId><artifactId>x</artifactId><version>1</version><dependencies><dependency><groupId>g</groupId><artifactId>b</artifactId><version>../../x</version></dependency></dependencies></project>`,
			"is not written out"},
		"a property of itself": {`<project><groupId>p</groupId><artifactId>x</artifactId><version>1</version><properties><v>${v}</v></properties><dependencies><dependency><groupId>g</groupId><artifactId>b</artifactId><version>${v}</version></dependency></dependencies></project>`,
			"is not written out"},
	} {
		t.Run(name, func(t *testing.T) {
			r := Resolve(map[string][]byte{"x/pom.xml": []byte(c.pom), "good/pom.xml": []byte(good)}, repo)
			require.Contains(t, why(r), c.says)
			require.Equal(t, []string{"g:a:1"}, names(r))
		})
	}
}

// TestResolve_gradle: the locks of Gradle and of Nebula, and a catalog where there is no lock; the hashes of verification-metadata.xml.
func TestResolve_gradle(t *testing.T) {
	r := Resolve(map[string][]byte{"gradle.lockfile": []byte("# a comment\ncom.g:a:1.2=compileClasspath,runtimeClasspath\ncom.g:t:1=testCompileClasspath\nempty=annotationProcessor\n"),
		"core/dependencies.lock":           []byte(`{"compileClasspath":{"com.g:b":{"locked":"2.0"},"com.g:a":{"locked":"1.10"},"p:own":{"project":true}},"testCompileClasspath":{"com.g:u":{"locked":"1"}}}`),
		"gradle/verification-metadata.xml": []byte(`<verification-metadata><components><component group="com.g" name="b" version="2.0"><artifact name="b-2.0.jar"><sha256 value="AB" origin="x"/></artifact></component></components></verification-metadata>`),
		"gradle/libs.versions.toml":        []byte("[libraries]\nz = \"com.g:z:1\"\n")}, repository(nil))
	got := names(r)
	slices.Sort(got)
	require.Equal(t, []string{"com.g:a:1.10", "com.g:b:2.0"}, got)
	require.Equal(t, "sha256:ab", r.Libraries[slices.IndexFunc(r.Libraries, func(l Library) bool { return l.Artifact == "b" })].Hash)
	require.Contains(t, why(r), "com.g:a:1.2: 1.10 is read for all modules")

	r = Resolve(map[string][]byte{"gradle/libs.versions.toml": []byte("[versions]\nv = \"3\"\n[libraries]\nz = \"com.g:z:1\"\ny = { module = \"com.g:y\", version.ref = \"v\" }\nx = { group = \"com.g\", name = \"x\" }\n")},
		repository(map[string]string{"com.g:z:1": leafOf("com.g", "z", "1"), "com.g:y:3": leafOf("com.g", "y", "3")}))
	require.Equal(t, []string{"com.g:z:1", "com.g:y:3"}, names(r))
	require.Contains(t, why(r), "libs.versions.toml x: its version is not written out there")
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct{ low, high string }{{"1.2", "1.10"}, {"2.0-rc1", "2.0"}, {"33.3.1-jre", "33.4.0-jre"}, {"1", "1.1"}, {"2.0.0-M24", "2.0.0"}} {
		require.Negative(t, compareVersions(c.low, c.high), c)
		require.Positive(t, compareVersions(c.high, c.low), c)
	}
	require.Zero(t, compareVersions("1.0", "1"))
	require.Zero(t, compareVersions("4.1.0.Final", "4.1.0"))
}
