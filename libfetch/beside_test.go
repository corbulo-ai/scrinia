package libfetch

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// packages are n npm packages of size bytes of source each: their list, and their archives by path.
func packages(t *testing.T, n, size int) (list *List, files map[string][]byte) {
	t.Helper()
	list, files = &List{}, map[string][]byte{}
	for i := range n {
		name := fmt.Sprintf("p%02d", i)
		b := tgzOf(t, entry{name: "package/index.js", body: name + strings.Repeat("z", size)})
		files["/npm/"+name+"/-/"+name+"-1.0.0.tgz"] = b
		list.items = append(list.items, item{eco: ecoNPM, module: name, version: "1.0.0", hash: sri(b)})
	}
	return list, files
}

// width is how many versions the tests fetch side by side.
const width = 8

func request(srv *httptest.Server, held string) FetchRequest {
	return FetchRequest{Client: srv.Client(), Registries: Registries{NPM: srv.URL + "/npm"}, Held: held, Beside: width,
		Now: func() time.Time { return time.Unix(0, 0) }}
}

// Versions are fetched side by side: every request of a full width waits for the others. The results are the list's, in
// its order, and the same as one at a time, a line given twice included.
func TestFetch_beside(t *testing.T) {
	list, files := packages(t, 3*width, 10)
	list.items = append(list.items, list.items[0])
	outcomes := func(srv *httptest.Server, beside int) (out []string) {
		held := t.TempDir()
		req := request(srv, held)
		req.Beside = beside
		got, err := Fetch(context.Background(), req, list)
		require.NoError(t, err)
		for _, r := range got {
			require.NoError(t, r.Err)
			rel := ""
			if r.Outcome == Fetched {
				var err error
				rel, err = filepath.Rel(held, r.Dir)
				require.NoError(t, err)
			}
			out = append(out, fmt.Sprintf("%s %s %s %d", r.Dependency, r.Outcome, rel, r.Bytes))
		}
		return out
	}
	var mu sync.Mutex
	waiting, all := 0, make(chan struct{})
	together := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if waiting++; waiting == width {
			close(all)
		}
		mu.Unlock()
		select {
		case <-all:
			_, err := w.Write(files[r.URL.Path])
			require.NoError(t, err)
		case <-time.After(20 * time.Second):
			http.Error(w, "alone", http.StatusGatewayTimeout)
		}
	}))
	defer together.Close()
	wide := outcomes(together, width)
	require.Equal(t, outcomes(serve(t, files).Server, 0), wide)
	require.Contains(t, wide[len(wide)-1], "p00 1.0.0 held")
}

// A bound with room for every version, but not for each in an equal share of it, leaves none out; and what is held never
// passes the bound.
func TestFetch_boundIsNotDividedForGood(t *testing.T) {
	list, files := packages(t, 6, 8<<10)
	held := t.TempDir()
	req := request(serve(t, files).Server, held)
	req.Bound = 6 * 9 << 10 // an eighth of it holds no source
	got, err := Fetch(context.Background(), req, list)
	require.NoError(t, err)
	for _, r := range got {
		require.Equal(t, Fetched, r.Outcome, "%v", r.Err)
	}
	used, err := HeldBytes(held)
	require.NoError(t, err)
	require.LessOrEqual(t, used, req.Bound)
}

// A cancelled fetch ends with the context's error, starts no other version and leaves nothing unfinished.
func TestFetch_cancelled(t *testing.T) {
	list, files := packages(t, 4*width, 10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked++
		last := asked == width+2
		mu.Unlock()
		if last {
			cancel()
			return
		}
		_, _ = w.Write(files[r.URL.Path]) // the client may be gone
	}))
	defer srv.Close()
	held := t.TempDir()
	got, err := Fetch(ctx, request(srv, held), list)
	require.ErrorIs(t, err, context.Canceled)
	for _, r := range got {
		require.Equal(t, Fetched, r.Outcome)
	}
	mu.Lock()
	defer mu.Unlock()
	require.LessOrEqual(t, asked, 2*width+2)
	left, err := os.ReadDir(filepath.Join(held, tmpDir))
	require.NoError(t, err)
	require.Empty(t, left)
}
