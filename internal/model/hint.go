package model

// PathHints are path and file-name conventions observed on a file. They never decide a file's CodeClass and never
// cause a file to be skipped: the class comes from the language's own rules (for Go: test file name, generated
// header, module vendor directory, build constraints). Hints keep what older classifiers decided from paths, with
// basis Convention, so a reader that wants those cuts can still make them.
type PathHints uint16

// Path hints, each a whole path element or file-name form, matched case-insensitively.
const (
	HintThirdParty    PathHints = 1 << iota // under third_party, third-party or thirdparty
	HintForeignVendor                       // under a vendor directory that is not a module's vendor tree, or node_modules
	HintTestTree                            // under test, tests, testdata, fixtures, mocks, e2e or a similar test tree
	HintExamples                            // under examples, example, samples, sample, demo or demos
	HintTooling                             // under scripts, script, tools, tooling, hack, ci or generators
	HintBuildOutput                         // under build, dist, out, bin, target or obj
	HintGeneratedDir                        // under generated, gen, __generated__ or a known generated tree
	HintGeneratedName                       // a file name generators use (.pb.go, _gen.go, zz_generated…) without the generated header
	HintDocs                                // under docs, doc or documentation
)
