package ruby

import (
	_ "embed" // coreList
	"fmt"
	"strings"
)

//go:embed core.txt
var coreList string

// core is what the pinned interpreter defines before any library is required (core.rb wrote it): its top-level
// classes and modules, the methods every object answers (with the module defining each), the methods nil answers, and the
// constants holding other objects (ENV, ARGV).
type core struct {
	consts map[string]string // a top-level constant's class or module, by the name Ruby gives it (Mutex: Thread::Mutex)
	object map[string]string // a method every object answers: its owner (Kernel, BasicObject)
	nil    map[string]bool
	values map[string]string // a top-level constant holding an object that is no class or module: its class
}

func readCore() (*core, error) {
	c := &core{consts: map[string]string{}, object: map[string]string{}, nil: map[string]bool{}, values: map[string]string{}}
	for _, line := range strings.Split(coreList, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		switch {
		case f[0] == "const" && len(f) == 2:
			c.consts[f[1]] = f[1]
		case f[0] == "const" && len(f) == 3:
			c.consts[f[1]] = f[2]
		case f[0] == "object" && len(f) == 3:
			c.object[f[1]] = f[2]
		case f[0] == "value" && len(f) == 3:
			c.values[f[1]] = f[2]
		case f[0] == "nil" && len(f) == 2:
			c.nil[f[1]] = true
		default:
			return nil, fmt.Errorf("core list line %q", line)
		}
	}
	return c, nil
}
