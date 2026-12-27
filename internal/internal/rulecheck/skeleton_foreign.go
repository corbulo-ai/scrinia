package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// skelEntry is one callable a front end lists for the skeleton (Rust, Solidity): its key, declaration and the
// module its citation names.
type skelEntry struct {
	pkg, recv, name string
	cited, file     string
	line            int
	d               decl
	contract        bool // a declaration only (a trait's or interface's): its rule may state contract
}

// foreignSkeleton is the skeleton of a library read through its front end: one rule and note per entry.
func foreignSkeleton(o skeletonOptions, entries []skelEntry, skipped []string) (*skeletonReport, error) {
	rep := &skeletonReport{skipped: skipped, packages: 1}
	rules := make([]skeletonRule, 0, len(entries))
	notes := make([]skeletonNote, 0, len(entries))
	for _, x := range entries {
		rules = append(rules, skeletonRuleOf(x.pkg, x.recv, x.name, x.d, o, x.cited, x.file, x.line))
		n := skeletonNote{Pkg: x.pkg, Recv: x.recv, Name: x.name, Params: []notedSlot{}, Results: []notedSlot{}, InterfaceMethod: x.contract}
		slot := func(e record.Endpoint, input bool) notedSlot {
			t, _ := x.d.slot(e)
			ns := notedSlot{Type: t.text(), PointerLike: t.pointerLike().String()}
			if input {
				ns.Callable = "no"
				switch _, _, fn := t.function(); fn {
				case yes:
					ns.Callable = "function"
				case unknown:
					ns.Callable = "unknown"
				}
			}
			return ns
		}
		if x.d.hasReceiver() {
			r := slot(record.Endpoint{Kind: "recv"}, true)
			n.Receiver = &r
		}
		for i := range x.d.paramCount() {
			n.Params = append(n.Params, slot(record.Endpoint{Kind: "arg", Index: i}, true))
		}
		for i := range x.d.resultCount() {
			n.Results = append(n.Results, slot(record.Endpoint{Kind: "res", Index: i}, false))
		}
		notes = append(notes, n)
	}
	rep.rules = len(rules)
	return rep, writeSkeleton(o, rules, notes)
}

// writeSkeleton writes rules.jsonl and notes.jsonl into o.out.
func writeSkeleton(o skeletonOptions, rules []skeletonRule, notes []skeletonNote) error {
	if err := os.MkdirAll(o.out, 0o755); err != nil {
		return fmt.Errorf("making %s: %w", o.out, err)
	}
	if err := writeLines(filepath.Join(o.out, "rules.jsonl"), rules); err != nil {
		return err
	}
	return writeLines(filepath.Join(o.out, "notes.jsonl"), notes)
}
