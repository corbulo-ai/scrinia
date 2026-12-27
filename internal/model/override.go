package model

// Overrides is a file fragment's table of declared overrides: a member that states it overrides members of bases
// has one row per base it names; one that names none has one row whose Base is NoSym (it overrides the one base
// member of its signature).
type Overrides struct {
	Decl []DeclIx // the overriding member
	Base []SymIx  // the base type it names; NoSym when it names none
}
