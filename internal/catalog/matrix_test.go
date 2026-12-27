package catalog

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestMatrixRuns: the jobs a matrix makes, by hand from GitHub's documentation of strategy.matrix and actions/runner MatrixBuilder.cs.
func TestMatrixRuns(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		entries string // key=text, a text that begins with $ not known
		reads   string
		want    []string // what the paths of reads are in each job, ? for not known; nil: which jobs there are is not known
	}{
		"every combination":            {"matrix.os[0]=a matrix.os[1]=b matrix.v[0]=1 matrix.v[1]=2", "os v", []string{"a 1", "a 2", "b 1", "b 2"}},
		"items that are maps":          {"matrix.n[0].v=1 matrix.n[1].v=2 matrix.n[1].env=x", "n.v n.env n", []string{"1  ?", "2 x ?"}},
		"excluded by a part":           {"matrix.os[0]=a matrix.os[1]=b matrix.v[0]=1 matrix.v[1]=2 matrix.exclude[0].os=A matrix.exclude[1].os=b matrix.exclude[1].v=1", "os v", []string{"b 2"}},
		"excluded by a part of a map":  {"matrix.n[0].v=1 matrix.n[0].k=x matrix.n[1].v=2 matrix.n[1].k=x matrix.exclude[0].n.v=1", "n.v", []string{"2"}},
		"included into one that it is": {"matrix.os[0]=w matrix.os[1]=u matrix.v[0]=14 matrix.v[1]=16 matrix.include[0].os=w matrix.include[0].v=16 matrix.include[0].tool=6", "os v tool", []string{"w 14 ", "w 16 6", "u 14 ", "u 16 "}},
		"included as one more":         {"matrix.os[0]=w matrix.v[0]=12 matrix.include[0].os=w matrix.include[0].v=17", "os v", []string{"w 12", "w 17"}},
		"included into all, then one of them otherwise": {"matrix.f[0]=apple matrix.f[1]=pear matrix.a[0]=cat matrix.include[0].c=green matrix.include[1].c=pink matrix.include[1].a=cat matrix.include[2].f=apple matrix.include[2].s=circle matrix.include[3].f=banana",
			"f a c s", []string{"apple cat pink circle", "pear cat pink ", "banana   "}},
		"put back after it was excluded": {"matrix.os[0]=a matrix.os[1]=b matrix.exclude[0].os=a matrix.include[0].os=a matrix.include[0].x=1", "os x", []string{"b ", "a 1"}},
		"include alone":                  {"matrix.include[0].site=p matrix.include[0].d=a matrix.include[1].site=s", "site d", []string{"p a", "s "}},
		"an expression among the values": {"matrix.os[0]=a matrix.os[1]=$x", "os", []string{"a", "?"}},
		"a variable an expression gives": {"matrix.os=$x matrix.v[0]=1", "os v w", []string{"? 1 "}},
		"with something excluded":        {"matrix.os=$x matrix.v[0]=1 matrix.exclude[0].v=1", "v", nil},
		"all of it":                      {"matrix=$x", "os", nil},
		"include as an expression":       {"matrix.v[0]=1 matrix.include=$x", "v", nil},
		"excluded by an expression":      {"matrix.v[0]=1 matrix.exclude[0].v=$x", "v", nil},
		"a number, or a text like it":    {"matrix.v[0]=3.10 matrix.exclude[0].v=3.1", "v", nil},
		"a name with capitals":           {"matrix.OS[0]=a", "Os", []string{"a"}},
	} {
		var entries []MatrixEntry
		for _, e := range strings.Fields(c.entries) {
			key, text, _ := strings.Cut(e, "=")
			entries = append(entries, MatrixEntry{key, text, !strings.HasPrefix(text, "$")})
		}
		runs, known := MatrixRuns(entries)
		var got []string
		for _, r := range runs {
			var of []string
			for _, p := range strings.Fields(c.reads) {
				text, is := r.Value("matrix." + p)
				if !is {
					text = "?"
				}
				of = append(of, text)
			}
			got = append(got, strings.Join(of, " "))
		}
		assert.Equal(t, c.want, got, name)
		assert.Equal(t, c.want != nil, known, name)
	}
}

// TestMatrixRuns_bounded: a matrix of more jobs than the service makes is not expanded.
func TestMatrixRuns_bounded(t *testing.T) {
	t.Parallel()
	var entries []MatrixEntry
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		entries = append(entries, MatrixEntry{"matrix." + name + "[0]", "1", true}, MatrixEntry{"matrix." + name + "[1]", "2", true})
	}
	_, known := MatrixRuns(entries)
	assert.False(t, known)
	_, known = MatrixRuns(entries[:16])
	assert.True(t, known)
}
