package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// Test code (step 4.11): a question about production code leaves out the hops into test code and says
// how many; asked with test code, it keeps them.

// Code is which code a question reads.
type Code uint8

const (
	// ProductionCode leaves out every hop from production code into test code (the node reached is owned by a
	// callable whose file class is Test, the node left is not) and counts it (Result.TestCodeLeftOut). A
	// question that starts in test code keeps its own test-code hops: only the crossing is left out.
	ProductionCode Code = iota
	// WithTestCode keeps every hop.
	WithTestCode
)

// leftOut reports whether the hop n → m is a hop from production code into test code that the question leaves out, and counts it once.
func (r *run) leftOut(n, m uint32, via string) bool {
	if r.res.TestCode || !r.gr.testCode(m) || r.gr.testCode(n) {
		return false
	}
	r.leaveOut(ResEdge{From: n, To: m, Via: via})
	return true
}

// leaveOut counts hop e left out, once.
func (r *run) leaveOut(e ResEdge) {
	if r.keeps != nil {
		r.keeps.left[r.fg.cur] = append(r.keeps.left[r.fg.cur], e)
	}
	if r.testLeft == nil {
		r.testLeft = map[ResEdge]bool{}
	}
	if !r.testLeft[e] {
		r.testLeft[e] = true
		r.res.TestCodeLeftOut++
	}
}

// testCode reports whether node n is test code: it is, or is owned by, a callable whose file class is Test (the
// manifest's file table, held as fileClass). A node of no callable (a declaration, a wiring item) is not.
func (gr *Graph) testCode(n uint32) bool {
	c := gr.Owner[n]
	if gr.Kinds[n] == KindCallable {
		c = n
	}
	if c == model.NoIndex {
		return false
	}
	return gr.classOf[c] == model.CodeClassTest
}
