package query

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// AskCycles is the cycles of an aggregate answer of unit edge rows (Cycles).
const AskCycles Ask = "cycles"

// CycleSpec is what Cycles reads of the unit edge rows: the file classes whose rows count (empty: every class).
type CycleSpec struct {
	Classes []string `json:"classes,omitempty"`
	// Imports: the edges are the rows whose calling class has an import declaration of the target's package (the
	// row's imported count), not the rows with call sites: units that import one another; and, inside one unit, the
	// files whose imports name one another (the file answer's file-import edges).
	Imports bool `json:"imports,omitempty"`
}

// The families and attributes of the file answer Cycles reads with Imports: each file's unit (in-unit), the
// repository files its imports name (file-import), its class, and whether its imports are recorded.
const (
	familyInUnit          = "in-unit"
	familyFileImport      = "file-import"
	attrFileClass         = "fileClass"
	attrImportsUnrecorded = "importsUnrecorded"
)

// Cycles is the strongly connected components of the unit graph an aggregate answer of the edges table states
// (AggregateSpec, AggEdges): its units are the nodes, and each row of a counted class with a call site reaching its
// target (exactly or otherwise) is an edge from its unit (keyed-by) to the unit it reaches (FamilyTarget). Each component of two or more units is one
// group node (its key the units' names, sorted, joined by " ↔ "; its count the units) with member edges to its units
// and FamilyTarget edges to the rows forming it (both ends inside it); the result are the groups, the largest first,
// then by key. Nothing is counted again: the rows are the aggregate's.
//
// A call row reaching a dispatch or fallback node names no unit: which units the call reaches is not read here, so
// the answer breaks at the calling unit (open_dispatch) and is incomplete there. The answer carries the aggregate's
// breaks and frontier and is complete only when the aggregate is and no such row counts.
//
// With Imports, files is an answer of the files with their in-unit and file-import edges: the files of one unit
// whose imports name one another (a Python, C/C++ or Rust unit holds a whole program's files, a TypeScript one may
// hold a directory's) are a cycle of that unit no unit edge states. Each component of two or more files of one unit,
// over the file-import edges between files of that unit, is one group node too (its key the files' paths, sorted,
// joined by " ↔ "; its count the files), with member edges to the unit and to its files. A file whose imports are not
// recorded (an older generation's) breaks the answer at its unit (not_modelled), never "no cycle".
func Cycles(agg, files *Section, c CycleSpec) (*Section, error) {
	agg, err := Materialized(agg)
	if err != nil {
		return nil, err
	}
	if files != nil {
		if files, err = Materialized(files); err != nil {
			return nil, err
		}
	}
	if agg.Query.Ask != AskAggregate || agg.Query.Aggregate == nil || agg.Query.Aggregate.Table != AggEdges {
		return nil, Refuse(InvalidArguments, fmt.Errorf("cycles takes an aggregate answer of the %s table", AggEdges))
	}
	if c.Imports != (files != nil) {
		return nil, Refuse(InvalidArguments, fmt.Errorf("cycles over imports takes the answer of the files, and over calls none"))
	}
	h, err := AnswerHash(agg)
	if err != nil {
		return nil, err
	}
	basis := "calls"
	if c.Imports {
		fh, err := AnswerHash(files)
		if err != nil {
			return nil, err
		}
		basis = "imports\x00" + fh
	}
	sum := sha256.Sum256([]byte(string(AskCycles) + "\x00" + h + "\x00" + strings.Join(c.Classes, ",") + "\x00" + basis))
	out := &Section{Query: Query{Ask: AskCycles, Name: string(AskCycles), Hash: hex.EncodeToString(sum[:]), Starts: []string{},
		Generation: agg.Query.Generation, Of: []string{h}}, Nodes: []Node{}, Edges: []Edge{}, Result: []string{},
		Breaks: slices.Clone(agg.Breaks), Frontier: slices.Clone(agg.Frontier), TestCodeLeftOut: agg.TestCodeLeftOut}

	byID := make(map[string]*Node, len(agg.Nodes))
	for i := range agg.Nodes {
		byID[agg.Nodes[i].ID] = &agg.Nodes[i]
	}
	from, to := map[string]string{}, map[string]string{}
	for _, e := range agg.Edges {
		switch e.Family {
		case FamilyKeyedBy:
			from[e.From] = e.To
		case FamilyTarget:
			to[e.From] = e.To
		}
	}
	adj := map[string][]string{}
	rowsOf := map[[2]string][]string{} // the rows forming each edge of the unit graph
	var units []string
	seen := map[string]bool{}
	note := func(u string) {
		if !seen[u] {
			seen[u] = true
			units = append(units, u)
		}
	}
	broken := map[string]bool{}
	for _, b := range agg.Breaks {
		broken[b.At] = true
	}
	for _, id := range agg.Result {
		row := byID[id]
		if row == nil || row.Kind != NodeGroup {
			continue
		}
		if len(c.Classes) > 0 && !slices.Contains(c.Classes, nodeAttr(row, "codeClass")) {
			continue
		}
		on, err := callsTarget(row)
		if c.Imports {
			on, err = importsTarget(row)
		}
		if err != nil {
			return nil, err
		}
		src, ok := from[id]
		if !ok {
			return nil, fmt.Errorf("cycles: unit edge row %s has no unit", id)
		}
		if !on {
			continue
		}
		dst, ok := to[id]
		if !ok {
			if c.Imports {
				continue // an import row names its target unit; a row with none is a call row's dispatch node
			}
			// a dispatch or fallback node: a call row whose units are not read here
			if !broken[src] {
				broken[src] = true
				out.Breaks = append(out.Breaks, Break{At: src, Kind: "open_dispatch", Reason: "OpenDispatch", Paths: 1, Far: FarNoneStored,
					Detail: "a call of the unit reaches a dispatch node (" + nodeAttr(row, "targetType") + " of " + nodeAttr(row, "target") +
						"): the units its candidates are in are not read here"})
			}
			continue
		}
		note(src)
		note(dst)
		if rowsOf[[2]string{src, dst}] == nil {
			adj[src] = append(adj[src], dst)
		}
		rowsOf[[2]string{src, dst}] = append(rowsOf[[2]string{src, dst}], id)
	}
	slices.Sort(units)

	type cycle struct {
		members, rows []string
		unit          string // a cycle of files: the unit holding them
		key           string
	}
	var cycles []cycle
	for _, comp := range components(units, adj) {
		in := map[string]bool{}
		names := make([]string, len(comp))
		for i, u := range comp {
			in[u] = true
			names[i] = u
			if n := byID[u]; n != nil {
				names[i] = n.Name
			}
		}
		slices.Sort(names)
		cy := cycle{members: comp, key: strings.Join(names, " ↔ ")}
		for _, u := range comp {
			for _, v := range adj[u] {
				if in[v] {
					cy.rows = append(cy.rows, rowsOf[[2]string{u, v}]...)
				}
			}
		}
		slices.Sort(cy.rows)
		cycles = append(cycles, cy)
	}

	var fileNodes map[string]*Node
	if c.Imports {
		fileNodes = make(map[string]*Node, len(files.Nodes))
		for i := range files.Nodes {
			fileNodes[files.Nodes[i].ID] = &files.Nodes[i]
		}
		unitOf := map[string]string{}
		for _, e := range files.Edges {
			if e.Family == familyInUnit {
				unitOf[e.From] = e.To
			}
		}
		counted := func(f string) bool {
			n := fileNodes[f]
			return n != nil && (len(c.Classes) == 0 || slices.Contains(c.Classes, nodeAttr(n, attrFileClass)))
		}
		for _, n := range files.Nodes {
			u, ok := unitOf[n.ID]
			if !ok || !counted(n.ID) || nodeAttr(&n, attrImportsUnrecorded) == "" || broken[u] {
				continue
			}
			broken[u] = true
			out.Breaks = append(out.Breaks, Break{At: u, Kind: "not_modelled", Reason: "NotBuilt", Paths: 1, Far: FarNoneStored,
				Detail: "the imports of " + n.Name + " are not recorded in this generation: which files of the unit import one another is not known"})
		}
		fadj := map[string][]string{}
		var fs []string
		fseen := map[string]bool{}
		for _, e := range files.Edges {
			if e.Family != familyFileImport || !counted(e.From) || !counted(e.To) {
				continue
			}
			u, ok := unitOf[e.From]
			if !ok || unitOf[e.To] != u || slices.Contains(fadj[e.From], e.To) {
				continue
			}
			fadj[e.From] = append(fadj[e.From], e.To)
			for _, f := range []string{e.From, e.To} {
				if !fseen[f] {
					fseen[f] = true
					fs = append(fs, f)
				}
			}
		}
		slices.Sort(fs)
		for _, comp := range components(fs, fadj) {
			names := make([]string, len(comp))
			for i, f := range comp {
				names[i] = fileNodes[f].Name
			}
			slices.Sort(names)
			cycles = append(cycles, cycle{members: comp, unit: unitOf[comp[0]], key: strings.Join(names, " ↔ ")})
		}
	}
	slices.SortFunc(cycles, func(a, b cycle) int {
		return cmp.Or(cmp.Compare(len(b.members), len(a.members)), cmp.Compare(a.key, b.key))
	})

	kept := map[string]bool{}
	for _, b := range out.Breaks {
		kept[b.At] = true
	}
	width := len(strconv.Itoa(len(cycles)))
	for i, cy := range cycles {
		id := fmt.Sprintf("cyc:%s:%0*d", out.Query.Hash[:16], width, i+1)
		out.Nodes = append(out.Nodes, Node{ID: id, Handle: Handle{Kind: HandleGroup, Generation: out.Query.Generation, ID: id}.String(),
			Kind: NodeGroup, Name: "cycle " + cy.key, Attrs: []Attr{{Name: GroupAttrBy, Value: "cycles"},
				{Name: GroupAttrCount, Value: strconv.Itoa(len(cy.members))}, {Name: GroupAttrKey, Value: cy.key},
				{Name: GroupAttrRank, Value: strconv.Itoa(i + 1)}}})
		out.Result = append(out.Result, id)
		members := cy.members
		if cy.unit != "" {
			members = append([]string{cy.unit}, members...)
		}
		for _, u := range members {
			kept[u] = true
			out.Edges = append(out.Edges, Edge{From: id, To: u, Kind: FamilyMember, Family: FamilyMember, Evidence: Exact})
		}
		for _, r := range cy.rows {
			kept[r] = true
			out.Edges = append(out.Edges, Edge{From: id, To: r, Kind: FamilyTarget, Family: FamilyTarget, Evidence: Exact})
		}
	}
	held := map[string]bool{}
	for _, n := range agg.Nodes {
		if kept[n.ID] {
			held[n.ID] = true
			n.Attrs = slices.Clone(n.Attrs)
			out.Nodes = append(out.Nodes, n)
		}
	}
	if files != nil {
		for _, n := range files.Nodes {
			if kept[n.ID] && !held[n.ID] {
				held[n.ID] = true
				n.Attrs = slices.Clone(n.Attrs)
				out.Nodes = append(out.Nodes, n)
			}
		}
	}
	for _, e := range agg.Edges {
		if kept[e.From] && kept[e.To] {
			out.Edges = append(out.Edges, e)
		}
	}
	out.Complete = agg.Complete && (files == nil || files.Complete) && len(out.Breaks) == len(agg.Breaks)
	if files != nil {
		out.Breaks = append(out.Breaks, files.Breaks...)
		out.Frontier = append(out.Frontier, files.Frontier...)
	}
	Order(out)
	return out, nil
}

