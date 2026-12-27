package memgraph

import "context"

// callableNames are callable c's package import path, file path and name.
func (gr *Graph) callableNames(ctx context.Context, c uint32) (pkg, file, name string, err error) {
	row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
	if err != nil {
		return "", "", "", err
	}
	if pkg, _, err = gr.g.UnitName(row.Unit); err != nil {
		return "", "", "", err
	}
	return pkg, gr.filePath(row.Unit, row.File), row.Name, nil
}

func (gr *Graph) filePath(unit, file uint32) string {
	gr.holdPaths()
	return gr.files[[2]uint32{unit, file}]
}

// rowPath is the path of manifest file row r, made once per held generation (a name predicate on a path tested a
// string built per node: question 61 on a large project allocated 39 GB in them).
func (gr *Graph) rowPath(r uint32) string {
	gr.holdPaths()
	return gr.rowPaths[r]
}

// holdPaths makes the file rows' paths once.
func (gr *Graph) holdPaths() {
	gr.filesOnce.Do(func() {
		t := &gr.g.Manifest.Files
		gr.files = make(map[[2]uint32]string, len(t.Path))
		gr.rowPaths = make([]string, len(t.Path))
		gr.pathRows = make(map[string][]uint32, len(t.Path))
		for i := range t.Path {
			p := t.Strings.At(t.Path[i])
			gr.rowPaths[i] = p
			gr.pathRows[p] = append(gr.pathRows[p], uint32(i))
			gr.files[[2]uint32{t.Unit[i], t.File[i]}] = p
		}
	})
}
