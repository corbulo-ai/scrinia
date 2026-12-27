package cellbind

import "github.com/corbulo-ai/scrinia/internal/model"

// Meet is how two object sets may name one object.
type Meet uint8

// Meets.
const (
	MeetNone    Meet = iota // no object of one may be one of the other
	MeetProven              // the closures under Parent meet: a related object
	MeetUnknown             // only the foreign route: one holds a foreign object that is no package variable and the
	// other a foreign or an exposed one; nothing proves them one object (alias unknown)
	MeetOpen // a set is Open: it may be any object, so it may be the other's, and what else it names is not stored
)

// OpenReason is why the first Open set of sets is Open; ReasonInvalid when every one is closed.
func (ix *Index) OpenReason(sets ...model.SetID) model.Reason {
	for _, s := range sets {
		if r := ix.x.Sets.Reason[s]; r != model.ReasonInvalid {
			return r
		}
	}
	return model.ReasonInvalid
}

// MeetOf is how sets a and b may name one object (MayName: anything but MeetNone).
func (ix *Index) MeetOf(a, b model.SetID) Meet {
	x := ix.x
	if x.Sets.Reason[a] != model.ReasonInvalid || x.Sets.Reason[b] != model.ReasonInvalid {
		return MeetOpen
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.count(1)
	ix.build()
	if ix.meet(a, b) {
		return MeetProven
	}
	return foreignMeet(ix.holdsOf(a), ix.holdsOf(b))
}

// foreignMeet is the foreign route of two closures' holdings: MeetUnknown when it names, MeetNone otherwise.
func foreignMeet(ha, hb holding) Meet {
	if ha&holdsNamed != 0 && hb&(holdsForeign|holdsExposed) != 0 || hb&holdsNamed != 0 && ha&(holdsForeign|holdsExposed) != 0 {
		return MeetUnknown
	}
	return MeetNone
}

// MeetAny is MeetOf for a set of exactly objects objs against set b (MayNameAny: anything but MeetNone).
func (ix *Index) MeetAny(objs []uint32, b model.SetID) Meet {
	x := ix.x
	if x.Sets.Reason[b] != model.ReasonInvalid {
		return MeetOpen
	}
	if len(objs) == 0 {
		return MeetNone
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.count(1)
	ix.build()
	tries := uint32(len(x.Sets.Key))
	m := ix.reachedBy(b)
	var ha holding
	for _, o := range objs {
		c := ix.comp[tries+o]
		if m != nil && ix.reaches(m, c) {
			return MeetProven
		}
		ha |= ix.holds[c]
	}
	return foreignMeet(ha, ix.holdsOf(b))
}
