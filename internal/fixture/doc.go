// Package fixture is the answer harness of the index's fixtures: answers are assertions tied to
// source lines, with subset semantics, written by reading the fixture's source. It names a body's items by source
// anchors (Anchors), parses assertion lines (Parse) and checks them against the facts a test reads from the
// stored answer (Facts, Check). It also reads the parity matrix's questions and renders their answers
// (questions.go), and reads a question archive's want lines and describes candidates in their form (wants.go). Tests, the
// fixture loader (heldfixture) and the corpus runner import it; no index code does.
package fixture
