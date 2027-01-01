// Package javastore is the catalogue of how Java programs read and change a database through libraries: Spring Data's repositories, JPA's
// EntityManager and Query, and Spring's JdbcTemplate. java.sql itself is the JDK's (internal/catalog/stdlib says that it stores).
//
// A repository is an interface that no class of the program implements. The Java front end (lang/java, stores.go) gives each query method it
// declares the body that the library gives it, a call of RepositoryQuery.execute with the method's statement, and puts on a call of a method
// of the library's own interface the statement it sends for what the interface holds.
package javastore

import (
	_ "embed"
	"maps"
	"slices"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang/java"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"jdbctemplate", "crudrepository", "jparepository"}

// Package is the catalogue package.
var Package = &c.Package{ID: 393, Name: "javastore", Entries: entries()}

// signatures are the methods that read or change stored data, by class, each with its parameter types as javac erases them: read with javap
// from spring-data-commons 4.1.1, spring-data-jpa 4.1.1, spring-jdbc 7.0.9 and jakarta.persistence-api 3.2.0.
//
//go:embed signatures.txt
var signatures string

const (
	data = "org.springframework.data."
	jdbc = "org.springframework.jdbc.core."
)

// Repositories is what the Java front end knows Spring Data's repositories by.
func Repositories() java.Repositories {
	types := []string{data + "repository.Repository", data + "repository.reactive.ReactiveCrudRepository", data + "repository.reactive.ReactiveSortingRepository",
		data + "mongodb.repository.MongoRepository", data + "mongodb.repository.ReactiveMongoRepository", data + "r2dbc.repository.R2dbcRepository",
		data + "jdbc.repository.JdbcRepository", data + "redis.repository.RedisRepository"}
	for _, l := range strings.Split(signatures, "\n") {
		if class, ok := strings.CutPrefix(l, "class "+data); ok {
			types = append(types, data+class)
		}
	}
	inherited := map[string]bool{}
	for _, l := range strings.Split(signatures, "\n") {
		if class, ok := strings.CutPrefix(l, "class "); ok && !strings.HasPrefix(class, data) {
			break
		} else if name, _, is := strings.Cut(l, "("); is {
			inherited[name] = true
		}
	}
	return java.Repositories{Types: types, Home: data + "repository.CrudRepository", Inherited: slices.Sorted(maps.Keys(inherited)),
		Tables:   []string{"jakarta.persistence.Table", "javax.persistence.Table", data + "relational.core.mapping.Table"},
		Managers: []string{"jakarta.persistence.EntityManager", "javax.persistence.EntityManager"}, Query: data + "jpa.repository.Query", Runs: [2]string{data + "repository.query.RepositoryQuery", "execute(java.lang.Object[])"}}
}

func entries() []c.Entry {
	store := []model.LabelKind{model.LabelStore}
	text := c.Named(200, java.Statement) // no call passes 200 arguments
	out := []c.Entry{c.Rule(c.M("java:"+data+"repository.query", "RepositoryQuery", "execute(java.lang.Object[])"), c.Entry{Source: "spring-data-commons 4.1.1 org/springframework/data/repository/query/RepositoryQuery.java",
		Labels: store, Roles: []c.OperandRole{{Role: model.EffectQuery, At: text}}, Access: []c.Access{c.ByStatement(model.LabelStore, text)},
		Summary: &c.Summary{Params: 1, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}}}})}
	class := ""
	bare := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(signatures), "\n") {
		if name, ok := strings.CutPrefix(l, "class "); ok {
			class = name
			continue
		}
		dot := strings.LastIndexByte(class, '.')
		e := rule(class, l)
		e.Source, e.Labels = class+" (signatures.txt)", store
		params := uint8(0)
		if in := l[strings.IndexByte(l, '(')+1 : len(l)-1]; in != "" {
			params = uint8(strings.Count(in, ",") + 1)
		}
		if len(e.Roles) == 0 && (strings.HasPrefix(class, data) || strings.HasSuffix(class, ".EntityManager")) {
			e.Roles = []c.OperandRole{{Role: model.EffectQuery, At: text}}
		}
		add := func(pkg, recv, name string, own c.Entry, s c.Summary) {
			own.Summary = &s
			out = append(out, c.Rule(c.M("java:"+pkg, recv, name), own))
		}
		s := c.Summary{Params: params, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}}}
		pkgs := []string{class[:dot]}
		if class[:dot] == "jakarta.persistence" {
			pkgs = append(pkgs, "javax.persistence")
		}
		recvs := []string{class[dot+1:]}
		switch recvs[0] {
		case "JdbcOperations":
			recvs = append(recvs, "JdbcTemplate")
		case "NamedParameterJdbcOperations":
			recvs = append(recvs, "NamedParameterJdbcTemplate")
		case "Query":
			recvs = append(recvs, "TypedQuery")
		}
		for _, pkg := range pkgs {
			for _, recv := range recvs {
				name := strings.ReplaceAll(l, "jakarta.persistence.", pkg+".")
				add(pkg, recv, name, e, s)
				// and by its name alone, as lang/java names a call where the library is not there
				if n := name[:strings.IndexByte(name, '(')]; strings.HasPrefix(class, data) && !bare[pkg+recv+n] {
					bare[pkg+recv+n] = true
					add(pkg, recv, n, e, c.Summary{Params: 1, Variadic: true, NResults: 1, Results: s.Results})
				}
			}
		}
	}
	return out
}

// rule is what method l of class does: which way it moves data, and the text it is given.
func rule(class, l string) c.Entry {
	name := l[:strings.IndexByte(l, '(')]
	reads := false
	for _, p := range []string{"find", "get", "count", "exists", "refresh", "query"} {
		reads = reads || strings.HasPrefix(name, p)
	}
	given := (strings.HasPrefix(class, jdbc) || strings.HasPrefix(name, "create")) && strings.Contains(l, "(java.lang.String")
	several := strings.Contains(l, "(java.lang.String[]")
	dir := model.AccessWrite
	if reads {
		dir = model.AccessRead
	}
	e := c.Entry{Access: []c.Access{{Label: model.LabelStore, Form: c.AccessStated, Dir: dir}}}
	if given && !several {
		e.Roles = []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(0)}}
		if name == "execute" || strings.HasPrefix(name, "create") || strings.HasPrefix(name, "query") {
			e.Access = []c.Access{c.ByStatement(model.LabelStore, c.Arg(0))}
		}
	}
	return e
}
