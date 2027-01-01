package gql_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// springData are the interfaces of the library that the program below uses, as it declares them.
var springData = map[string]string{
	"org/springframework/data/repository/Repository.java":     "package org.springframework.data.repository; public interface Repository<T, ID> {}",
	"org/springframework/data/repository/CrudRepository.java": "package org.springframework.data.repository; public interface CrudRepository<T, ID> extends Repository<T, ID> { <S extends T> S save(S e); java.util.Optional<T> findById(ID id); boolean existsById(ID id); void deleteById(ID id); long count(); Iterable<T> findAll(); }",
	"org/springframework/data/jpa/repository/Query.java":      "package org.springframework.data.jpa.repository; public @interface Query { String value() default \"\"; boolean nativeQuery() default false; }",
	"org/springframework/jdbc/core/JdbcTemplate.java":         "package org.springframework.jdbc.core; public class JdbcTemplate { public <T> T queryForObject(String q, Class<T> c) { return null; } public int update(String q, Object... a) { return 0; } }",
	"jakarta/persistence/EntityManager.java":                  "package jakarta.persistence; public interface EntityManager { void persist(Object o); <T> T find(Class<T> c, Object id); Query createQuery(String q); }",
	"jakarta/persistence/Query.java":                          "package jakarta.persistence; public interface Query { int executeUpdate(); java.util.List getResultList(); }",
}

const storesProgram = `package p;
import java.util.List;
import jakarta.persistence.EntityManager;
import org.springframework.data.jpa.repository.Query;
import org.springframework.data.repository.CrudRepository;
import org.springframework.jdbc.core.JdbcTemplate;

class Vote { String id; String cardSet; boolean confirmed; }

interface VoteRepository extends CrudRepository<Vote, String> {
  @Query("select v from Vote v where v.cardSet = ?1 and v.confirmed = true")
  List<Vote> confirmedOf(String cardSet);
  List<Vote> findByCardSetAndConfirmedIsTrue(String cardSet);
  void deleteByCardSet(String cardSet);
  @Query("update Vote v set v.confirmed = true where v.id = ?1")
  void confirm(String id);
  default String shown(Vote v) { return v.id; }
}

interface VoteFiles { List<Vote> findByCardSet(String cardSet); void save(Vote v); }

class Service {
  private final VoteRepository votes; private final EntityManager em; private final JdbcTemplate jdbc;
  Service(VoteRepository v, EntityManager e, JdbcTemplate j) { votes = v; em = e; jdbc = j; }
  List<Vote> confirmed(String s) { return votes.confirmedOf(s); }
  void stored(Vote v) { votes.save(v); }
  Object one(String id) { return votes.findById(id); }
  void gone(String id) { votes.deleteById(id); }
  void kept(Vote v) { em.persist(v); }
  Object asked() { return em.createQuery("select v from Vote v").getResultList(); }
  Object counted() { return jdbc.queryForObject("select count(*) from votes", Integer.class); }
  Object none(VoteFiles f, Vote v) { f.save(v); return f.findByCardSet(v.cardSet); }
  Object text(Vote v) { return votes.shown(v); }
  void changed(String id) { jdbc.update("update votes set confirmed = ? where id = ?", true, id); }
}
`

