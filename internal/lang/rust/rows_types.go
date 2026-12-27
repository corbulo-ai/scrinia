package rust

// rowsTypes: type syntax. Types are declarations only: they type values and choose callees, and run nothing.
var rowsTypes = []row{
	kindRow(90, "type_identifier", declOnly, none, stageDecls),
	kindRow(91, "primitive_type", declOnly, none, stageDecls),
	kindRow(92, "scoped_type_identifier", declOnly, none, stageDecls),
	kindRow(93, "generic_type", declOnly, none, stageDecls),
	kindRow(94, "generic_type_with_turbofish", declOnly, none, stageDecls),
	kindRow(95, "type_arguments", declOnly, none, stageDecls),
	kindRow(96, "type_binding", declOnly, none, stageDecls),
	kindRow(97, "bracketed_type", declOnly, none, stageDecls),
	kindRow(98, "qualified_type", declOnly, none, stageDecls),
	kindRow(99, "array_type", declOnly, none, stageDecls),
	kindRow(100, "tuple_type", declOnly, none, stageDecls),
	kindRow(101, "unit_type", declOnly, none, stageDecls),
	kindRow(102, "function_type", declOnly, none, stageDecls),
	kindRow(103, "reference_type", declOnly, none, stageDecls),
	kindRow(104, "pointer_type", declOnly, none, stageDecls),
	kindRow(105, "never_type", declOnly, none, stageDecls),
	kindRow(106, "abstract_type", declOnly, none, stageDecls), // impl Trait
	kindRow(107, "dynamic_type", declOnly, none, stageDecls),  // dyn Trait
	kindRow(108, "bounded_type", declOnly, none, stageDecls),
	kindRow(109, "lifetime", declOnly, none, stageDecls),
}
