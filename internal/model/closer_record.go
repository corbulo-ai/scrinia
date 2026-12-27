package model

// CloserRecord is the closer run of a generation published before the sync run (SyncRecord, which folds it in): read
// only, so such a generation answers its closer questions as it did; nothing writes it any more. Per channel send,
// whether a close of the channel it sends on is reachable, decided over the held generation once when it is published and stored as a named record under
// its manifest address (store.GenCloserName). A send's channel and every close's channel are followed back to their
// origins (the channels made, and the fields and package variables they are read from); a send whose origins one
// close's origins share may meet a closed channel (Closed 1); a send none does, whose origins are all known, whose
// channel no close of an unknown channel of its element type and no call into code the index has no facts of may
// receive, meets none (Closed 0, Why ReasonInvalid: SendOnClosed is not one of its panics); any other send's closer
// is not known (Closed 0, Why the reason). Sends and callables are call-layer nodes; ops are rows of their
// callable's body.
type CloserRecord struct {
	Head   CloserHead // its size, or that the run failed
	SendFn []uint32   // the send's callable
	SendOp []OpIx     // the send
	Closed []uint8    // 1: a close of a channel the send's channel may be is reachable
	Why    []Reason   // with Closed 0: why the closer is not known; ReasonInvalid when no close is
	// Strings holds, on an Absent record (Head.Absent set), what failed: its one string
	Strings Strings
}

// CloserHead states the record's size, or that the closer run failed.
type CloserHead struct {
	Sends uint32 // send rows; 0 on an Absent record, whose columns are empty
	// Absent is why the closer run failed alone at publication: every send keeps SendOnClosed with
	// the closer not known; ReasonInvalid when the run succeeded
	Absent Reason
}
