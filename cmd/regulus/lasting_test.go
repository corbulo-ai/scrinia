package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// lasting is what the tests of the package share: it is cleaned up when all have run.
var lasting struct {
	sync.Mutex
	dirs     []string
	cleanups []func()
	programs map[string]*indexed
}

// indexed is a program that is indexed when a test first asks for it.
type indexed struct {
	once sync.Once
	held *heldfixture.Held
}

// lasts is a test whose files and cleanups are those of all.
type lasts struct{ testing.TB }

func (l lasts) TempDir() string {
	dir, err := os.MkdirTemp("", "regulus-test")
	if err != nil {
		l.Fatal(err)
	}
	lasting.Lock()
	defer lasting.Unlock()
	lasting.dirs = append(lasting.dirs, dir)
	return dir
}

func (l lasts) Cleanup(do func()) {
	lasting.Lock()
	defer lasting.Unlock()
	lasting.cleanups = append(lasting.cleanups, do)
}

// Errorf is called by a cleanup when no test runs any more that could fail.
func (l lasts) Errorf(format string, args ...any) { panic(fmt.Sprintf(format, args...)) }

func TestMain(m *testing.M) {
	code := m.Run()
	for _, do := range lasting.cleanups {
		do()
	}
	for _, dir := range lasting.dirs {
		if err := os.RemoveAll(dir); err != nil {
			panic(err)
		}
	}
	os.Exit(code)
}

// hold is the program in the language, indexed once for all tests of the package. No test changes it: each has a session of its own.
func hold(t *testing.T, language string, files map[string]string) *heldfixture.Held {
	t.Helper()
	by := heldfixture.Hold
	switch language {
	case "java":
		by = heldfixture.HoldJava
	case "ruby":
		by = heldfixture.HoldRuby
	}
	key := language + fmt.Sprint(files) // a map is printed in the order of its keys
	if strings.HasPrefix(language, "c") {
		key += os.Getenv("CPATH") // what its files include
	}
	lasting.Lock()
	if lasting.programs == nil {
		lasting.programs = map[string]*indexed{}
	}
	p := lasting.programs[key]
	if p == nil {
		p = &indexed{}
		lasting.programs[key] = p
	}
	lasting.Unlock()
	p.once.Do(func() { p.held = by(lasts{t}, files) })
	if p.held == nil {
		t.Fatal("the test that indexed the program first could not")
	}
	return p.held
}
