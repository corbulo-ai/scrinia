package fanout

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"golang.org/x/sync/semaphore"
)

// Kind names a process-wide resource a unit holds while it runs. Units acquire
// kinds in this order and never acquire a kind ordered before one they already
// hold, so two fan-outs can never each hold what the other waits for.
type Kind int

const (
	// LLMRun is one model run in flight.
	LLMRun Kind = iota + 1
	// CPU is one core's worth of CPU-bound work.
	CPU
	// Connection is one database connection held by a unit.
	Connection
)

func (k Kind) String() string {
	switch k {
	case LLMRun:
		return "llm-run"
	case CPU:
		return "cpu"
	case Connection:
		return "connection"
	}
	return fmt.Sprintf("kind(%d)", int(k))
}

func (k Kind) valid() bool { return k >= LLMRun && k <= Connection }

// Resource is one process-wide pool of a Kind, shared by every fan-out of the
// process that runs under a context carrying it. A fan-out's width bounds that
// fan-out; resources bound the sum over every fan-out in the process.
type Resource struct {
	kind       Kind
	size       int64
	derivation string
	sem        *semaphore.Weighted
}

// NewResource returns a pool of size tokens of kind, with the derivation of
// its size.
func NewResource(kind Kind, size int64, derivation string) (*Resource, error) {
	if !kind.valid() {
		return nil, fmt.Errorf("process resource kind %d is unknown", int(kind))
	}
	if size <= 0 {
		return nil, fmt.Errorf("process resource %s requires a positive size, got %d", kind, size)
	}
	if derivation == "" {
		return nil, fmt.Errorf("process resource %s requires the derivation of its size", kind)
	}
	return &Resource{kind: kind, size: size, derivation: derivation, sem: semaphore.NewWeighted(size)}, nil
}

// Kind returns the resource's kind.
func (r *Resource) Kind() Kind { return r.kind }

// Size returns how many units of the kind the process runs at once.
func (r *Resource) Size() int64 { return r.size }

// Derivation states how Size was derived.
func (r *Resource) Derivation() string { return r.derivation }

type resourcesKey struct{}

type heldKey struct{}

// WithResources returns ctx carrying the process resources units under it
// hold. A context without a resource of some kind bounds that kind only by
// each fan-out's own width, as a process without worker admission runs
// unmetered.
func WithResources(ctx context.Context, resources ...*Resource) (context.Context, error) {
	if ctx == nil {
		return nil, errors.New("process resources require a context")
	}
	byKind := map[Kind]*Resource{}
	if existing, ok := ctx.Value(resourcesKey{}).(map[Kind]*Resource); ok {
		for kind, resource := range existing {
			byKind[kind] = resource
		}
	}
	for _, resource := range resources {
		if resource == nil {
			return nil, errors.New("process resource is nil")
		}
		if _, ok := byKind[resource.kind]; ok {
			return nil, fmt.Errorf("process resource %s is installed twice", resource.kind)
		}
		byKind[resource.kind] = resource
	}
	return context.WithValue(ctx, resourcesKey{}, byKind), nil
}

// ResourceFor returns the process resource of kind ctx carries, or nil.
func ResourceFor(ctx context.Context, kind Kind) *Resource {
	byKind, _ := ctx.Value(resourcesKey{}).(map[Kind]*Resource)
	return byKind[kind]
}

func normalizeHolds(holds []Kind) ([]Kind, error) {
	out := slices.Clone(holds)
	slices.Sort(out)
	for i, kind := range out {
		if !kind.valid() {
			return nil, fmt.Errorf("held resource kind %d is unknown", int(kind))
		}
		if i > 0 && out[i-1] == kind {
			return nil, fmt.Errorf("held resource %s is listed twice", kind)
		}
	}
	return out, nil
}

// acquireHolds acquires one token of each kind a unit holds. A kind an
// enclosing unit already holds is inherited, not acquired again: a nested
// fan-out runs on its parent unit's tokens. Acquiring a kind ordered before a
// kind already held is refused, which rules out hold-and-wait cycles.
func acquireHolds(ctx context.Context, holds []Kind) (context.Context, func(), error) {
	held, _ := ctx.Value(heldKey{}).([]Kind)
	var acquired []*Resource
	release := func() {
		for _, resource := range acquired {
			resource.sem.Release(1)
		}
	}
	next := slices.Clone(held)
	for _, kind := range holds {
		if slices.Contains(held, kind) {
			continue
		}
		if len(held) > 0 && slices.Max(held) > kind {
			release()
			return nil, nil, fmt.Errorf("acquiring %s while holding %s inverts the resource order", kind, slices.Max(held))
		}
		// The kind is held whether or not ctx carries its pool, so the order
		// rule refuses the same nesting with and without worker admission.
		next = append(next, kind)
		resource := ResourceFor(ctx, kind)
		if resource == nil {
			continue
		}
		if err := resource.sem.Acquire(ctx, 1); err != nil {
			release()
			return nil, nil, err
		}
		acquired = append(acquired, resource)
	}
	if len(next) == len(held) {
		return ctx, release, nil
	}
	return context.WithValue(ctx, heldKey{}, next), release, nil
}
