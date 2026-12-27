package model

// AddVisibility states a declaration's visibility (not VisibilityModule: AddModuleVisibility).
func (b *FileBuilder) AddVisibility(d DeclIx, v Visibility) {
	b.addVisibility(d, v, NoStr)
}

// AddModuleVisibility states that declaration d is visible in module scope (its path as the unit names its modules)
// and the modules inside it (VisibilityModule).
func (b *FileBuilder) AddModuleVisibility(d DeclIx, scope string) {
	b.addVisibility(d, VisibilityModule, b.String(scope))
}

func (b *FileBuilder) addVisibility(d DeclIx, v Visibility, scope StrIx) {
	t := &b.f.Visibility
	t.Decl, t.Vis, t.Scope = append(t.Decl, d), append(t.Vis, v), append(t.Scope, scope)
}

// AddStateEffect states a callable's declared state effect.
func (b *FileBuilder) AddStateEffect(d DeclIx, e StateEffect) {
	b.f.Effects.Decl, b.f.Effects.Effect = append(b.f.Effects.Decl, d), append(b.f.Effects.Effect, e)
}

// AddOverride states that member d overrides the member of base (NoSym: the one base member of its signature).
func (b *FileBuilder) AddOverride(d DeclIx, base SymIx) {
	b.f.Overrides.Decl, b.f.Overrides.Base = append(b.f.Overrides.Decl, d), append(b.f.Overrides.Base, base)
}

// StorageSlotSpec is the builder input for one StorageSlots row.
type StorageSlotSpec struct {
	Holder DeclIx       // the holding type
	Var    SymIx        // the variable; NoSym for an unknown layout
	Slot   Word         // its slot
	Offset uint8        // its byte offset
	Space  StorageSpace // its space
	Why    Reason       // why the layout is not known; ReasonInvalid when it is
}

// AddStorageSlot states a variable's place in a holding type.
func (b *FileBuilder) AddStorageSlot(s StorageSlotSpec) {
	t := &b.f.Slots
	t.Holder, t.Var, t.Slot, t.Offset = append(t.Holder, s.Holder), append(t.Var, s.Var), append(t.Slot, s.Slot), append(t.Offset, s.Offset)
	t.Space, t.Why = append(t.Space, s.Space), append(t.Why, s.Why)
}

// AddStorageBase states a type's first storage slot (or why it is not known).
func (b *FileBuilder) AddStorageBase(holder DeclIx, slot Word, why Reason) {
	t := &b.f.Bases
	t.Holder, t.Slot, t.Why = append(t.Holder, holder), append(t.Slot, slot), append(t.Why, why)
}

// UsingForSpec is the builder input for one UsingFor row.
type UsingForSpec struct {
	Scope    DeclIx       // the scope; NoDecl for the file
	Attached SymIx        // the library or function
	Op       OperatorKind // the operator; OperatorInvalid for a member attachment
	Target   TypeIx       // the target type; NoType for every type
	Flags    UsingFlags   // flags
}

// AddUsingFor states a member attachment.
func (b *FileBuilder) AddUsingFor(s UsingForSpec) {
	t := &b.f.UsingFor
	t.Scope, t.Attached, t.Op = append(t.Scope, s.Scope), append(t.Attached, s.Attached), append(t.Op, s.Op)
	t.Target, t.Flags = append(t.Target, s.Target), append(t.Flags, s.Flags)
}
