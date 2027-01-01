package readcmd

import (
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Flags name the generation that is read, what holding it may take and how the session is written and profiled.
type Flags struct {
	Store, Project, Repository string
	Generation                 int // 0: the latest
	Claim                      int64
	Width                      int
	JSON                       bool
	Layer                      string // a file of layers over the store (held.ReadLayers); "": none
	cpuProfile, memProfile     string
	memEvery                   time.Duration
}

// Register makes them flags of fs.
func (f *Flags) Register(fs *flag.FlagSet) {
	fs.StringVar(&f.Store, "store", "", "store root (absolute): blobs and generation pointers per project")
	fs.StringVar(&f.Project, "project", "", "project identity")
	fs.StringVar(&f.Repository, "repository", "", "repository identity")
	fs.IntVar(&f.Generation, "generation", 0, "the generation to read (a number); the latest when not given")
	fs.Int64Var(&f.Claim, "claim", 0, "memory claim in bytes the held generation is charged to")
	fs.IntVar(&f.Width, "width", 0, "CPU width")
	fs.BoolVar(&f.JSON, "json", false, "write JSON instead of text")
	fs.StringVar(&f.Layer, "layer", "", "a file that says which calls of the project are a layer over its store, so that its tables are known")
	fs.StringVar(&f.cpuProfile, "cpuprofile", "", "write a CPU profile of the session to this file")
	fs.StringVar(&f.memProfile, "memprofile", "", "write heap profiles of the session to <this>.<n> (n counts from 1), one every -memprofile-every, and <this>.final at the end (for \"why does it hold so much\" when a session is killed before it ends)")
	fs.DurationVar(&f.memEvery, "memprofile-every", 30*time.Second, "with -memprofile: how often a heap profile is written")
}

// Check refuses flags that name no generation.
func (f *Flags) Check() error {
	switch {
	case f.Store == "" || f.Project == "":
		return query.Refuse(query.InvalidArguments, errors.New("-store and -project are required"))
	case f.Repository == "":
		return query.Refuse(query.RepositoryRequired, errors.New("-repository names the repository whose generation is read"))
	case f.Generation < 0:
		return query.Refuse(query.InvalidArguments, fmt.Errorf("-generation %d: want a generation number", f.Generation))
	}
	return nil
}
