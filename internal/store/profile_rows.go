package store

import "github.com/corbulo-ai/scrinia/internal/model"

// ProfileRows holds one model.Profile per row of the table it is part of (LanguageTable, DialectTable), a column
// per row of the profile's table: a row the profile gains later reads "not stated" in a generation written before
// it. Every column is empty in a generation written before profiles were recorded.
type ProfileRows struct {
	WholeNumbers        []model.WholeNumbers
	Nothing             []model.Nothing
	TypeExcludesNothing []model.TypeExcludesNothing
	MissingRead         []model.MissingRead
	Failure             []model.FailureTravels
	Truth               []model.Truth
	OperatorRunsCode    []model.OperatorRunsCode
	Turns               []model.Turns
	Release             []model.Release
	Aliasing            []model.Aliasing
	OmittedParameter    []model.OmittedParameter
	WithoutResult       []model.WithoutResult
	CharacterWidth      []model.CharacterWidth
	VariableAddress     []model.VariableAddress
	Subtypes            []model.Subtypes
}

// add appends p as the next row.
func (r *ProfileRows) add(p model.Profile) {
	r.WholeNumbers, r.Nothing = append(r.WholeNumbers, p.WholeNumbers), append(r.Nothing, p.Nothing)
	r.TypeExcludesNothing, r.MissingRead = append(r.TypeExcludesNothing, p.TypeExcludesNothing), append(r.MissingRead, p.MissingRead)
	r.Failure, r.Truth = append(r.Failure, p.Failure), append(r.Truth, p.Truth)
	r.OperatorRunsCode, r.Turns = append(r.OperatorRunsCode, p.OperatorRunsCode), append(r.Turns, p.Turns)
	r.Release, r.Aliasing = append(r.Release, p.Release), append(r.Aliasing, p.Aliasing)
	r.OmittedParameter, r.WithoutResult = append(r.OmittedParameter, p.OmittedParameter), append(r.WithoutResult, p.WithoutResult)
	r.CharacterWidth, r.VariableAddress = append(r.CharacterWidth, p.CharacterWidth), append(r.VariableAddress, p.VariableAddress)
	r.Subtypes = append(r.Subtypes, p.Subtypes)
}

// Recorded reports whether the table of n rows holds a profile for each: false in a generation written before
// profiles were recorded, whose columns are empty.
func (r *ProfileRows) Recorded(n int) bool { return n > 0 && len(r.WholeNumbers) == n }

// At is row i's profile. A column the generation's layout does not hold leaves its row not stated.
func (r *ProfileRows) At(i int) model.Profile {
	var p model.Profile
	if i < len(r.WholeNumbers) {
		p.WholeNumbers = r.WholeNumbers[i]
	}
	if i < len(r.Nothing) {
		p.Nothing = r.Nothing[i]
	}
	if i < len(r.TypeExcludesNothing) {
		p.TypeExcludesNothing = r.TypeExcludesNothing[i]
	}
	if i < len(r.MissingRead) {
		p.MissingRead = r.MissingRead[i]
	}
	if i < len(r.Failure) {
		p.Failure = r.Failure[i]
	}
	if i < len(r.Truth) {
		p.Truth = r.Truth[i]
	}
	if i < len(r.OperatorRunsCode) {
		p.OperatorRunsCode = r.OperatorRunsCode[i]
	}
	if i < len(r.Turns) {
		p.Turns = r.Turns[i]
	}
	if i < len(r.Release) {
		p.Release = r.Release[i]
	}
	if i < len(r.Aliasing) {
		p.Aliasing = r.Aliasing[i]
	}
	if i < len(r.OmittedParameter) {
		p.OmittedParameter = r.OmittedParameter[i]
	}
	if i < len(r.WithoutResult) {
		p.WithoutResult = r.WithoutResult[i]
	}
	if i < len(r.CharacterWidth) {
		p.CharacterWidth = r.CharacterWidth[i]
	}
	if i < len(r.VariableAddress) {
		p.VariableAddress = r.VariableAddress[i]
	}
	if i < len(r.Subtypes) {
		p.Subtypes = r.Subtypes[i]
	}
	return p
}
