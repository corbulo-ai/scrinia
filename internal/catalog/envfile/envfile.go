// Package envfile is the catalogue of environment files (the .env family, format dotenv): every assignment sets the
// environment variable it names for a process that loads the file, and the family's example files document their
// variables without setting them. What a line states is stored without the text of the value, whatever the
// variable is called: which of the values is a password cannot be told from its name or its form.
package envfile

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the envfile catalogue package.
var Package = &c.Package{ID: 200, Name: "envfile", Docs: []c.DocRule{{
	Format: "dotenv",
	Match:  c.DocMatch{Names: []string{".env"}, Prefixes: []string{".env."}, Suffixes: []string{".env"}},
	// The loaders' convention: a committed example of the file the deployment provides (dotenv's README: "commit a
	// .env.example"; godotenv, motdotla/dotenv), with placeholder values.
	Example: &c.DocMatch{Suffixes: []string{".example", ".sample", ".template", ".dist"}},
	Interp:  c.InterpShell, Withheld: true,
	Entries: []c.DocEntry{{Form: c.FormMember, Role: model.KeySets, Bare: model.KeyNames, Cell: model.CellEnv}},
	Source: "github.com/joho/godotenv@v1.5.1 parser.go (KEY=VALUE, export, quotes, ${VAR} expansion); " +
		"github.com/motdotla/dotenv README (.env, .env.example); docs.docker.com/reference/cli/docker/container/run " +
		"(--env-file: a line of a name alone gives the variable no value of the file's)",
}}}
