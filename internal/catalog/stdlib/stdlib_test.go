package stdlib

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestDeclares: what a language brings along is told by the names the graph gives it, and a library that is not of it is not.
func TestDeclares(t *testing.T) {
	for _, of := range []struct {
		language, key string
		want          bool
	}{
		{"Python", "py:builtins.sorted", true},
		{"Python", "py:xml.etree.ElementTree.parse", true},
		{"Python", "py:django.db.models.Model.delete", false},
		{"Java", "java:java.util.List.add", true},
		{"Java", "java:javax.persistence.EntityManager.remove", false},
		{"Ruby", "ruby.Array.join", true},
		{"Ruby", "ruby.#<Class:Net::HTTP>.get", true},
		{"Ruby", "ruby.#<Class:SecureRandom>.hex", true},
		{"Ruby", "ruby.Redis.set", false},
		{"Ruby", "ruby.#<Class:Sequel>.connect", false},
		{"Ruby", "ruby.ActiveRecord::Base.destroy", false},
		{"Rust", "core.str::trim", true},
		{"Rust", "sqlx-core.query::query", false},
		{"C/C++", "c++.std::vector.size", true},
		{"C/C++", "c.orm_delete", false},
		{"Go", "error.Error", true},
		{"Go", "core.Delete", false}, // a module of that name: only Rust has it from the language
		{"TypeScript/JavaScript", "npm:kysely.sql", false},
	} {
		require.Equal(t, of.want, Declares(of.language, of.key), "%s %s", of.language, of.key)
	}
}

// TestReaches: a part of a standard library that does more than compute says what, and one that computes nothing.
func TestReaches(t *testing.T) {
	for key, want := range map[string][]model.LabelKind{
		"py:json.loads":         nil,
		"py:urllib.parse.quote": nil,
		"py:os.path.join":       nil,
		"py:smtplib.SMTP":       {model.LabelNetwork},
		"py:asyncio.AbstractEventLoop.create_connection": {model.LabelNetwork},
		"py:asyncio.AbstractEventLoop.create_task":       nil,
		"py:os.remove":                               {model.LabelFile},
		"py:os.system":                               {model.LabelProcExec},
		"py:sqlite3.Connection.backup":               {model.LabelStore},
		"java:java.net.URI.create(java.lang.String)": nil,
		"java:java.net.URL.openStream()":             {model.LabelNetwork},
		"java:java.sql.Statement.addBatch":           {model.LabelStore},
		"ruby.#<Class:Net::HTTP>.get":                {model.LabelNetwork},
		"ruby.PStore.transaction":                    {model.LabelStore},
		"ruby.String.upcase":                         nil,
		"c++.std::filesystem::remove":                {model.LabelFile},
	} {
		require.Equal(t, want, Reaches(key), key)
	}
}

// TestPlain: a library that was read for it is known by its packages, and one whose name begins so is not.
func TestPlain(t *testing.T) {
	require.True(t, Plain("google.golang.org/protobuf/proto.Clone"))
	require.True(t, Plain("github.com/pkg/errors.Wrap"))
	require.False(t, Plain("github.com/pkg/errorsdb.Save"))
	require.False(t, Plain("gorm.io/gorm.DB.Delete"))
}
