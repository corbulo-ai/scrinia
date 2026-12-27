package model

// FieldAccessorSets are a build unit's declared fields and package variables with their accessor sets (spec 1 row 18: one table for both), computed per unit in link from the unit's own outgoing and incoming
// rows, sorted by Key. Per declaration and side (the rows writing it, the rows reading it) a count and whether that
// set is complete: ClosedSet only when no code outside the rows can write (read) it: it cannot be named from outside
// the repository, its address is never taken (an address the language takes itself, to store below a field held in
// place or to call a pointer method on it, is not taken: link stores the store, or the call, as a writer row marked
// AuxPart), and, a field, its owner type is never reached by unsafe access, nor,
// for readers, by reflection (reflection reads every field of a boxed value), nor, for the writers of a
// reflectively writable field, by reflection through a pointer (which sets such fields), nor by a call that resolves to nothing
// (which reads and writes the fields it can name), nor, for the writers, by a generic callable storing a whole value of
// the type. Otherwise Open with the reason. A constant has no row.
type FieldAccessorSets struct {
	Key           []KeyHash      // the field's or package variable's declaration key
	Writers       []uint32       // link rows writing it (a package variable's: writes, its initialiser, its address taken; a field's: its part rows too)
	Readers       []uint32       // link rows reading it (a field's address taken counts as a read)
	WritersCompl  []Completeness // ClosedSet or Open
	WritersReason []Reason       // why an open writer set is open (OutsideCode, NoPointsTo, UnsafeAccess, InternalFailure, Reflection); ReasonInvalid when closed
	ReadersCompl  []Completeness // ClosedSet or Open
	ReadersReason []Reason       // why an open reader set is open (as writers, and Reflection); ReasonInvalid when closed
}

// TypeEscapes is an accessor group's type-escape portion: per type of the group that
// reflection, unsafe access, a call that resolves to nothing or a generic callable's store reaches (after containment
// within the group), how. A containment row from a container
// in the group into a type of another group is decided by the container's row here, read by lookup. Sorted by Key.
type TypeEscapes struct {
	Key        []KeyHash // the type's declaration key
	Reflection []uint8   // 1: reflection reaches it (its fields can be read)
	Unsafe     []uint8   // 1: unsafe access reaches it (its fields can be read and written)
	Pointer    []uint8   // 1: reflection reaches it through a pointer (its reflectively writable fields can be set)
	Unseen     []Reason  // a call that resolves to nothing reaches it (its fields can be read), for this reason; ReasonInvalid: none does
	Written    []uint8   // 1: such a call reaches it through a pointer (the fields code outside the repository can set are written)
	Stored     []Reason  // a whole value of it may be stored by a generic callable or a call that resolves to nothing (every field is written), for this reason; ReasonInvalid: none is
	Failed     []uint8   // 1: how a container reaches it is unknown (that container's accessor group failed)
}
