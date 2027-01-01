package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSpringKeys: a parameter of a Spring handler goes by the name its annotation states, not by its own.
func TestSpringKeys(t *testing.T) {
	t.Parallel()
	files := map[string]string{"m/A.java": `package m;
import org.springframework.web.bind.annotation.*;
@RestController
public class A {
  static void sink(Object o) {}
  static String find(String id) { return id; }
  @GetMapping("/a/{id}") public String a(@PathVariable String id, @RequestParam("other") String o, @RequestHeader(name = "X-Org") String org) {
    sink(id);
    sink(o);
    sink(org);
    find(o);
    return find(id);
  }
}
`}
	require.Equal(t, map[string][]string{"sink(id);": {"id"}, "sink(o);": {"other"}, "sink(org);": {"X-Org"}}, keysOf(t, "java", files))
	rows, _ := twiceIn(t, "java", files)
	require.Equal(t, []string{"find(o); [other] in front 0 of 1: return find(id); [id]"}, rows)
}
