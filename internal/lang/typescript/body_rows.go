package typescript

// Rows body translation names directly (stored in ConstructID: never renumber).
const (
	rMethodDefinition      uint16 = 25
	rPair                  uint16 = 208
	rClassStaticBlock      uint16 = 26
	rPublicFieldDefinition uint16 = 47
	rFieldDefinitionJS     uint16 = 48
	rDecorator             uint16 = 49
	rEnumDeclaration       uint16 = 59
	rInternalModule        uint16 = 62
	rFormalParameters      uint16 = 74
	rRequiredParameter     uint16 = 75
	rStatementBlock        uint16 = 130
	rStatementIdentifier   uint16 = 151
	rWith                  uint16 = 153
	rIdentifier            uint16 = 160
	rThis                  uint16 = 165
	rSuper                 uint16 = 166
	rUndefined             uint16 = 170
	rAssignment            uint16 = 190
	rOptionalChain         uint16 = 203
	rSpreadElement         uint16 = 209
	rLet                   uint16 = 323
	rConst                 uint16 = 324
	rVar                   uint16 = 325
	rAccessorField         uint16 = 328
	rFieldStaticTS         uint16 = 329
	rFieldStaticJS         uint16 = 330
	rTypeof                uint16 = 339
	rVoid                  uint16 = 340
	rDelete                uint16 = 341
	rLogical               uint16 = 342
	rNullish               uint16 = 343
	rLooseEq               uint16 = 344
	rInstanceof            uint16 = 345
	rIn                    uint16 = 346
	rLogicalAssign         uint16 = 347
	rNewTarget             uint16 = 349
	rImportMeta            uint16 = 350
)

// kindRows are the kind rows of Table 1 by kind: the row a node of the kind fires in a context no context row
// refines.
var kindRows = func() map[string]uint16 {
	out := map[string]uint16{}
	for _, r := range table {
		if r.kind != "" && r.Name == r.kind {
			out[r.kind] = r.No
		}
	}
	return out
}()
