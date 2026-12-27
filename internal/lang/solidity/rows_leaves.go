package solidity

// rowsLeaves: names and literals.
var rowsLeaves = []row{
	kindRow(200, "identifier", modeled, stageBodies),
	kindRow(201, "number_literal", modeled, stageBodies),
	kindRow(202, "number_unit", modeled, stageBodies), // ether, gwei, seconds, days, …: scales the literal (S13)
	kindRow(203, "string_literal", modeled, stageBodies),
	kindRow(204, "string", modeled, stageBodies),
	kindRow(205, "hex_string_literal", modeled, stageBodies),
	kindRow(206, "unicode_string_literal", modeled, stageBodies),
	kindRow(207, "boolean_literal", modeled, stageBodies),
	kindRow(208, "true", modeled, stageBodies),
	kindRow(209, "false", modeled, stageBodies),
}
