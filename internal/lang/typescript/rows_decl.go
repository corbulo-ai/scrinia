package typescript

// declRows are the rows the declaration walk translates (counted per file by kind, or by a kind's tokens for a
// context row); the header counts the rest of stage 1's.
var declRows = func() map[string][]row {
	out := map[string][]row{}
	for _, r := range table {
		if r.kind != "" && r.decl {
			out[r.kind] = append(out[r.kind], r)
		}
	}
	return out
}()

// countRows counts, for every node of the file, the declaration rows it fires.
func (s *syntax) countRows() map[uint16]int64 {
	rows := map[uint16]int64{}
	for n := nid(0); int(n) < len(s.kind); n++ {
		if s.flags[n]&nNamed == 0 {
			continue
		}
		for _, r := range declRows[s.k(n)] {
			fires := true
			for _, tok := range r.tokens {
				fires = fires && s.token(n, tok)
			}
			if fires {
				rows[r.No]++
			}
		}
	}
	return rows
}
