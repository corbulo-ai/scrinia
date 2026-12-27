// Package addressbook is the catalogue of the lists of accounts by chain that projects keep themselves (format json). No tool states their format, so only what the shape says by itself is read: below a chain's id, a map whose
// member address is an account's address. Not when it was written, nor that the account is a contract of the project.
package addressbook

import c "github.com/corbulo-ai/scrinia/internal/catalog"

// Package is the addressbook catalogue package.
var Package = &c.Package{ID: 213, Name: "addressbook", Docs: []c.DocRule{{
	Format:   "json",
	Match:    c.DocMatch{Exts: []string{".json"}},
	Deployed: &c.DeployedRule{Book: true, Address: []string{"address"}},
	Source:   "EIP-155 (a chain's id), Solidity documentation, Types, \"Address Literals\" (0x and 40 digits)",
}}}
