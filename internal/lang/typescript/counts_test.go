package typescript

// counts are a resolve unit's counters by key.
type counts map[string]int64

func decodeCounts(out []byte) (counts, error) {
	r, err := viewRecord(out)
	if err != nil {
		return nil, err
	}
	c := counts{}
	for k := range r.Counts.Key {
		key, err := r.str(r.Counts.Key[k])
		if err != nil {
			return nil, err
		}
		c[key] += r.Counts.N[k]
	}
	return c, nil
}
