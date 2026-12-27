// impact <repo> <out.json> [patterns...]: for each non-test function of the repository, the repository's own non-test functions that
// reach it by calls, by class-hierarchy analysis and by variable-type analysis. Targets with 25 to 150 callers, five calls
// away or more, are kept where the broad analysis finds at most half as many again as the narrow one.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"golang.org/x/tools/go/callgraph"
	"golang.org/x/tools/go/callgraph/cha"
	"golang.org/x/tools/go/callgraph/vta"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

type target struct {
	Name, Place string
	Depth       int
	Files       int
	Callers     []string // by variable-type analysis: must be found
	May         []string // by class-hierarchy analysis: may be
}

func main() {
	root := os.Args[1] + "/"
	pats := os.Args[3:]
	if len(pats) == 0 {
		pats = []string{"./..."}
	}
	ps, err := packages.Load(&packages.Config{Dir: root, Mode: packages.LoadAllSyntax}, pats...)
	if err != nil {
		panic(err)
	}
	errs := 0
	packages.Visit(ps, nil, func(p *packages.Package) {
		errs += len(p.Errors)
		for _, e := range p.Errors {
			fmt.Fprintln(os.Stderr, e)
		}
	})
	fmt.Fprintln(os.Stderr, "packages", len(ps), "errors", errs)
	prog, _ := ssautil.AllPackages(ps, ssa.InstantiateGenerics)
	prog.Build()
	all := ssautil.AllFunctions(prog)
	c := cha.CallGraph(prog)
	v := vta.CallGraph(all, c)
	place := func(f *ssa.Function) string {
		for f.Parent() != nil {
			f = f.Parent()
		}
		if f.Origin() != nil {
			f = f.Origin()
		}
		if f.Synthetic != "" || !f.Pos().IsValid() {
			return ""
		}
		q := prog.Fset.Position(f.Pos())
		if !strings.HasPrefix(q.Filename, root) || strings.HasSuffix(q.Filename, "_test.go") {
			return ""
		}
		return fmt.Sprintf("%s:%d", strings.TrimPrefix(q.Filename, root), q.Line)
	}
	through := os.Getenv("THROUGH") != "" // one target, its place: also through the code of libraries
	up := func(g *callgraph.Graph, f *ssa.Function, limit int) (map[string]bool, int) {
		out := map[string]bool{}
		n := g.Nodes[f]
		if n == nil {
			return out, 0
		}
		dist := map[*callgraph.Node]int{n: 0}
		depth := 0
		for q := []*callgraph.Node{n}; len(q) > 0; q = q[1:] {
			x := q[0]
			for _, e := range x.In {
				y := e.Caller
				if _, ok := dist[y]; ok {
					continue
				}
				dist[y] = dist[x] + 1
				depth = max(depth, dist[y])
				p := place(y.Func)
				if !through && p == "" && (y.Func.Synthetic == "" || y.Func.Pkg != nil && !strings.HasPrefix(prog.Fset.Position(y.Func.Pos()).Filename, root)) {
					continue // a library's own code: only calls the repository writes are followed
				}
				if p != "" {
					out[p] = true
				}
				if len(out) > limit {
					return nil, 0
				}
				q = append(q, y)
			}
		}
		delete(out, place(f))
		return out, depth
	}
	if through {
		for f := range all {
			if place(f) == os.Getenv("THROUGH") && f.Parent() == nil {
				b, _ := up(v, f, 1<<30)
				a, _ := up(c, f, 1<<30)
				t := target{Name: f.RelString(nil), Place: place(f)}
				for x := range b {
					t.Callers = append(t.Callers, x)
				}
				fmt.Println(t.Name, "by types", len(b), "by hierarchy", len(a))
				j, _ := json.Marshal(t)
				if err := os.WriteFile(os.Args[2], j, 0o644); err != nil {
					panic(err)
				}
				return
			}
		}
		panic("no such target")
	}
	var res []target
	for f := range all {
		p := place(f)
		if p == "" || f.Parent() != nil || f.Origin() != nil {
			continue
		}
		b, d := up(v, f, 150)
		if len(b) < 25 || d < 5 {
			continue
		}
		a, _ := up(c, f, len(b)*3/2)
		if a == nil {
			continue
		}
		t := target{Name: f.RelString(nil), Place: p, Depth: d}
		files := map[string]bool{}
		for x := range b {
			t.Callers = append(t.Callers, x)
			files[x[:strings.LastIndexByte(x, ':')]] = true
		}
		for x := range a {
			t.May = append(t.May, x)
		}
		sort.Strings(t.May)
		t.Files = len(files)
		sort.Strings(t.Callers)
		res = append(res, t)
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Place < res[j].Place })
	b, _ := json.MarshalIndent(res, "", " ")
	if err := os.WriteFile(os.Args[2], b, 0o644); err != nil {
		panic(err)
	}
	fmt.Println("targets", len(res))
}
