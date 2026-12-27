package link

import (
	"iter"
	"path"
)

// upwards yields directory dir and those above it, the nearest first: up to the root for one written from it, up to "." for any other. There is
// none for "", a directory that is not known. path.Dir gives both ends themselves again, so every climb of this package goes through here.
func upwards(dir string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for d := dir; d != ""; d = path.Dir(d) {
			if !yield(d) || d == "/" || d == "." {
				return
			}
		}
	}
}
