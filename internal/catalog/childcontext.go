package catalog

// What making a child of a context does (package context's own functions, and errgroup.WithContext, which calls one).

const contextPkg = "context"

// ContextDone is the cell of a context that says whether, and why, it is cancelled (declared by the context package).
const ContextDone = "context#done"

// ContextMethod is a call a library makes of method name of the parent context, its argument 0: what it passes, and
// where the method's one result goes (nil: the library consumes it).
func ContextMethod(name string, when When, params []Passed, result *Endpoint) Callback {
	m := M(contextPkg, "Context", name)
	return Callback{Function: Arg(0), Method: &m, When: when, Params: params, Results: []Returned{{To: result, How: HowCopy}}}
}

// ContextFromParent is what a child context, result child of a call given its parent as argument 0, has of the parent: the
// parent itself (its values and deadline) and its cancellation.
func ContextFromParent(child Endpoint) []Flow {
	return []Flow{{From: Arg(0), To: child, How: HowDerived}, {From: CellOf(Arg(0), ContextDone), To: CellOf(child, ContextDone), How: HowCopy}}
}

// ContextParentMethods are the methods of the parent, argument 0, that making the child context made calls (context@go1.25.7 src/context/context.go):
// propagateCancel (475-529) calls parent.Done() always; when the parent is already done, parent.Err(), whose value
// the child's cancellation keeps (549-560), and Cause(parent), which calls parent.Value(&cancelCtxKey) (288-289);
// parentCancelCtx (382-397) calls parent.Value(&cancelCtxKey); a parent with an AfterFunc method (342-345, 507-519)
// is asked to run a function the library makes; otherwise a goroutine waits on parent.Done() and then calls Err and
// Cause the same way. A deadline (WithDeadlineCause, 632-640) first calls parent.Deadline().
func ContextParentMethods(made Endpoint, deadline bool) []Callback {
	child := CellOf(made, ContextDone)
	afterFunc, deadlineOf := M(contextPkg, "afterFuncer", "AfterFunc"), M(contextPkg, "Context", "Deadline")
	out := []Callback{
		ContextMethod("Done", WhenNow, nil, nil),
		ContextMethod("Err", WhenMaybe, nil, &child),
		ContextMethod("Value", WhenMaybe, []Passed{Made()}, nil),
		{Function: Arg(0), Method: &afterFunc, Optional: true, When: WhenMaybe, Params: []Passed{Made()},
			Results: []Returned{{How: HowCopy}}},
	}
	if deadline {
		out = append(out, Callback{Function: Arg(0), Method: &deadlineOf, When: WhenNow,
			Results: []Returned{{How: HowCopy}, {How: HowCopy}}})
	}
	return out
}
