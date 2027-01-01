// Package maven resolves the libraries of a Java program from the files that state them, as text: Maven's poms, with their parents,
// properties, managed versions and imported lists of versions, and Gradle's locks and version catalogs. It runs no build and fetches
// nothing: what it needs of the repository and has not been given is in its answer (Resolution.Need), and the caller asks again with it.
// A pom is a stranger's file, the checkout's as much as the repository's: its size, its depth and what it may refer to are bounded.
package maven

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
)

// The bounds of one pom: the largest of Maven Central's (spring-boot-dependencies, the AWS SDK's list) have some 200 KB and 12 levels.
const (
	maxPom   = 4 << 20
	maxDepth = 64
)

// Coord names a version of an artifact.
type Coord struct {
	Group, Artifact, Version string
}

// Module is the artifact without its version.
func (c Coord) Module() string { return c.Group + ":" + c.Artifact }

func (c Coord) String() string { return c.Module() + ":" + c.Version }

// named is what a part of a coordinate may be made of: it goes into a URL and a path.
var named = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+-]*$`)

// valid reports whether c is written out and can name a file of a repository.
func (c Coord) valid() bool {
	for _, p := range []string{c.Group, c.Artifact, c.Version} {
		if !named.MatchString(p) || strings.Contains(p, "..") {
			return false
		}
	}
	return true
}

// pom is what of a pom.xml says which libraries a project uses.
type pom struct {
	Parent *struct {
		Group    string  `xml:"groupId"`
		Artifact string  `xml:"artifactId"`
		Version  string  `xml:"version"`
		Path     *string `xml:"relativePath"`
	} `xml:"parent"`
	Group      string       `xml:"groupId"`
	Artifact   string       `xml:"artifactId"`
	Version    string       `xml:"version"`
	Packaging  string       `xml:"packaging"`
	Properties properties   `xml:"properties"`
	Deps       []dependency `xml:"dependencies>dependency"`
	Managed    []dependency `xml:"dependencyManagement>dependencies>dependency"`
	Modules    []string     `xml:"modules>module"`
	Profiles   []profile    `xml:"profiles>profile"`
}

type profile struct {
	Modules    []string     `xml:"modules>module"`
	ID         string       `xml:"id"`
	Default    string       `xml:"activation>activeByDefault"`
	Properties properties   `xml:"properties"`
	Deps       []dependency `xml:"dependencies>dependency"`
	Managed    []dependency `xml:"dependencyManagement>dependencies>dependency"`
}

type dependency struct {
	Group      string `xml:"groupId"`
	Artifact   string `xml:"artifactId"`
	Version    string `xml:"version"`
	Type       string `xml:"type"`
	Classifier string `xml:"classifier"`
	Scope      string `xml:"scope"`
	Optional   string `xml:"optional"`
	Exclusions []struct {
		Group    string `xml:"groupId"`
		Artifact string `xml:"artifactId"`
	} `xml:"exclusions>exclusion"`
}

// key is what a managed version is looked up by.
func (d *dependency) key() string {
	t := d.Type
	if t == "" {
		t = "jar"
	}
	return d.Group + ":" + d.Artifact + ":" + t + ":" + d.Classifier
}

// properties are the values of <properties>, by the name of their element.
type properties map[string]string

// UnmarshalXML reads each child element as a property.
func (p *properties) UnmarshalXML(d *xml.Decoder, _ xml.StartElement) error {
	*p = properties{}
	for {
		t, err := d.Token()
		if err != nil {
			return err
		}
		switch t := t.(type) {
		case xml.StartElement:
			var v string
			if err := d.DecodeElement(&v, &t); err != nil {
				return err
			}
			(*p)[t.Name.Local] = strings.TrimSpace(v)
		case xml.EndElement:
			return nil
		}
	}
}

// strict reads b once for what no pom needs and refuses it: a document type, which could declare entities, and a depth or a size past the
// bounds. encoding/xml resolves no entity but the five of XML itself, and opens no address.
func strict(b []byte) error {
	if len(b) > maxPom {
		return fmt.Errorf("%d bytes, more than %d", len(b), maxPom)
	}
	d := decoder(b)
	for depth := 0; ; {
		t, err := d.RawToken()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch t.(type) {
		case xml.Directive:
			return errors.New("it declares a document type")
		case xml.StartElement:
			if depth++; depth > maxDepth {
				return fmt.Errorf("elements more than %d deep", maxDepth)
			}
		case xml.EndElement:
			depth--
		}
	}
}

// decoder reads b, in UTF-8 or a single-byte encoding that poms still state: of ISO-8859-1 each byte is its character.
func decoder(b []byte) *xml.Decoder {
	d := xml.NewDecoder(bytes.NewReader(b))
	d.CharsetReader = func(charset string, in io.Reader) (io.Reader, error) {
		switch strings.ToLower(charset) {
		case "iso-8859-1", "latin1", "us-ascii", "windows-1252", "cp1252":
			raw, err := io.ReadAll(in)
			if err != nil {
				return nil, err
			}
			runes := make([]rune, len(raw))
			for i, c := range raw {
				runes[i] = rune(c)
			}
			return strings.NewReader(string(runes)), nil
		}
		return nil, fmt.Errorf("encoding %q", charset)
	}
	return d
}

// parse reads a pom.
func parse(b []byte) (*pom, error) {
	if err := strict(b); err != nil {
		return nil, err
	}
	p := &pom{}
	if err := decoder(b).Decode(p); err != nil {
		return nil, err
	}
	trim := func(ss ...*string) {
		for _, s := range ss {
			*s = strings.TrimSpace(*s)
		}
	}
	deps := func(ds []dependency) {
		for i := range ds {
			d := &ds[i]
			trim(&d.Group, &d.Artifact, &d.Version, &d.Type, &d.Classifier, &d.Scope, &d.Optional)
			for j := range d.Exclusions {
				trim(&d.Exclusions[j].Group, &d.Exclusions[j].Artifact)
			}
		}
	}
	trim(&p.Group, &p.Artifact, &p.Version, &p.Packaging)
	if p.Parent != nil {
		trim(&p.Parent.Group, &p.Parent.Artifact, &p.Parent.Version)
	}
	deps(p.Deps)
	deps(p.Managed)
	for i := range p.Profiles {
		deps(p.Profiles[i].Deps)
		deps(p.Profiles[i].Managed)
	}
	return p, nil
}

// Named are the paths in the checkout of the poms that the one at path at names: its modules and its parent. None of them leaves the
// checkout; a pom that is not read names none.
func Named(at string, b []byte) []string {
	p, err := parse(b)
	if err != nil {
		return nil
	}
	modules := p.Modules
	for _, f := range p.Profiles {
		modules = append(modules, f.Modules...)
	}
	if p.Parent != nil && p.Parent.Path != nil && strings.TrimSpace(*p.Parent.Path) != "" {
		modules = append(modules, *p.Parent.Path)
	}
	var out []string
	for _, m := range modules {
		to := path.Join(path.Dir(at), strings.TrimSpace(m))
		if path.Ext(to) != ".xml" {
			to = path.Join(to, "pom.xml")
		}
		if to != ".." && !strings.HasPrefix(to, "../") && !path.IsAbs(to) && !strings.ContainsAny(to, "\\\x00") {
			out = append(out, to)
		}
	}
	return out
}
