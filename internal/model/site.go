package model

// Site is a source anchor: the byte range [Start, End).
//
// Inside a Body the offsets count from the body's origin, the file offset Callables.BodyStart holds (the start of
// the callable's source, or earlier when the body runs code written before it: a constructor's field initialisers), so editing one function never changes the stored bytes of another. In a file fragment they count from
// the start of the file. Lines and columns come from the file's LineStarts.
type Site struct {
	Start uint32 // first byte
	End   uint32 // one past the last byte
}
