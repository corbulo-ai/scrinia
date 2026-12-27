package solidity

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

func limits(t *testing.T, width int) *capacity.Limits {
	t.Helper()
	lim, err := capacity.Effective(4<<30, width)
	require.NoError(t, err)
	return lim
}

// TestHeldSources_anyWidth: the plan is the same whether the held files are read one at a time or many at once: the same
// source units in the same order, each with its header and where its imports lead, and the same key of every unit. Up.sol
// imports 40 files, each the next one and one shared; one of the 40 does not parse and one imports a file that is nowhere.
func TestHeldSources_anyWidth(t *testing.T) {
	held := t.TempDir()
	all := "pragma solidity ^0.8.20;\n"
	files := map[string]string{"contracts/Shared.sol": "abstract contract Shared {}\n"}
	for i := range 40 {
		text := fmt.Sprintf("import \"./P%d.sol\";\nimport \"./Shared.sol\";\nabstract contract P%d is Shared { function f%d() public virtual {} }\n", (i+1)%40, i, i)
		switch i {
		case 7:
			text = "contract {{{ \x00"
		case 9:
			text = "import \"./Nowhere.sol\";\n" + text
		}
		files[fmt.Sprintf("contracts/P%d.sol", i)] = text
		all += fmt.Sprintf("import {P%d} from \"./P%d.sol\";\n", i, i)
	}
	files["contracts/Up.sol"] = all + "abstract contract Up is P1, P2, P30 {}\n"
	heldLibrary(t, held, up, ozUp, files, nil)
	libs := &lang.Libraries{Held: held, Submodules: heldSubs}
	repo := map[string]string{"app/foundry.toml": "[profile.default]\n", "app/remappings.txt": "up/=lib/openzeppelin-contracts-upgradeable/contracts/\n",
		"app/src/Vault.sol": "pragma solidity ^0.8.20;\nimport {Up} from \"up/Up.sol\";\ncontract Vault is Up {}\n"}
	type unitRead struct {
		path, failed string
		header       *header
		outcomes     []outcome
	}
	read := func(width int) (units []unitRead, keys []string, planned map[string]string) {
		st := resolvedAt(t, limits(t, width), libs, repo, heldBeside)
		p := st.plan
		for i := range p.files {
			units = append(units, unitRead{p.files[i].Path, p.failed[i], p.headers[i], p.outcomes[i]})
		}
		for i := range p.units {
			keys = append(keys, fmt.Sprintf("%s %x", p.units[i].name, p.key(i)))
		}
		return units, keys, plannedOf(t, st)
	}
	units, keys, planned := read(1)
	require.Len(t, units, 3+42, "the repository's three files, and every file of the library once")
	for _, width := range []int{2, 8, 32} {
		u, k, l := read(width)
		require.Equal(t, units, u, "width %d", width)
		require.Equal(t, keys, k, "width %d", width)
		require.Equal(t, planned, l, "width %d", width)
	}
}

// heldRound is a plan with n held files to read, by read.
func heldRound(t *testing.T, n int, read func(context.Context, []byte) (*header, error)) *plan {
	t.Helper()
	dir := t.TempDir()
	p := &plan{readHeld: read, headers: make([]*header, n), failed: make([]string, n), outcomes: make([][]outcome, n)}
	for i := range n {
		at := filepath.Join(dir, fmt.Sprintf("F%d.sol", i))
		require.NoError(t, os.WriteFile(at, []byte{byte(i)}, 0o644))
		p.files = append(p.files, lang.File{Path: fmt.Sprintf("lib/F%d.sol", i), Class: model.CodeClassVendored})
		p.toRead = append(p.toRead, heldFile{unit: i, disk: at, size: 1})
	}
	return p
}

// TestHeldSources_concurrent: as many files are read at once as the width allows, and no more.
func TestHeldSources_concurrent(t *testing.T) {
	const width = 4
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	var mu sync.Mutex
	now, most := 0, 0
	full := make(chan struct{})
	p := heldRound(t, 12, func(ctx context.Context, _ []byte) (*header, error) {
		mu.Lock()
		if now++; now > most {
			if most = now; most == width {
				close(full)
			}
		}
		mu.Unlock()
		defer func() { mu.Lock(); now--; mu.Unlock() }()
		select {
		case <-full:
			return newHeader(), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	require.NoError(t, p.readHeldSources(ctx, limits(t, width)))
	require.Equal(t, width, most)
}

// TestHeldSources_cancelled: a plan that is cancelled while a held file is read fails as cancelled. It does not go on with
// that file as one that does not parse, whose names nobody knows.
func TestHeldSources_cancelled(t *testing.T) {
	for _, width := range []int{1, 4} {
		ctx, cancel := context.WithCancel(context.Background())
		p := heldRound(t, 12, func(ctx context.Context, b []byte) (*header, error) {
			if b[0] == 3 {
				cancel()
			}
			if ctx.Err() != nil {
				return nil, fmt.Errorf("parsing: %w", ctx.Err())
			}
			return newHeader(), nil
		})
		err := p.readHeldSources(ctx, limits(t, width))
		cancel()
		require.ErrorIs(t, err, context.Canceled)
		for i, f := range p.failed {
			require.Empty(t, f, "file %d", i)
		}
	}
}

// TestHeldSources_panic: a panic while a held file is read is the plan's error, with the panic's value.
func TestHeldSources_panic(t *testing.T) {
	for _, width := range []int{1, 4} {
		p := heldRound(t, 12, func(_ context.Context, b []byte) (*header, error) {
			if b[0] == 5 {
				panic("a broken header")
			}
			return newHeader(), nil
		})
		err := p.readHeldSources(context.Background(), limits(t, width))
		var pe *capacity.PanicError
		require.ErrorAs(t, err, &pe)
		require.Equal(t, "a broken header", pe.Value)
		require.ErrorContains(t, err, "lib/F5.sol")
	}
}
