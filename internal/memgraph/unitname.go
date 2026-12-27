package memgraph

import "fmt"

// buildUnitName is build unit u's name in the generation's manifest: its import path, configuration, variant and
// directory, as no other generation's numbering names it.
func (gr *Graph) buildUnitName(u uint32) string {
	man := &gr.g.Manifest
	us := &man.Units
	return fmt.Sprintf("%s [%s %s %s]", man.Strings.At(us.ImportPath[u]), man.Strings.At(us.Config[u]), man.Strings.At(us.Variant[u]),
		man.Strings.At(us.Dir[u]))
}
