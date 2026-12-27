package registry

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/discover"
)

// A file is claimed by its path, and what it holds may be none of the claimer's: then the next one that claims it is asked,
// in the order of the registry. One that nobody takes keeps the row of the first. A case of each claim that can turn out
// wrong: the paths of an ABI (Solidity: deployments/, abi/, abis/, artifacts/), of a build file by its name, of an
// environment file, of a chart's template, of a TypeScript file that is markup, of a run's record that sent nothing. A
// claimer that knows the content for a form nobody reads keeps the file: the next one could only fail to read it.
func TestCensus_aFileThatIsNoneOfItsClaimers(t *testing.T) {
	t.Parallel()
	const (
		book   = `{"1":{"Vault":{"address":"0x1111111111111111111111111111111111111111"}}}`
		record = `{"address":"0x1111111111111111111111111111111111111111","abi":[]}`
		dry    = "broadcast/Deploy.s.sol/1/dry-run/run-latest.json"
	)
	for p, want := range map[string]struct {
		content, owner string
		skip           discover.Skip
	}{
		"deployments/addresses.json":                    {book, "json", discover.SkipNone},
		"deployments/mainnet/addresses.json":            {book, "json", discover.SkipNone},
		"abi/addresses.json":                            {book, "json", discover.SkipNone},
		"abis/deployments.json":                         {book, "json", discover.SkipNone},
		"artifacts/Vault.sol/addresses.json":            {book, "json", discover.SkipNone},
		"abi/broadcast/Deploy.s.sol/1/run-latest.json":  {"{}", "json", discover.SkipNone},
		"Dockerfile-addresses.json":                     {book, "json", discover.SkipNone},
		"deployments/mainnet/Vault.json":                {record, "Solidity", discover.SkipNone},
		"deployments/mainnet/addresses-of-the-abi.json": {record, "Solidity", discover.SkipNone},
		"deployments/notes.json":                        {`{"a":1}`, "Solidity", discover.SkipNotContent},
		"deployments/addresses-old.json":                {`{"a":1}`, "Solidity", discover.SkipNotContent},
		"abi/" + dry:                                    {"{}", "Solidity", discover.SkipNotContent},
		dry:                                             {"{}", "json", discover.SkipNotContent},
		"Dockerfile.nanorc":                             {"syntax \"Dockerfile\"\n", "dockerfile", discover.SkipNotContent},
		"tests/exabgp.env":                              {"[exabgp.api]\nack = false\n", "dotenv", discover.SkipNotContent},
		".env.yaml":                                     {"[exabgp.api]\nack = false\n", "dotenv", discover.SkipNotContent},
		".env.sql":                                      {"[exabgp.api]\nack = false\n", "dotenv", discover.SkipNotContent},
		".env.ts":                                       {"<?xml version=\"1.0\"?>\n<!DOCTYPE TS>\n<TS></TS>\n", "TypeScript/JavaScript", discover.SkipNotContent},
		"Dockerfile.yaml":                               {"a: 1\n", "yaml", discover.SkipNone},
		"deployments/addresses-cut.json":                {`{"1":{"Vault":{"address":`, "Solidity", discover.SkipNotContent},
		"chart/templates/deploy.yaml":                   {"a: {{ .Values.a }}\n", "yaml", discover.SkipNotContent},
		"locale/app_de.ts":                              {"<?xml version=\"1.0\"?>\n<!DOCTYPE TS>\n<TS></TS>\n", "TypeScript/JavaScript", discover.SkipNotContent},
		"LICENSE":                                       {"MIT License\n", "", discover.SkipNoLanguage},
		"Procfile":                                      {"web: ./run.sh\n", "procfile", discover.SkipNone},
		"Caddyfile":                                     {"localhost\n", "", discover.SkipNoLanguage},
		"tools/report":                                  {"#!/usr/bin/env python3\nprint()\n", "", discover.SkipNoLanguage},
		"Makefile":                                      {"#!/bin/sh\nall: ; true\n", "makefile", discover.SkipNone},
		"docker/entrypoint":                             {"#!/bin/sh\nexec node\n", "shellscript", discover.SkipNone},
		"run.sh":                                        {"#!/usr/bin/env python3\n", "shellscript", discover.SkipNotContent},
	} {
		t.Run(p, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			files := map[string]string{p: want.content, "chart/Chart.yaml": "name: chart\n"}
			for f, content := range files {
				require.NoError(t, os.MkdirAll(filepath.Join(root, filepath.Dir(f)), 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(root, f), []byte(content), 0o600))
			}
			langs, err := Languages()
			require.NoError(t, err)
			formats, err := Formats()
			require.NoError(t, err)
			names := map[any]string{}
			for _, l := range langs {
				names[l.ID()] = l.Name()
			}
			for _, f := range formats {
				names[f.ID()] = f.Name()
			}
			lim, err := capacity.Effective(capacity.MinClaimBytes(), 1)
			require.NoError(t, err)
			l, err := discover.Scan(context.Background(), discover.Walk{Root: root}, langs, formats, nil, lim)
			require.NoError(t, err)
			out, err := l.Step().Units[0].Work(context.Background(), nil, nil)
			require.NoError(t, err)
			c, err := discover.Decode(out)
			require.NoError(t, err)
			for _, r := range c.Rows {
				if r.Path == p {
					require.Equal(t, want.owner, names[r.Lang])
					require.Equal(t, want.skip, r.Skip)
					return
				}
			}
			require.Fail(t, "no row")
		})
	}
}
