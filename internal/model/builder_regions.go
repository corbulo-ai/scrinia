package model

func (b *BodyBuilder) appendRegion(kind RegionKind, head, after BlockIx, label StrIx, flags RegionFlags, site Site,
	handler, finally BlockIx, parent RegionIx) RegionIx {
	r := &b.body.Regions
	ix := RegionIx(len(r.Kind))
	r.Kind = append(r.Kind, kind)
	r.Head = append(r.Head, head)
	r.After = append(r.After, after)
	r.Label = append(r.Label, label)
	r.Flags = append(r.Flags, flags)
	r.Site = append(r.Site, site)
	r.Handler = append(r.Handler, handler)
	r.Finally = append(r.Finally, finally)
	r.Parent = append(r.Parent, parent)
	return ix
}

// TrySpec is the builder input for one RegionTry row (see Regions for what each field means).
type TrySpec struct {
	Head    BlockIx     // the first protected block
	After   BlockIx     // the continuation after the statement; NoBlock if none
	Handler BlockIx     // the catch-all handler block, or NoBlock
	Finally BlockIx     // the cleanup block run when an exception leaves the region, or NoBlock
	Parent  RegionIx    // the enclosing RegionTry, or NoRegion
	Flags   RegionFlags // RegionImplicit when no protected statement writes it; else 0
	Site    Site        // anchor
}

// AddTryRegion appends a protected region and returns its row; Protect then marks the blocks it protects.
func (b *BodyBuilder) AddTryRegion(s TrySpec) RegionIx {
	return b.appendRegion(RegionTry, s.Head, s.After, NoStr, s.Flags, s.Site, s.Handler, s.Finally, s.Parent)
}

// Protect records r as the innermost protected region of block x. Validate checks that r is a RegionTry.
func (b *BodyBuilder) Protect(x BlockIx, r RegionIx) {
	if int(x) >= len(b.body.Blocks.Try) {
		b.fail("protect block %d: not reserved", x)
		return
	}
	b.body.Blocks.Try[x] = r
}
