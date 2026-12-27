package main

import (
	"context"
	"fmt"
)

// library reads the library's declarations through its language's front end.
func (o options) library() (library, error) {
	switch o.lang {
	case "", "go":
		src := newSources(o.src, o.module, o.std)
		src.deps = o.deps
		return goLibrary{src}, nil
	case "rust", "solidity":
		if o.std != "" || len(o.deps) > 0 && o.lang != "rust" {
			return nil, fmt.Errorf("-std reads Go's standard library, and -deps a Go module cache or Rust crate sources: not with -lang %s", o.lang)
		}
		ctx := context.Background()
		if o.lang == "rust" {
			lib, err := newRustLibrary(ctx, o.src, o.module, o.version)
			if err != nil {
				return nil, err
			}
			lib.deps = o.deps
			return lib, nil
		}
		return newSolidityLibrary(ctx, o.src, o.module, o.version)
	}
	return nil, fmt.Errorf("-lang %q is not go, rust or solidity", o.lang)
}
