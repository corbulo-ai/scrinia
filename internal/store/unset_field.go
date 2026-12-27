package store

// UnsetField is what a field of a new object holds that nothing set as the object was made, as the language says. It
// is stored as its number (LanguageTable.Unset).
type UnsetField uint8

// What an unset field holds.
const (
	UnsetInvalid      UnsetField = iota // the language does not say, or the generation was written before it was recorded
	UnsetZero                           // the zero value of its type
	UnsetAbsent                         // no value: the object has no such field
	UnsetUndetermined                   // whatever the storage held
)
