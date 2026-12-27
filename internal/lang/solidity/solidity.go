// Package solidity is the Solidity language: which files are its, their class by Foundry's
// and Hardhat's layout rules, the header facts of each source file read with the vendored tree-sitter grammar
// (version and other pragmas, imports in their four forms, the names the file declares at top level), the project
// configuration (foundry.toml read strictly, remappings.txt), and the resolve plan: one build unit per strongly
// connected component of the import graph, import paths resolved as solc, Foundry and Hardhat resolve them, in
// dependency order. Translation writes each file's declarations, then its callables' bodies (order 3a: statements,
// expressions, state as fields of the instance, data locations, mappings and arrays, internal calls); the
// constructs of later orders are opaque on their table rows and counted pending.
package solidity

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// ID is the identity of the Solidity language.
const ID model.LanguageID = 4

// Vocabulary are the names of this language that shared packages must not contain (R2).
var Vocabulary = []string{"solc", "foundry", "forge", "hardhat"}

// Language is the Solidity language package.
type Language struct {
	version [32]byte
	grammar *treesitter.Grammar
	libs    *lang.Libraries // the run's held libraries and its submodules' commits (WithLibraries); nil for none
}

// New returns the language with its grammar bound to the runtime and its source- and grammar-derived version.
func New() (*Language, error) {
	g, err := loadGrammar()
	if err != nil {
		return nil, fmt.Errorf("binding the grammar: %w", err)
	}
	v, err := sourceVersion(g)
	if err != nil {
		return nil, err
	}
	return &Language{version: v, grammar: g}, nil
}

// ID is the language's identity.
func (*Language) ID() model.LanguageID { return ID }

// UnsetField is zero: every member of a memory struct starts as the default value of its type (lang.UnsetFields).
func (*Language) UnsetField() store.UnsetField { return store.UnsetZero }

// Name is the display name.
func (*Language) Name() string { return "Solidity" }

// ClaimsSince is the model version an index holds what the assertions of its tests claim since (lang.ClaimsSince).
func (*Language) ClaimsSince() int { return 261 }

// Version is the hash of this package's non-test source (comments stripped), the shared language source, the
// translate helpers and the grammar's fingerprint (TR4).
func (l *Language) Version() [32]byte { return l.version }

// Steps returns the language's contribution to a run.
func (l *Language) Steps() lang.Steps { return &steps{lang: l} }

// stamps are the blob stamps of the language's outputs.
func (l *Language) stamps() store.Stamps { return store.NewStamps(uint16(ID)) }

// Runtime reports the language's builtin package (BuiltinPackage): the code below the language is the EVM and the
// compiler, reached through builtins (msg, block, abi, keccak256, …) that the catalogue's builtin rules state; a
// builtin with no rule is a call into the runtime. No source unit a program imports is the runtime itself.
func (*Language) Runtime(pkg string) bool { return pkg == BuiltinPackage }

// FileModules is false: a declaration is named by its file's package identity (plan.pkg), which is the checkout
// path except for a vendored copy of a stubbed package's source unit, named by the package's source unit name. The
// unit's files record only checkout paths, so a member file's identity cannot be read from them; every declaration
// of a unit is looked up under the unit's import path (its first member's identity).
func (*Language) FileModules() bool { return false }

// EntryRuns states how many activations of a role may run at once. A Solidity program has no main and no initialiser the runtime calls (a constructor runs inside the
// creating transaction). The test runner (forge test) runs each test and fuzz function on its own copy of the
// state left by setUp, one transaction at a time, so no two activations ever share state at once: in turn. Every
// other role is unstated here (a contract's external functions are entries a later stage states, with the
// re-entrancy fact).
func (*Language) EntryRuns(role model.CallableRole) model.EntryRuns {
	switch role {
	case model.RoleTestEntry, model.RoleFuzz:
		return model.RunsInTurn
	case model.RoleInvalid, model.RoleNone, model.RoleBenchmark, model.RoleExample, model.RoleMain, model.RoleInit,
		model.RoleSynthetic:
	}
	return model.RunsUnstated
}
