// A publication run's file for TestPublicationGateFlags: values asks the traversal once per start.
package memgraph

type fixtureRun struct{ gr *Graph }

func (r *fixtureRun) values(starts []uint32) error {
	for _, s := range starts {
		if _, err := r.gr.Run(nil, nil, []uint32{s}); err != nil {
			return err
		}
	}
	return nil
}

// rows reads stored rows only.
func (r *fixtureRun) rows(starts []uint32) int { return len(starts) }
