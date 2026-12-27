// The traversal's own file: not a publication run's, and the gate leaves it alone.
package memgraph

func (g *Graph) again() { _, _ = g.Run(nil, nil, nil) }
