package model

// Reason is why something is not modeled, unresolved, or failed. One list serves every such record.
type Reason uint8

// Reasons.
const (
	ReasonInvalid                   Reason = iota // zero value; never stored
	ReasonUnsupportedConstruct                    // the construct has no translation in this version
	ReasonUnexpandedMacro                         // a macro whose expansion is not available, or text a variable or a shell decides that no file read says
	ReasonPreprocessorArmUnselected               // a preprocessor arm outside the indexed configuration
	ReasonDynamicCode                             // code built or evaluated at run time
	ReasonDynamicName                             // a member or callee named by a run-time value
	ReasonForeignCode                             // code in another language (assembly, C bindings, FFI)
	ReasonEmbeddedLanguage                        // code inside a string in another language
	ReasonMissingDependency                       // the declaring build unit is not in the checkout or catalogue
	ReasonMissingType                             // a type that could not be established
	ReasonOpenDispatch                            // a call whose callee set cannot be bounded
	ReasonReflection                              // behaviour reached through reflection
	ReasonGeneratedCodeAbsent                     // code a generator would produce is not in the checkout
	ReasonHostDependent                           // meaning depends on the machine (platform width, OS)
	ReasonBuildModeDependent                      // meaning depends on build mode or flags
	ReasonParseRecovery                           // a syntax error; the parser recovered around it
	ReasonBudget                                  // an irreducible unit stopped at its work budget
	ReasonTypeCheckError                          // the type checker reported an error here
	ReasonDeclarationWithoutBody                  // a callable declared without a body (implemented elsewhere)
	ReasonInternalFailure                         // a defect in the indexer itself (a panic or a broken invariant)
	ReasonOutsideCode                             // code outside the indexed repository may call, implement or reach it
	ReasonNoPointsTo                              // which object is reached is not known before points-to
	ReasonStubVersion                             // typed from a stub of another version of the module than the one required
	ReasonUnclassified                            // decided by a model classification not yet in the project's cache
	ReasonUnsafeAccess                            // memory reached through an unsafe pointer conversion
	ReasonInputAlias                              // a caller may pass one object for a cell a callee writes and a cell it reads (§5.3)
	ReasonConcurrentWriter                        // another goroutine may write the cell between a synchronisation point and the read
	ReasonRuntime                                 // a standard-library callee implemented by the runtime, with no catalogue rule
	ReasonSyncNotModelled                         // a synchroniser the catalogue does not model acts on the object: the order it gives is unknown
	ReasonUsedAsValue                             // the callable's value is taken: its callers are also the calls that value reaches
	ReasonNotBuilt                                // the computation is not built in this version of the index
	ReasonUncheckedType                           // the fact rests on a type the language does not check at run time
	ReasonConfiguration                           // a manifest or configuration needed for resolution is unreadable or ambiguous
	ReasonByShape                                 // satisfied by any value of a conforming shape: only the implementations the index states are listed
	ReasonAccessorHalfHidden                      // a subclass declares only the other half of the accessor: its instances run no code here (a read gives undefined, a write fails)
	ReasonUnpinned                                // the version depends on the registry or the branch at install time: no lock entry selects one
	ReasonUndeclaredDependency                    // no requirement of the importing module covers the import: the build tool would refuse it
	ReasonProviderAmbiguous                       // two or more repositories of the project declare the module: none is its provider
	ReasonLibraryBodyNotImported                  // library code: in the dependency's source, never imported into the graph; a call into it answers from its summary
	ReasonStdUnruled                              // a standard-library callee no rule states, handed a repository value in a library summary: never read
	ReasonScopeNotRead                            // the run's scope names the tree third-party code, build output or not code: its files were not read
	ReasonLanguageStatesNone                      // the language's source states no such fact (a language that declares no visibility)
	ReasonInstanceNotDecided                      // the object is named by a field's declaration: which instance is not told apart
	ReasonStatementNotRead                        // a statement the store's syntax reader does not read (its form, or a construct it does not know)
	ReasonClosureParentNotDecided                 // which body makes the closure is not decided (two bodies of the file make one of its name, or none is found): which variables its captures are is not known
	ReasonPrintedValue                            // what prints or encodes a value calls its String, Error, Format or Marshal method, or that of a value it holds, and which one that is is not known
)
