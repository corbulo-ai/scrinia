package model

import "sort"

// CallableLines is the number of source lines callable row r of file fragment f spans: from the line of its
// declaration's start to the line of its end (a closure: its literal).
func CallableLines(f *FileFragment, r int) uint32 {
	if r < 0 || r >= len(f.Callables.Decl) || len(f.LineStarts) == 0 {
		return 0
	}
	d := f.Callables.Decl[r]
	if int(d) >= len(f.Decls.Site) {
		return 0
	}
	s := f.Decls.Site[d]
	if s.End <= s.Start {
		return 1
	}
	line := func(off uint32) int {
		return sort.Search(len(f.LineStarts), func(i int) bool { return f.LineStarts[i] > off }) - 1
	}
	return uint32(line(s.End-1) - line(s.Start) + 1)
}
