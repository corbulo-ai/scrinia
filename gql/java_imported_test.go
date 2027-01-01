package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

const javaChecked = `package p;
import static com.google.common.base.Preconditions.checkArgument;
import static com.google.common.base.Preconditions.checkNotNull;
import com.google.common.base.Preconditions;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import java.util.Objects;
public class Store {
  private static final Logger LOGGER = LoggerFactory.getLogger(Store.class);
  private final String name;
  Store(String name) { this.name = checkNotNull(name); }
  int at(int[] all, int i) {
    checkArgument(i < all.length, "no such place: %s", i);
    return all[i];
  }
  void both(String a, String b) {
    checkNotNull(a);
    Objects.requireNonNull(b);
    Preconditions.checkState(a.length() > 3);
    LOGGER.info("both {}", a);
    use(a + b);
  }
  void use(String s) {}
}
`

// TestJavaImportedByName: a call of a library that is not there is named where the file's imports name it, and has the rule of that name.
func TestJavaImportedByName(t *testing.T) {
	h := heldfixture.HoldJava(t, map[string]string{"p/Store.java": javaChecked})
	for callee, n := range map[string]int{"java:com.google.common.base.Preconditions.checkArgument": 1, "java:com.google.common.base.Preconditions.checkNotNull": 2,
		"java:com.google.common.base.Preconditions.checkState": 1, "java:org.slf4j.LoggerFactory.getLogger": 1, "java:org.slf4j.Logger.info": 1} {
		require.Len(t, opsAt(t, h, `callee: ["`+callee+`"], op: [Call], match: Exact`), n, callee)
	}
	require.Equal(t, []string{"p/Store.java:20"}, opsAt(t, h, `effect: [Log]`))
	require.Empty(t, opsAt(t, h, `op: [OpaqueCall]`))
	var none struct{ Ops listed }
	askHeld(t, h, `{ ops(effect: [File, Network, Store, ProcExec]) `+listFields+` }`, &none)
	require.NotContains(t, none.Ops.gaps(t), "OutsideCode")
}

// TestJavaCheckedIsGuarded: after a check that throws, its condition guards what follows.
func TestJavaCheckedIsGuarded(t *testing.T) {
	h := heldfixture.HoldJava(t, map[string]string{"p/Store.java": javaChecked})
	var got struct {
		Ops struct {
			Rows []struct {
				Place  string
				Guards struct {
					Total int
					Rows  []struct{ Place, Operator string }
				}
			}
		}
	}
	askHeld(t, h, `{ ops(mayPanic: [IndexRange]) { rows { place guards(kind: Bounds) { total rows { place operator } } } } }`, &got)
	require.Len(t, got.Ops.Rows, 1)
	require.Equal(t, 1, got.Ops.Rows[0].Guards.Total)
	require.Equal(t, "Lt", got.Ops.Rows[0].Guards.Rows[0].Operator)
	askHeld(t, h, `{ ops(callee: ["Store.use"], op: [Call]) { rows { place guards { total rows { place operator } } } } }`, &got)
	places := map[string]bool{}
	for _, g := range got.Ops.Rows[0].Guards.Rows {
		places[g.Place] = true
	}
	require.Equal(t, map[string]bool{"p/Store.java:17": true, "p/Store.java:18": true, "p/Store.java:19": true}, places)
}

// TestJavaImportedIsNotCertain: a class with a supertype that is not there may have the method from it, and a class of the program that is a
// logger may run for a call of one.
func TestJavaImportedIsNotCertain(t *testing.T) {
	h := heldfixture.HoldJava(t, map[string]string{"p/A.java": `package p;
import static com.google.common.base.Preconditions.checkState;
import org.slf4j.Logger;
import com.lib.Base;
class A extends Base { void f() { checkState(true); } }
abstract class Mine implements Logger { void g(Logger l) { l.info("x"); } }
`})
	require.ElementsMatch(t, []string{"p/A.java:5", "p/A.java:5", "p/A.java:6"}, opsAt(t, h, `op: [OpaqueCall]`)) // with the constructor of Base
}

func opsAt(t *testing.T, h *heldfixture.Held, where string) []string {
	t.Helper()
	var got struct{ Ops listed }
	askHeld(t, h, `{ ops(`+where+`) `+listFields+` }`, &got)
	return got.Ops.places()
}