// components are the strongly connected components of two or more nodes of the graph adj over nodes (Tarjan's,
// iteratively, in nodes' order; each component sorted).
func components(nodes []string, adj map[string][]string) [][]string {
	index, low := map[string]int{}, map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	var comps [][]string
	type frame struct {
		u string
		i int
	}
	next := 0
	for _, root := range nodes {
		if _, ok := index[root]; ok {
			continue
		}
		work := []frame{{u: root}}
		index[root], low[root] = next, next
		next++
		stack = append(stack, root)
		onStack[root] = true
		for len(work) > 0 {
			f := &work[len(work)-1]
			if f.i < len(adj[f.u]) {
				v := adj[f.u][f.i]
				f.i++
				if _, ok := index[v]; !ok {
					index[v], low[v] = next, next
					next++
					stack = append(stack, v)
					onStack[v] = true
					work = append(work, frame{u: v})
				} else if onStack[v] {
					low[f.u] = min(low[f.u], index[v])
				}
				continue
			}
			u := f.u
			work = work[:len(work)-1]
			if len(work) > 0 {
				p := work[len(work)-1].u
				low[p] = min(low[p], low[u])
			}
			if low[u] == index[u] {
				var comp []string
				for {
					w := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					onStack[w] = false
					comp = append(comp, w)
					if w == u {
						break
					}
				}
				if len(comp) > 1 {
					slices.Sort(comp)
					comps = append(comps, comp)
				}
			}
		}
	}
	return comps
}

// callsTarget reports whether unit edge row n has a call site reaching its target.
func callsTarget(n *Node) (bool, error) {
	var sites int
	for _, name := range []string{"exactSites", "dispatchSites"} {
		v, err := strconv.Atoi(nodeAttr(n, name))
		if err != nil {
			return false, fmt.Errorf("cycles: unit edge row %s: %s is %q", n.ID, name, nodeAttr(n, name))
		}
		sites += v
	}
	return sites > 0, nil
}

// importsTarget reports whether unit edge row n states an import of its target's package (its imported count).
func importsTarget(n *Node) (bool, error) {
	v, err := strconv.Atoi(nodeAttr(n, "imported"))
	if err != nil {
		return false, fmt.Errorf("cycles: unit edge row %s: imported is %q", n.ID, nodeAttr(n, "imported"))
	}
	return v > 0, nil
}

func nodeAttr(n *Node, name string) string {
	for _, a := range n.Attrs {
		if a.Name == name {
			return a.Value
		}
	}
	return ""
}