// TestJavaStores: what a Java program reads and changes in its database by Spring Data, JPA and JdbcTemplate is a store call, with its
// statement and the collection: the methods of a repository that only the library implements too, by @Query or by their name, and without the
// libraries those at least.
func TestJavaStores(t *testing.T) {
	files := map[string]string{"src/main/java/p/Service.java": storesProgram, "pom.xml": `<project><groupId>p</groupId><artifactId>r</artifactId><version>1</version><dependencies>
<dependency><groupId>org.springframework</groupId><artifactId>all</artifactId><version>1</version></dependency></dependencies></project>`}
	held := t.TempDir()
	javaLibrary(t, held, "org.springframework", "all", "1", springData)
	lines := strings.Split(storesProgram, "\n")
	stores := func(h *heldfixture.Held) []string {
		type list struct {
			Rows []struct {
				Place        string
				StoreTouches []struct {
					Collection struct{ Name string }
				}
			}
		}
		var got struct{ Reads, Writes list }
		askHeld(t, h, `{ reads: ops(reads: [Store]) { rows(first: 50) { place storeTouches { collection { name } } } } writes: ops(writes: [Store]) { rows(first: 50) { place storeTouches { collection { name } } } } }`, &got)
		var out []string
		for way, l := range map[string]list{"reads": got.Reads, "writes": got.Writes} {
			for _, r := range l.Rows {
				n := 0
				_, err := fmt.Sscanf(r.Place[strings.LastIndexByte(r.Place, ':')+1:], "%d", &n)
				require.NoError(t, err)
				of := ""
				for _, s := range r.StoreTouches {
					of += " " + s.Collection.Name
				}
				out = append(out, way+of+": "+strings.TrimSpace(lines[n-1]))
			}
		}
		sort.Strings(out)
		return out
	}
	// with and without the library: what the program itself declares, and what it calls of the library's interface on a repository of its own
	own := []string{
		`reads vote: @Query("select v from Vote v where v.cardSet = ?1 and v.confirmed = true")`,
		`reads vote: List<Vote> findByCardSetAndConfirmedIsTrue(String cardSet);`,
		`reads vote: Object one(String id) { return votes.findById(id); }`,
		`writes vote: @Query("update Vote v set v.confirmed = true where v.id = ?1")`,
		`writes vote: void deleteByCardSet(String cardSet);`,
		`writes vote: void gone(String id) { votes.deleteById(id); }`,
		`writes vote: void stored(Vote v) { votes.save(v); }`,
	}
	require.Equal(t, own, stores(heldfixture.HoldJava(t, files)))
	require.ElementsMatch(t, append(own,
		`reads vote: Object asked() { return em.createQuery("select v from Vote v").getResultList(); }`,
		`reads: Object asked() { return em.createQuery("select v from Vote v").getResultList(); }`, // where the query runs, whose text is the line's other call
		`reads votes: Object counted() { return jdbc.queryForObject("select count(*) from votes", Integer.class); }`,
		`writes vote: void kept(Vote v) { em.persist(v); }`,
		`writes votes: void changed(String id) { jdbc.update("update votes set confirmed = ? where id = ?", true, id); }`,
	), stores(heldfixture.HoldJavaLibraries(t, files, held)))
}

// TestJavaStores_table: a class kept in a table of another name is that table, in the statements written in the library's own language too,
// so that one table is one collection; in a statement written in SQL a name is what it says.
func TestJavaStores_table(t *testing.T) {
	h := heldfixture.HoldJava(t, map[string]string{"p/Votes.java": `package p;
import jakarta.persistence.Table;
import org.springframework.data.jpa.repository.Query;
import org.springframework.data.repository.CrudRepository;
@Table(name = "VOTES_CAST")
class Vote { String id; String cardSet; }
interface Votes extends CrudRepository<Vote, String> {
  @Query("select v from Vote v where v.cardSet = ?1") Object of(String s);
  @Query(value = "select * from Vote", nativeQuery = true) Object all();
  Object findByCardSet(String s);
}
class S { Object one(Votes v) { return v.findById("x"); } }
`})
	var got struct {
		Ops struct {
			Rows []struct {
				Place        string
				StoreTouches []struct{ Collection struct{ Name string } }
			}
		}
	}
	askHeld(t, h, `{ ops(reads: [Store]) { rows { place storeTouches { collection { name } } } } }`, &got)
	of := map[string]string{}
	for _, r := range got.Ops.Rows {
		require.Len(t, r.StoreTouches, 1, r.Place)
		of[r.Place] = r.StoreTouches[0].Collection.Name
	}
	require.Equal(t, map[string]string{"p/Votes.java:8": "votes_cast", "p/Votes.java:9": "vote", "p/Votes.java:10": "votes_cast", "p/Votes.java:12": "votes_cast"}, of)
}

// TestJavaStores_entityNotRead: a repository of a class that is not read names no collection, as the class's annotation may say another
// name than the class has. Its methods stay open.
func TestJavaStores_entityNotRead(t *testing.T) {
	var got struct {
		Collections struct {
			Complete bool
			Rows     []struct{ Name string }
		}
	}
	askGQL(t.Context(), t, languageReader(t, "java", map[string]string{"src/main/java/m/Accounts.java": `package m;

import org.springframework.data.repository.CrudRepository;
import other.Account;

interface Accounts extends CrudRepository<Account, Long> {
    Account findByName(String name);
}

class Service {
    private final Accounts accounts;

    Service(Accounts accounts) { this.accounts = accounts; }

    void remove(long id) { accounts.deleteById(id); }

    Object named(String name) { return accounts.findByName(name); }
}
`}), newSession(t), `{ collections { complete rows { name } } }`, &got)
	require.Empty(t, got.Collections.Rows)
	require.False(t, got.Collections.Complete)
}
