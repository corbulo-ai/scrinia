// A test of a publication run's file: tests are not publication, and the gate leaves them alone.
package memgraph

func runInTest(gr *Graph) { _, _ = gr.Run(nil, nil, nil) }
