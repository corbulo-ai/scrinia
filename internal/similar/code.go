// Package similar computes the generation's similarity layer:
// per callable its signature shape key, and the classes of nodes joined by an equal derived key and no edge — the
// methods of one receiver type or the functions of one directory with one shape, the methods of one name on several
// types, the factories of one name, and the ops whose expression shapes are equal. It is the layer's computation and
// reads nothing itself: the held graph (memgraph.Graph.SimilarityRun) gives it each member callable's declaration
// rows and body, resolves aliases (Resolver) and states the generation's absences, once per generation at
// publication. Its record (model.SimilarityRecord) stores keys, members and counts only; its name holds this
// package's code in the held graph's closure (memgraph's similarityCode, codeversion).
package similar
