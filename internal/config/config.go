// Package config is the one configuration of an index run. It is loaded once at the top (the command line now, the
// service configuration later), validated, and passed down. Nothing in the index reads the environment. Every
// field but the run's identity (project, repository, commit, scope) is an operator input that is the same for every
// repository and cannot change stored results (R6).
package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Config is one run's configuration.
type Config struct {
	Checkout     string // repository checkout to index; read only
	Out          string // run directory: ledger, lease, report; one per run identity
	Cache        string // content-addressed cache root; the run uses Cache/<Project>
	Scratch      string // scratch root; the run uses Scratch/<run id>
	Project      string // project the repository belongs to (nothing is shared between projects)
	Repository   string // repository name within the project
	Commit       string // commit identity of the checkout, given by the caller
	Scope        string // hex digest of the scope the checkout is read under; "" when the run is given none
	Claim        int64  // memory claim in bytes; changes scheduling only
	Width        int    // CPU width: units of work that may run at once
	CacheBound   int64  // bytes the project cache may hold before eviction
	ScratchBound int64  // bytes the run's scratch may hold
	Store        string // store root: blobs and generation pointers, per project (the local-directory source)
	Retain       int    // generations kept per repository by retention (at least 1)
	GC           bool   // apply retention after publishing
	StoreBound   int64  // with GC: bytes the project's retained generations may hold (the newest is always kept)
}

// Validate reports every missing or inconsistent field. There are no defaults: an absent value fails the start.
func (c Config) Validate(minClaim int64) error {
	var errs []error
	paths := map[string]string{"checkout": c.Checkout, "out": c.Out, "cache": c.Cache, "scratch": c.Scratch, "store": c.Store}
	for _, name := range []string{"checkout", "out", "cache", "scratch", "store"} {
		p := paths[name]
		switch {
		case p == "":
			errs = append(errs, fmt.Errorf("%s is required", name))
		case !filepath.IsAbs(p):
			errs = append(errs, fmt.Errorf("%s %q must be an absolute path", name, p))
		case filepath.Clean(p) != p:
			errs = append(errs, fmt.Errorf("%s %q must be a clean path", name, p))
		}
	}
	names := []string{"checkout", "out", "cache", "scratch", "store"}
	for i, a := range names {
		for _, b := range names[i+1:] {
			if paths[a] != "" && paths[b] != "" && nested(paths[a], paths[b]) {
				errs = append(errs, fmt.Errorf("%s and %s must not be the same directory or nested in each other", a, b))
			}
		}
	}
	for name, v := range map[string]string{"project": c.Project, "repository": c.Repository, "commit": c.Commit} {
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
		if strings.ContainsAny(v, "/\\\x00") {
			errs = append(errs, fmt.Errorf("%s %q must not contain path separators", name, v))
		}
	}
	if c.Scope != "" {
		if b, err := hex.DecodeString(c.Scope); err != nil || len(b) != 32 {
			errs = append(errs, fmt.Errorf("scope %q is not a scope digest", c.Scope))
		}
	}
	if c.Claim < minClaim {
		errs = append(errs, fmt.Errorf("claim %d is below the smallest supported claim %d", c.Claim, minClaim))
	}
	if c.Width <= 0 {
		errs = append(errs, fmt.Errorf("width %d must be positive", c.Width))
	}
	if c.Retain < 1 {
		errs = append(errs, fmt.Errorf("retain %d must keep at least one generation", c.Retain))
	}
	if c.GC && c.StoreBound <= 0 {
		errs = append(errs, errors.New("store-bound is required with gc and must be positive"))
	}
	if c.CacheBound <= 0 || c.ScratchBound <= 0 {
		errs = append(errs, errors.New("cache-bound and scratch-bound must be positive"))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	return nil
}

func nested(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+string(filepath.Separator)) || strings.HasPrefix(b, a+string(filepath.Separator))
}

// RunID is the run identity (O4): project, repository, commit and, when the run is given one, the scope the checkout
// is read under (the same commit under another scope is another run and another generation). Model and language
// versions are part of every unit key instead, so a version change re-runs units lazily under the same identity.
func (c Config) RunID() string {
	id := c.Project + "/" + c.Repository + "/" + c.Commit
	if c.Scope != "" {
		id += "/scope-" + c.Scope
	}
	return id
}

// ProjectCache is the cache directory of the run's project.
func (c Config) ProjectCache() string { return filepath.Join(c.Cache, c.Project) }

// RunScratch is the scratch directory of this run.
func (c Config) RunScratch() string {
	name := c.Project + "_" + c.Repository + "_" + c.Commit
	if c.Scope != "" {
		name += "_" + c.Scope[:16]
	}
	return filepath.Join(c.Scratch, name)
}
