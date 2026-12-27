package golang

import (
	"maps"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// repositoryFacts is what a run stores about a fixture's repository code: its units' resolve records (imports, type
// errors, export data, demand list, counters), its files' fragments, its bodies and its units' own fragments. A
// callable's body cache key is left out: it hashes the body's inputs, the export data of the packages it imports
// among them, which a narrowed library package's necessarily differs in.
type repositoryFacts struct {
	Records map[string]*resolveRecord
	Files   map[string]*model.FileFragment
	Bodies  map[string]*model.Body
	Units   map[string]*model.UnitFragment
}

// factsOf indexes files with the held packages declared whole or narrowed and returns the repository's facts and
// every unit's type errors.
func factsOf(t *testing.T, files map[string]string, whole bool) (repositoryFacts, []string) {
	t.Helper()
	files = maps.Clone(files)
	libs := heldLibraries(t, files)
	require.NotNil(t, libs)
	libs.Whole = whole
	r := langtest.Translate(t, sharedLanguage(t).WithLibraries(libs), files, decodeRecord)
	out := repositoryFacts{Records: map[string]*resolveRecord{}, Files: map[string]*model.FileFragment{}, Bodies: r.Bodies,
		Units: map[string]*model.UnitFragment{}}
	var errs []string
	library := map[string]bool{}
	for _, rec := range r.Recs {
		for _, e := range rec.Errors {
			errs = append(errs, rec.ImportPath+": "+e.Message)
		}
		if isLibraryPath(rec.Dir) {
			library[rec.ImportPath] = true
			continue
		}
		out.Records[rec.ImportPath+" "+rec.Variant] = rec
	}
	for p, f := range r.Files {
		if !isLibraryPath(p) {
			f.Callables.CacheKey = nil
			out.Files[p] = f
		}
	}
	for _, u := range r.Units {
		if ip := u.Strings.At(u.Header.Path); !library[ip] {
			out.Units[ip] = u
		}
	}
	sort.Strings(errs)
	return out, errs
}

// requireSameRepository indexes files with the held packages narrowed and whole: nothing of any unit is a type
// error, and the repository's facts are the same in both.
func requireSameRepository(t *testing.T, files map[string]string) {
	t.Helper()
	narrow, nerrs := factsOf(t, files, false)
	whole, werrs := factsOf(t, files, true)
	require.Empty(t, werrs, "the fixture type-checks with its libraries whole")
	require.Empty(t, nerrs, "the fixture type-checks with its libraries narrowed")
	require.NotEmpty(t, whole.Records)
	require.NotEmpty(t, whole.Bodies)
	require.Equal(t, whole, narrow, "the repository's units store other facts when its libraries are narrowed")
}

// shapesLib is example.com/shapes v1.0.0: a struct, an interface, an embeddable type with a promoted method, typed
// constants of one declaration, a generic function, a function type, an alias with a method declared through it, a
// variable, and a second package (geo) whose types the first names.
var shapesLib = map[string]string{
	"go.mod": "module example.com/shapes\n\ngo 1.21\n",
	"shapes.go": `package shapes

import (
	"fmt"

	"example.com/shapes/geo"
	"example.com/shapes/internal/trace"
)

type Shape interface {
	Area() float64
	Bounds() geo.Rect
}

type Named interface {
	Shape
	fmt.Stringer
}

type Base struct {
	ID    int
	Label string
	At    geo.Point
}

func (b *Base) Describe() string { return b.Label }

func (b Base) Bounds() geo.Rect { return geo.Rect{} }

type Kind uint8

const (
	Round Kind = iota + 1
	Square
	other
)

func (k Kind) String() string { return "" }

type Visitor func(Shape) bool

type Canvas struct {
	Shapes []Shape
	Kind   Kind
	sink   *trace.Sink
}

func (c *Canvas) Add(s Shape) *Canvas { return c }

func (c *Canvas) Each(v Visitor) {}

type Board = Canvas

func (b *Board) Clear() {}

func Map[T any, U any](xs []T, f func(T) U) []U { return nil }

func Largest(xs ...Shape) Shape { return nil }

var Unit = Base{Label: "unit"}

var registry = map[string]Shape{}

func Register(name string, s Shape) { registry[name] = s }

type Renderer struct{ out *trace.Sink }

func (r *Renderer) Draw(c *Canvas) error { return nil }
`,
	"geo/geo.go": `package geo

type Point struct{ X, Y float64 }

func (p Point) Add(q Point) Point { return Point{} }

type Rect struct{ Min, Max Point }

func (r Rect) Empty() bool { return true }

type Path []Point

func Origin() Point { return Point{} }
`,
	"internal/trace/trace.go": `package trace

type Sink struct{ n int }

func (s *Sink) Emit(msg string) {}

type Level int
`,
}

// A repository that holds a library type in a field and a parameter, implements a library interface, embeds a
// library type and calls its promoted method, names a library constant and variable, instantiates a generic library
// function, passes a function of a library function type, calls a method declared through an alias of its type (Clear, on
// Board = Canvas: the alias is kept with Canvas though the repository never names it) and one of a
// type of a package it does not import (geo.Rect.Empty, through Shape.Bounds), and calls methods through values of
// the library's interface stores the same facts about its own code whether the library is declared whole or only as
// far as that code needs.
func TestNarrowedLibraryLeavesTheRepositorysFactsUnchanged(t *testing.T) {
	files := map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.25\n\nrequire example.com/shapes v1.0.0\n",
		"a/a.go": `package a

import (
	"example.com/shapes"
)

type Circle struct {
	shapes.Base
	R float64
}

func (c Circle) Area() float64 { return c.R * c.R * 3 }

type Scene struct {
	Canvas *shapes.Canvas
	Kind   shapes.Kind
}

func Build(sc *Scene, s shapes.Shape) float64 {
	c := Circle{R: 1}
	_ = c.Describe()
	sc.Canvas.Add(c).Add(s)
	sc.Canvas.Each(func(x shapes.Shape) bool { return x.Area() > 0 })
	sc.Kind = shapes.Round
	sc.Canvas.Clear()
	areas := shapes.Map([]shapes.Shape{c, s}, func(x shapes.Shape) float64 { return x.Area() })
	if shapes.Largest(c, s).Bounds().Empty() {
		return shapes.Unit.At.X
	}
	return areas[0]
}
`,
		"b/b.go": `package b

import (
	sh "example.com/shapes"
	. "example.com/shapes/geo"
)

func Total(xs []sh.Shape) (float64, Point) {
	t := 0.0
	for _, x := range xs {
		t += x.Area()
	}
	return t, Origin()
}
`,
	}
	holdFixture(files, "example.com/shapes", "v1.0.0", shapesLib)
	requireSameRepository(t, files)

	// what the narrowed run declares, read from the fixture: of shapes everything (the constant other with Round:
	// one declaration; Clear under the receiver it is declared on) but Named, registry, Register, Renderer and
	// Renderer.Draw, which nothing the repository needs names; of geo, Point and Rect with their methods and Origin (b names
	// it), not Path; trace.Sink (a field of Canvas) with its method, not Level.
	tr := translateAll(t, maps.Clone(files))
	const root = "@lib/go/example.com/shapes@v1.0.0/"
	require.Equal(t, strings.Fields("Base Base.Bounds Base.Describe Board Board.Clear Canvas Canvas.Add Canvas.Each Kind Kind.String "+
		"Largest Map Round Shape Square Unit Visitor other"), topDecls(t, tr, root+"shapes.go"))
	require.Equal(t, []string{"Origin", "Point", "Point.Add", "Rect", "Rect.Empty"}, topDecls(t, tr, root+"geo/geo.go"))
	require.Equal(t, []string{"Sink", "Sink.Emit"}, topDecls(t, tr, root+"internal/trace/trace.go"))
}
